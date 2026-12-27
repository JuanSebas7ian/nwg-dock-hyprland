// omarchy-session saves and restores the Hyprland session: open windows,
// their workspaces and floating geometry, and the active workspace.
//
//	omarchy-session daemon            restore the last session, then keep saving it (systemd user service)
//	omarchy-session save              snapshot now
//	omarchy-session restore [--dry-run] [--from file]
//	omarchy-session show              what would be restored
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"omarchy/internal/session"
)

var home, state, sessionFile, configFile string

func init() {
	home, _ = os.UserHomeDir()
	st := os.Getenv("XDG_STATE_HOME")
	if st == "" {
		st = filepath.Join(home, ".local", "state")
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	state = filepath.Join(st, "omarchy-session")
	sessionFile = filepath.Join(state, "session.json")
	configFile = filepath.Join(cfg, "omarchy-session", "config.json")
}

func logf(f string, a ...any) { fmt.Fprintf(os.Stderr, "omarchy-session: "+f+"\n", a...) }

func hyprJSON(what string, out any) error {
	b, err := exec.Command("hyprctl", what, "-j").Output()
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// hl.dsp.* returns a dispatcher ("ok"); plain hl.exec_cmd left "expected a dispatcher" in configerrors.
func dispatch(lua string) { _ = exec.Command("hyprctl", "dispatch", lua).Run() }

func set(list []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range list {
		m[x] = true
	}
	return m
}

func which(cmd string) bool {
	if strings.Contains(cmd, "/") {
		_, err := os.Stat(cmd)
		return err == nil
	}
	_, err := exec.LookPath(cmd)
	return err == nil
}

// snapshot is not ok when Hyprland does not answer: nothing must be saved then.
func snapshot() (session.Snapshot, bool) {
	cfg := session.LoadConfig(configFile)
	exclude, rerun := set(cfg.Exclude), set(cfg.Rerun)
	kids := session.ParentMap()
	entries := session.DesktopEntries(home)
	var clients []struct {
		Mapped, Hidden, Floating, Pinned bool
		Address, Class, Title            string
		InitialClass                     string
		PID                              int `json:"pid"`
		Workspace                        struct{ Name string }
		Monitor, Fullscreen              any
		At, Size                         []int
		FocusHistoryID                   int `json:"focusHistoryID"`
	}
	if err := hyprJSON("clients", &clients); err != nil {
		logf("Hyprland did not answer, not saving: %v", err)
		return session.Snapshot{}, false
	}
	snap := session.Snapshot{Version: 1, SavedAt: time.Now().Unix(), Windows: []session.Window{}, Workspaces: []map[string]any{}}
	for _, c := range clients {
		if !c.Mapped || c.Hidden {
			continue
		}
		cls := c.Class
		if cls == "" {
			cls = c.InitialClass
		}
		if exclude[cls] {
			continue
		}
		w := session.Window{Address: c.Address, Class: cls, Title: c.Title, Workspace: c.Workspace.Name, Monitor: c.Monitor, Floating: c.Floating,
			At: c.At, Size: c.Size, Fullscreen: c.Fullscreen, Pinned: c.Pinned, FocusHistoryID: c.FocusHistoryID}
		if term := session.TerminalOf(cls); term != "" {
			cwd, front := session.TerminalState(c.PID, kids, rerun)
			if shells := kids[c.PID]; len(shells) > 0 {
				if dir, id := session.ClaudeSession(shells[0], kids, filepath.Join(home, ".claude", "sessions")); id != "" {
					cwd, front = dir, []string{"claude", "--resume", id}
				}
			}
			w.Launch = &session.Launch{Kind: "terminal", Terminal: term, Cwd: cwd, Run: front}
		} else if url := session.WebappURL(cls); url != "" {
			w.Launch = &session.Launch{Kind: "webapp", URL: url}
		} else if d := session.DesktopFor(cls, entries); d != "" {
			w.Launch = &session.Launch{Kind: "desktop", ID: d}
		} else if cmd := session.Cmdline(c.PID); len(cmd) > 0 && which(cmd[0]) {
			w.Launch = &session.Launch{Kind: "cmd", Argv: cmd}
		}
		snap.Windows = append(snap.Windows, w)
	}
	addBrowser(snap.Windows)
	var old session.Snapshot
	if b, err := os.ReadFile(sessionFile); err == nil && json.Unmarshal(b, &old) == nil {
		session.KeepTiles(snap.Windows, old.Windows)
	}
	var active struct{ Name string }
	hyprJSON("activeworkspace", &active)
	snap.ActiveWorkspace = active.Name
	if snap.ActiveWorkspace == "" {
		snap.ActiveWorkspace = "1"
	}
	var wss []struct {
		Name    string
		Monitor any
	}
	hyprJSON("workspaces", &wss)
	for _, ws := range wss {
		snap.Workspaces = append(snap.Workspaces, map[string]any{"name": ws.Name, "monitor": ws.Monitor})
	}
	return snap, true
}

// writeSession keeps the previous one as session.prev.json when windows changed,
// and fsyncs: after a freeze and a hard reset the last session must be on disk.
func writeSession(snap session.Snapshot) {
	_ = os.MkdirAll(state, 0o755)
	if b, err := os.ReadFile(sessionFile); err == nil {
		var old session.Snapshot
		if json.Unmarshal(b, &old) == nil {
			ob, _ := json.Marshal(old.Windows)
			nb, _ := json.Marshal(snap.Windows)
			if string(ob) != string(nb) {
				_ = os.Rename(sessionFile, filepath.Join(state, "session.prev.json"))
			}
		}
	}
	b, _ := json.MarshalIndent(snap, "", " ")
	tmp := sessionFile + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // holds tab URLs
	if err != nil {
		return
	}
	_, _ = f.Write(b)
	_ = f.Sync()
	f.Close()
	_ = os.Rename(tmp, sessionFile)
}

func savedWindows() []session.Window {
	var s session.Snapshot
	if b, err := os.ReadFile(sessionFile); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s.Windows
}

func socket2() (net.Conn, error) {
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" {
		run = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return net.Dial("unix", filepath.Join(run, "hypr", os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"), ".socket2.sock"))
}

func daemon() {
	cfg := session.LoadConfig(configFile)
	if !cfg.Enabled {
		logf("disabled in config")
		return
	}
	// Restore once per Hyprland instance: a service restart must not reopen everything.
	marker := filepath.Join(state, "restored-instance")
	instance := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	b, _ := os.ReadFile(marker)
	_ = os.MkdirAll(state, 0o755)
	first := strings.TrimSpace(string(b)) != instance
	// marked before restoring: a crash half way must not reopen everything again
	_ = os.WriteFile(marker, []byte(instance), 0o644)
	if cfg.Restore && first {
		keepBootCopy()
		history := filepath.Join(state, "restores")
		h, _ := os.ReadFile(history)
		allowed, next := session.AllowRestore(string(h), time.Now().Unix())
		_ = os.WriteFile(history, []byte(next), 0o600)
		if allowed {
			time.Sleep(4 * time.Second) // let autostart apps (and their windows) come up first
			restore(sessionFile, false)
		} else {
			logf("Hyprland keeps restarting: not restoring again (omarchy-session restore)")
			_ = exec.Command("notify-send", "-u", "critical", "Session not restored",
				"Hyprland restarted several times in a row. Run: omarchy-session restore").Run()
		}
	}
	snap, ok := snapshot()
	// An empty desktop right at start is a crashed or safe-mode Hyprland, not
	// something to remember: keep the session on disk.
	if ok && (len(snap.Windows) > 0 || len(savedWindows()) == 0) {
		writeSession(snap)
	}
	saver := &session.Saver{WindowsNow: len(snap.Windows)}
	conn, err := socket2()
	if err != nil {
		logf("no Hyprland event socket: %v", err)
		return
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines) // Hyprland is gone: keep the last saved session
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	now := func() float64 { return float64(time.Now().UnixNano()) / 1e9 }
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return
			}
			ev, _, _ := strings.Cut(l, ">>")
			saver.Event(ev, now())
		case <-tick.C:
		}
		save, froze := saver.Due(now())
		if froze {
			logf("mass close: keeping the saved session")
		}
		if save {
			if s, ok := snapshot(); ok {
				saver.WindowsNow = len(s.Windows)
				writeSession(s)
			}
		}
	}
}

func main() {
	cmd := "show"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "daemon":
		daemon()
	case "save":
		s, ok := snapshot()
		if !ok {
			os.Exit(1)
		}
		writeSession(s)
		fmt.Printf("saved %d window(s) to %s\n", len(s.Windows), sessionFile)
	case "restore":
		file, dry := sessionFile, false
		for i := 2; i < len(os.Args); i++ {
			if os.Args[i] == "--dry-run" {
				dry = true
			} else if os.Args[i] == "--from" && i+1 < len(os.Args) {
				i++
				file = os.Args[i]
			}
		}
		restore(file, dry)
	case "show":
		restore(sessionFile, true)
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-session daemon | save | restore [--dry-run] [--from file] | show")
		os.Exit(2)
	}
}
