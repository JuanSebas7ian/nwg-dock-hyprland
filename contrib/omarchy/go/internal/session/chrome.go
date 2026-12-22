package session

// Chrome keeps its windows and tabs in <profile>/Sessions/Session_* (SNSS
// format): a log of commands that is replayed here. Reopening the browser once
// only brings back one window, so each window is saved with its tabs.

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
)

// Tab is one browser tab (its current page).
type Tab struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// BrowserWindow is one Chrome window.
type BrowserWindow struct {
	Profile string `json:"profile,omitempty"`
	App     string `json:"app,omitempty"` // "_crx_<id>" for installed web apps
	Tabs    []Tab  `json:"tabs"`
	Active  int    `json:"active"`
}

type snssTab struct {
	window, index, selected int
	nav                     map[int]Tab
}

type pickle struct {
	b  []byte
	ok bool
}

func (p *pickle) int32() int {
	if len(p.b) < 4 {
		p.ok = false
		return 0
	}
	v := int(int32(binary.LittleEndian.Uint32(p.b)))
	p.b = p.b[4:]
	return v
}

// bytes reads n bytes and the padding to a multiple of 4.
func (p *pickle) bytes(n int) []byte {
	if n < 0 || n > len(p.b) {
		p.ok = false
		return nil
	}
	v := p.b[:n]
	p.b = p.b[min((n+3)&^3, len(p.b)):]
	return v
}

func (p *pickle) str() string { return string(p.bytes(p.int32())) }

func (p *pickle) str16() string {
	n := p.int32()
	if n < 0 || n > len(p.b)/2 {
		p.ok = false
		return ""
	}
	b := p.bytes(2 * n)
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// ParseSNSS replays a session file into its open windows, in creation order.
func ParseSNSS(data []byte) ([]BrowserWindow, error) {
	if len(data) < 8 || string(data[:4]) != "SNSS" {
		return nil, fmt.Errorf("not a Chrome session file")
	}
	if v := binary.LittleEndian.Uint32(data[4:]); v != 1 && v != 3 {
		return nil, fmt.Errorf("unsupported session file version %d", v)
	}
	tabs := map[int]*snssTab{}
	selected, types, apps, closed := map[int]int{}, map[int]int{}, map[int]string{}, map[int]bool{}
	tab := func(id int) *snssTab {
		t := tabs[id]
		if t == nil {
			t = &snssTab{window: -1, nav: map[int]Tab{}}
			tabs[id] = t
		}
		return t
	}
	for d := data[8:]; len(d) >= 3; {
		size := int(binary.LittleEndian.Uint16(d))
		if size < 1 || size+2 > len(d) {
			break // a command still being written
		}
		id, body := d[2], d[3:2+size]
		d = d[2+size:]
		p := &pickle{body, true}
		switch id {
		case 0: // tab belongs to window
			w, t := p.int32(), p.int32()
			if p.ok {
				tab(t).window = w
			}
		case 2: // tab position in window
			t, i := p.int32(), p.int32()
			if p.ok {
				tab(t).index = i
			}
		case 6: // navigation entry (pickle with a size header)
			p.int32()
			t, i := p.int32(), p.int32()
			url, title := p.str(), p.str16()
			if p.ok {
				tab(t).nav[i] = Tab{url, title}
			}
		case 7: // current entry of a tab
			t, i := p.int32(), p.int32()
			if p.ok {
				tab(t).selected = i
			}
		case 8: // active tab of a window
			w, i := p.int32(), p.int32()
			if p.ok {
				selected[w] = i
			}
		case 9:
			w, t := p.int32(), p.int32()
			if p.ok {
				types[w] = t
			}
		case 15:
			p.int32()
			w, name := p.int32(), p.str()
			if p.ok {
				apps[w] = name
			}
		case 16:
			if t := p.int32(); p.ok {
				delete(tabs, t)
			}
		case 17:
			if w := p.int32(); p.ok {
				closed[w] = true
			}
		}
	}
	byWindow := map[int][]*snssTab{}
	for _, t := range tabs {
		if t.window >= 0 && !closed[t.window] {
			byWindow[t.window] = append(byWindow[t.window], t)
		}
	}
	ids := make([]int, 0, len(byWindow))
	for w := range byWindow {
		ids = append(ids, w)
	}
	sort.Ints(ids)
	var out []BrowserWindow
	for _, id := range ids {
		list := byWindow[id]
		sort.Slice(list, func(i, j int) bool { return list[i].index < list[j].index })
		w := BrowserWindow{App: apps[id]}
		if w.App == "" && types[id] != 0 {
			continue // popups and devtools
		}
		for _, t := range list {
			nav, ok := t.nav[t.selected]
			if !ok {
				continue
			}
			if t.index == selected[id] {
				w.Active = len(w.Tabs)
			}
			w.Tabs = append(w.Tabs, nav)
		}
		if len(w.Tabs) > 0 {
			out = append(out, w)
		}
	}
	return out, nil
}

// ChromeWindows reads the newest file of every profile under dir: kind is
// "Session" for browser windows, "Apps" for installed web apps.
func ChromeWindows(dir, kind string) []BrowserWindow {
	profiles, _ := filepath.Glob(filepath.Join(dir, "*", "Sessions"))
	var out []BrowserWindow
	for _, p := range profiles {
		files, _ := filepath.Glob(filepath.Join(p, kind+"_*"))
		sort.Strings(files) // the suffix is a timestamp
		// the newest one may have just been created and hold nothing yet
		for i := len(files) - 1; i >= 0; i-- {
			b, err := os.ReadFile(files[i])
			if err != nil {
				continue
			}
			wins, err := ParseSNSS(b)
			if err != nil || len(wins) == 0 {
				continue
			}
			for _, w := range wins {
				w.Profile = filepath.Base(filepath.Dir(p))
				out = append(out, w)
			}
			break
		}
	}
	return out
}

// MatchBrowser pairs Hyprland window titles ("<page> - Google Chrome") with
// browser windows by the title of their active tab. The result has one entry
// per title, nil when nothing matches.
func MatchBrowser(titles []string, wins []BrowserWindow) []*BrowserWindow {
	out := make([]*BrowserWindow, len(titles))
	used := make([]bool, len(wins))
	for i, title := range titles {
		best, length := -1, 0
		for j, w := range wins {
			if used[j] || w.App != "" || w.Active >= len(w.Tabs) {
				continue
			}
			page := w.Tabs[w.Active].Title
			if page != "" && len(page) > length && (title == page || strings.HasPrefix(title, page+" - ")) {
				best, length = j, len(page)
			}
		}
		if best >= 0 {
			used[best] = true
			out[i] = &wins[best]
		}
	}
	// Chrome sometimes records no title for a page. Pair what is left in order:
	// two windows swapping places is better than losing their tabs.
	j := 0
	for i := range titles {
		if out[i] != nil {
			continue
		}
		for j < len(wins) && (used[j] || wins[j].App != "") {
			j++
		}
		if j == len(wins) {
			break
		}
		used[j] = true
		out[i] = &wins[j]
	}
	return out
}

// BrowserArgs reopens a window with its tabs.
func BrowserArgs(browser string, w BrowserWindow) []string {
	args := []string{browser, "--profile-directory=" + w.Profile, "--new-window"}
	for _, t := range w.Tabs {
		if !strings.HasPrefix(t.URL, "-") && t.URL != "" {
			args = append(args, t.URL)
		}
	}
	return args
}

// TabKeys are the Chrome shortcuts that select tab active (0-based) of n.
func TabKeys(active, n int) [][2]string {
	switch {
	case active <= 0 && n <= 1:
		return nil
	case active < 8:
		return [][2]string{{"CTRL", fmt.Sprint(active + 1)}}
	}
	keys := [][2]string{{"CTRL", "9"}} // last tab, then walk back
	for i := n - 1; i > active; i-- {
		keys = append(keys, [2]string{"CTRL", "Prior"})
	}
	return keys
}
