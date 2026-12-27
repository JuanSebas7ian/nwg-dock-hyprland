package main

// Restore: open one window at a time and remember which saved one it is, then
// put them all in place: workspace, tiling tree, floating geometry, fullscreen,
// pin, browser tab and focus.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"omarchy/internal/session"
)

const scratch = "special:omarchy-restore"

type client struct {
	Address, Class, Title string
	Mapped, Floating      bool
	Pinned                bool
	Fullscreen            float64
	Workspace             struct{ Name string }
	At, Size              []int
}

func clients() []client {
	var c []client
	hyprJSON("clients", &c)
	return c
}

func find(address string) (client, bool) {
	for _, c := range clients() {
		if c.Address == address {
			return c, true
		}
	}
	return client{}, false
}

func addr(a string) string { return session.LuaStr("address:" + a) }

func dsp(format string, a ...any) {
	dispatch(fmt.Sprintf(format, a...))
	time.Sleep(30 * time.Millisecond)
}

func moveTo(a, ws string) {
	dsp("hl.dsp.window.move({ workspace = %s, follow = false, window = %s })", session.LuaStr(ws), addr(a))
}

func focusWindow(a string) { dsp("hl.dsp.focus({ window = %s })", addr(a)) }

// launchCmd goes through uwsm so apps get their own systemd scope.
func launchCmd(cmd string) {
	if os.Getenv("OMARCHY_SESSION_NO_UWSM") == "" { // tests run a nested Hyprland
		cmd = "uwsm-app -- " + cmd
	}
	dispatch(fmt.Sprintf("hl.dsp.exec_cmd(%s)", session.LuaStr(cmd)))
}

// pick is the unclaimed window of a class, preferring the same title.
func pick(list []client, class, title string, claimed map[string]bool, exact bool) string {
	found := ""
	for _, c := range list {
		if c.Class != class || !c.Mapped || claimed[c.Address] {
			continue
		}
		if c.Title == title {
			return c.Address
		}
		if found == "" && !exact {
			found = c.Address
		}
	}
	return found
}

func waitNew(class, title string, claimed map[string]bool, timeout time.Duration) string {
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if a := pick(clients(), class, title, claimed, false); a != "" {
			return a
		}
	}
	return ""
}

func isBrowser(class string) bool {
	_, ok := browsers[class]
	return ok
}

// settle waits until no more windows appear.
func settle() {
	count, since := len(clients()), time.Now()
	for end := since.Add(25 * time.Second); time.Now().Before(end) && time.Since(since) < 4*time.Second; time.Sleep(500 * time.Millisecond) {
		if n := len(clients()); n != count {
			count, since = n, time.Now()
		}
	}
}

// openAll returns the address of each saved window ("" when it never appeared).
func openAll(windows []session.Window) []string {
	got := make([]string, len(windows))
	claimed := map[string]bool{}
	// already open (autostart, or a manual restore): terminals and browser
	// windows only by title, other apps by class. None of them counts as new.
	before := clients()
	open := map[string]bool{}
	for i, w := range windows {
		exact := w.Launch != nil && (w.Launch.Kind == "terminal" || w.Launch.Kind == "browser")
		if a := pick(before, w.Class, w.Title, open, exact); a != "" {
			got[i], open[a] = a, true
		}
	}
	for _, c := range before {
		claimed[c.Address] = true
	}
	tried := map[string]bool{}
	settled := false
	for i, w := range windows {
		cmd := session.LaunchCommand(w.Launch, home)
		if got[i] != "" || cmd == "" {
			continue
		}
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			if kb := session.AvailableKB(string(b)); kb >= 0 && kb < session.MinFreeKB {
				logf("memory is low: not opening more windows")
				break
			}
		}
		// a browser reopens its own windows too: use them before launching more
		if settled && isBrowser(w.Class) {
			if a := pick(clients(), w.Class, w.Title, claimed, false); a != "" {
				got[i], claimed[a] = a, true
				continue
			}
		}
		// later windows of an app that did not open a second one wait less
		timeout := 30 * time.Second
		if tried[w.Class] {
			timeout = 10 * time.Second
		}
		tried[w.Class] = true
		launchCmd(cmd)
		if a := waitNew(w.Class, w.Title, claimed, timeout); a != "" {
			got[i], claimed[a] = a, true
		}
		if !settled && isBrowser(w.Class) {
			settle()
			settled = true
			// same title first, so each saved window gets its own
			for j, x := range windows {
				if got[j] == "" && isBrowser(x.Class) {
					if a := pick(clients(), x.Class, x.Title, claimed, true); a != "" {
						got[j], claimed[a] = a, true
					}
				}
			}
		}
	}
	// Apps that are slow or reopen their own windows; also drop splash screens
	// that were taken for the real window and are gone.
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		list, missing := clients(), 0
		alive := map[string]bool{}
		for _, c := range list {
			alive[c.Address] = true
		}
		for i, w := range windows {
			if got[i] != "" && !alive[got[i]] {
				got[i] = ""
			}
			if got[i] == "" && session.LaunchCommand(w.Launch, home) != "" {
				if a := pick(list, w.Class, w.Title, claimed, false); a != "" {
					got[i], claimed[a] = a, true
				} else {
					missing++
				}
			}
		}
		if missing == 0 || time.Now().After(end) {
			break
		}
	}
	return got
}

func fullscreenOf(w session.Window) int {
	f, _ := w.Fullscreen.(float64)
	return int(f)
}

// tile rebuilds the dwindle tree of one workspace.
func tile(ws string, addrs []string, rects []session.Rect) {
	if len(addrs) < 2 {
		return
	}
	tree := session.BuildTree(rects)
	if tree == nil {
		logf("workspace %s: saved layout is not a tiling, left as it opened", ws)
		return
	}
	for _, a := range addrs {
		if a != addrs[tree.First()] {
			moveTo(a, scratch)
		}
	}
	// top down: the window standing for a node occupies its whole area
	for queue := []*session.Node{tree}; len(queue) > 0; queue = queue[1:] {
		n := queue[0]
		if n.Leaf >= 0 {
			continue
		}
		queue = append(queue, n.A, n.B)
		a, b := addrs[n.A.First()], addrs[n.B.First()]
		dir, axis := "d", 1
		if n.Vertical {
			dir, axis = "r", 0
		}
		focusWindow(a)
		dsp("hl.dsp.layout(%s)", session.LuaStr("preselect "+dir))
		moveTo(b, ws)
		focusWindow(a)
		wantA, wantB := n.A.Extent(rects, n.Vertical), n.B.Extent(rects, n.Vertical)
		ratio := 2 * float64(wantA) / float64(wantA+wantB)
		for try := 0; try < 4; try++ {
			dsp("hl.dsp.layout(%s)", session.LuaStr(fmt.Sprintf("splitratio %.4f exact", min(1.9, max(0.1, ratio)))))
			time.Sleep(60 * time.Millisecond)
			ca, ok1 := find(a)
			cb, ok2 := find(b)
			if !ok1 || !ok2 || len(ca.Size) != 2 || len(cb.Size) != 2 {
				break
			}
			total := ca.Size[axis] + cb.Size[axis]
			off := wantA*total/(wantA+wantB) - ca.Size[axis]
			if off >= -1 && off <= 1 {
				break
			}
			ratio += 2 * float64(off) / float64(total)
		}
	}
}

func arrange(windows []session.Window, got []string) {
	byWS := map[string][]int{}
	var names []string
	for i, w := range windows {
		if got[i] == "" || w.Workspace == "" {
			continue
		}
		if c, ok := find(got[i]); ok && c.Fullscreen != 0 {
			dsp("hl.dsp.window.fullscreen_state({ internal = 0, client = 0, window = %s })", addr(got[i]))
		}
		action := "disable"
		if w.Floating {
			action = "enable"
		}
		dsp("hl.dsp.window.float({ action = %q, window = %s })", action, addr(got[i]))
		moveTo(got[i], w.Workspace)
		if byWS[w.Workspace] == nil {
			names = append(names, w.Workspace)
		}
		byWS[w.Workspace] = append(byWS[w.Workspace], i)
	}
	sort.Strings(names)
	for _, ws := range names {
		var addrs []string
		var rects []session.Rect
		for _, i := range byWS[ws] {
			if r, ok := windows[i].TileRect(); ok && !windows[i].Floating {
				addrs, rects = append(addrs, got[i]), append(rects, r)
			}
		}
		tile(ws, addrs, rects)
	}
	for i, w := range windows {
		if got[i] == "" {
			continue
		}
		if w.Floating && len(w.At) == 2 && len(w.Size) == 2 {
			dsp("hl.dsp.window.resize({ x = %d, y = %d, window = %s })", w.Size[0], w.Size[1], addr(got[i]))
			dsp("hl.dsp.window.move({ x = %d, y = %d, window = %s })", w.At[0], w.At[1], addr(got[i]))
		}
		if w.Pinned {
			dsp(`hl.dsp.window.pin({ action = "enable", window = %s })`, addr(got[i]))
		}
		if b := w.Browser; b != nil && w.Launch != nil && w.Launch.Kind == "browser" {
			for _, k := range session.TabKeys(b.Active, len(b.Tabs)) {
				dsp("hl.dsp.send_shortcut({ mods = %q, key = %q, window = %s })", k[0], k[1], addr(got[i]))
			}
		}
	}
}

// hideSpecial closes a special workspace left on screen by focusing into it.
func hideSpecial() {
	var mons []struct {
		SpecialWorkspace struct{ Name string }
	}
	hyprJSON("monitors", &mons)
	for _, m := range mons {
		if name := strings.TrimPrefix(m.SpecialWorkspace.Name, "special:"); name != "" {
			dsp("hl.dsp.workspace.toggle_special(%s)", session.LuaStr(name))
		}
	}
}

// refocus gives each workspace its last used window and ends on the active one.
func refocus(windows []session.Window, got []string, active string) {
	order := make([]int, len(windows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return windows[order[a]].FocusHistoryID > windows[order[b]].FocusHistoryID })
	last := ""
	for _, i := range order {
		if got[i] == "" || strings.HasPrefix(windows[i].Workspace, "special") {
			continue
		}
		focusWindow(got[i])
		if windows[i].Workspace == active {
			last = got[i]
		}
	}
	hideSpecial()
	// last: focusing another window of the workspace would undo it
	for i, w := range windows {
		if f := fullscreenOf(w); f != 0 && got[i] != "" {
			dsp("hl.dsp.window.fullscreen_state({ internal = %d, client = %d, window = %s })", f, f, addr(got[i]))
		}
	}
	dsp("hl.dsp.focus({ workspace = %s })", session.LuaStr(active))
	if last != "" {
		focusWindow(last)
	}
}

// keepBootCopy saves what was there at login: whatever fails to reopen would
// otherwise vanish from the session on the next save. The last 10 are kept.
func keepBootCopy() {
	b, err := os.ReadFile(sessionFile)
	if err != nil || len(savedWindows()) == 0 { // an empty copy would push out a good one
		return
	}
	_ = os.WriteFile(filepath.Join(state, time.Now().Format("boot-20060102-150405.json")), b, 0o600)
	old, _ := filepath.Glob(filepath.Join(state, "boot-*.json"))
	sort.Strings(old)
	for len(old) > 10 {
		_ = os.Remove(old[0])
		old = old[1:]
	}
}

func restore(file string, dry bool) {
	b, err := os.ReadFile(file)
	var snap session.Snapshot
	if err != nil || json.Unmarshal(b, &snap) != nil {
		logf("no saved session")
		return
	}
	windows := session.Unstack(session.Dedupe(snap.Windows))
	if n := len(snap.Windows) - len(windows); n > 0 {
		logf("skipping %d duplicated browser window(s)", n)
	}
	sort.SliceStable(windows, func(i, j int) bool {
		a, b := windows[i], windows[j]
		if a.Workspace != b.Workspace {
			return a.Workspace < b.Workspace
		}
		if len(a.At) == 2 && len(b.At) == 2 {
			return a.At[0] < b.At[0] || (a.At[0] == b.At[0] && a.At[1] < b.At[1])
		}
		return false
	})
	if dry {
		for _, w := range windows {
			cmd := session.LaunchCommand(w.Launch, home)
			if len(cmd) > 110 {
				cmd = cmd[:110] + "…"
			}
			fmt.Printf("ws %-17s %4v %4v  %-28.28s %s\n", w.Workspace, w.At, w.Size, w.Class, cmd)
		}
		fmt.Printf("\n%d window(s), active workspace: %s\n", len(windows), snap.ActiveWorkspace)
		return
	}
	got := openAll(windows)
	arrange(windows, got)
	refocus(windows, got, snap.ActiveWorkspace)
	missing := 0
	for i, w := range windows {
		if got[i] == "" {
			missing++
			logf("not restored: %s %q (workspace %s)", w.Class, w.Title, w.Workspace)
		}
	}
	logf("restored %d of %d window(s)", len(windows)-missing, len(windows))
}
