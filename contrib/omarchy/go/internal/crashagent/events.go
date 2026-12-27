// Package crashagent looks at what crashed after the fact. The code gathers the
// evidence, classifies it and decides which repairs may be offered; the local
// model only explains. Nothing changes without the user choosing it.
package crashagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Kinds of event.
const (
	KindCrash   = "crash"
	KindReset   = "reset"
	KindSuspend = "suspend"
	KindFreeze  = "freeze"
)

// Causes of a crash.
const (
	CauseBorder  = "border-size" // Hyprland asserts drawing the border of a window with no size
	CauseAborted = "aborted"     // killed from outside while idle
	CauseAssert  = "assert"
	CauseUnknown = "unknown"
)

type Event struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	At      time.Time `json:"at"`
	Program string    `json:"program,omitempty"`
	PID     int       `json:"pid,omitempty"`
	Signal  int       `json:"signal,omitempty"`
	Cause   string    `json:"cause,omitempty"`
	Plugins []string  `json:"plugins,omitempty"`
	File    string    `json:"file,omitempty"` // evidence on disk
	With    []string  `json:"with,omitempty"` // programs that fell with it
}

// Env is where to look. Tests point it somewhere else.
type Env struct {
	Home      string
	State     string // XDG state home
	PacmanLog string
	Coredumps func() ([]byte, error) // coredumpctl list --json=short
	Now       func() time.Time
}

// programs whose crash takes the desktop with it
var desktop = map[string]bool{"Hyprland": true, "quickshell": true, "Xwayland": true,
	"xdg-desktop-portal-hyprland": true, "pipewire": true, "wireplumber": true, "sddm": true}

type coredump struct {
	Time int64  `json:"time"`
	PID  int    `json:"pid"`
	Sig  int    `json:"sig"`
	Exe  string `json:"exe"`
}

var bootFile = regexp.MustCompile(`^(boot|freeze)-(\d{8}-\d{6})(?:-(reset|suspend))?\.txt$`)

// Collect returns the events of the last 30 days, oldest first.
func Collect(e Env) []Event {
	since := e.Now().AddDate(0, 0, -30)
	var out []Event

	var dumps []coredump
	if raw, err := e.Coredumps(); err == nil {
		_ = json.Unmarshal(raw, &dumps)
	}
	var side []Event
	for _, d := range dumps {
		at := time.UnixMicro(d.Time)
		name := filepath.Base(d.Exe)
		if at.Before(since) || !desktop[name] {
			continue
		}
		ev := Event{ID: fmt.Sprintf("crash-%d-%d", at.Unix(), d.PID), Kind: KindCrash, At: at, Program: name, PID: d.PID, Signal: d.Sig}
		if name == "Hyprland" {
			report := filepath.Join(e.Home, ".cache", "hyprland", fmt.Sprintf("hyprlandCrashReport%d.txt", d.PID))
			if b, err := os.ReadFile(report); err == nil {
				ev.File = report
				ev.Cause, ev.Plugins = readReport(string(b))
			} else {
				ev.Cause = CauseUnknown
			}
			out = append(out, ev)
		} else {
			side = append(side, ev)
		}
	}
	// what died together with Hyprland is a consequence, not another problem
next:
	for _, s := range side {
		for i := range out {
			if out[i].Program == "Hyprland" && s.At.Sub(out[i].At).Abs() < time.Minute {
				out[i].With = append(out[i].With, s.Program)
				continue next
			}
		}
		out = append(out, s)
	}

	dir := filepath.Join(e.State, "omarchy-freeze")
	entries, _ := os.ReadDir(dir)
	for _, f := range entries {
		m := bootFile.FindStringSubmatch(f.Name())
		if m == nil {
			continue
		}
		at, err := time.ParseInLocation("20060102-150405", m[2], time.Local)
		if err != nil || at.Before(since) {
			continue
		}
		kind := KindFreeze
		if m[1] == "boot" {
			if m[3] == "" {
				continue
			}
			kind = m[3]
		}
		out = append(out, Event{ID: strings.TrimSuffix(f.Name(), ".txt"), Kind: kind, At: at, File: filepath.Join(dir, f.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

var pluginLine = regexp.MustCompile(`^\s+([A-Za-z0-9_.-]+) \(`)

// readReport classifies a Hyprland crash report.
func readReport(s string) (cause string, plugins []string) {
	inPlugins := false
	var trace strings.Builder
	inTrace := false
	for _, line := range strings.Split(s, "\n") {
		switch {
		case strings.HasPrefix(line, "Plugins:"):
			inPlugins = true
			continue
		case strings.HasPrefix(line, "Backtrace:"):
			inTrace = true
		case strings.HasPrefix(line, "Log tail:"):
			inTrace = false
		}
		if inPlugins {
			if m := pluginLine.FindStringSubmatch(line); m != nil {
				plugins = append(plugins, m[1])
			} else {
				inPlugins = false
			}
		}
		if inTrace {
			trace.WriteString(line + "\n")
		}
	}
	t := trace.String()
	switch {
	case strings.Contains(t, "assertImpl") && strings.Contains(t, "CBorderPassElement"):
		cause = CauseBorder
	case strings.Contains(t, "assertImpl"):
		cause = CauseAssert
	case strings.Contains(t, "CEventLoopManager::enterLoop"):
		cause = CauseAborted
	default:
		cause = CauseUnknown
	}
	return cause, plugins
}

var upgradeLine = regexp.MustCompile(`^\[([^\]]+)\] \[ALPM\] (?:upgraded|installed|removed) (\S+) \((.*)\)$`)
var relevant = regexp.MustCompile(`^(hyprland|aquamarine|hypr|nvidia|linux$|linux-firmware|mesa|omarchy|quickshell|systemd$|wayland|pipewire|wireplumber|xorg-xwayland)`)

// Upgrades are the desktop packages that changed in the 3 days before t.
func Upgrades(e Env, t time.Time) []string {
	b, err := os.ReadFile(e.PacmanLog)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		m := upgradeLine.FindStringSubmatch(line)
		if m == nil || !relevant.MatchString(m[2]) {
			continue
		}
		at, err := time.Parse("2006-01-02T15:04:05-0700", m[1])
		if err != nil || at.After(t) || t.Sub(at) > 72*time.Hour {
			continue
		}
		out = append(out, m[2]+" "+m[3])
	}
	if len(out) > 8 {
		out = out[len(out)-8:]
	}
	return out
}

// Similar counts earlier events of the same kind and cause.
func Similar(all []Event, ev Event) int {
	n := 0
	for _, o := range all {
		if o.ID != ev.ID && o.At.Before(ev.At) && o.Kind == ev.Kind && o.Program == ev.Program && o.Cause == ev.Cause {
			n++
		}
	}
	return n
}
