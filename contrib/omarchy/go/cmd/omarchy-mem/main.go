// omarchy-mem: backend of the Memory guard widget's agent. The guard (omarchy-memguard) decides when to act; this
// explains what it sees and does and proposes changes to its settings, which only a click applies.
//
//	omarchy-mem suggest [--view <screen>]    ready-made questions for a screen
//	omarchy-mem insights                     what the code notices now (and one-click suggested changes)
//	omarchy-mem insight-apply <key>          the click on an insight's suggested change (validated again)
//	omarchy-mem ask "<text>" [--view <screen>]
//	omarchy-mem ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/memagent"
)

type M = map[string]any

func newAgent() *memagent.Agent {
	cfg := agentkit.Load()
	return memagent.NewAgent(cfg.Widget("memguard"), cfg.Model, agentkit.StateDir("memguard"),
		strings.TrimSpace(agentkit.Brief("memoria-vram-guardian")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "memguard") })
}

func out(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func fail(msg string, code int) {
	out(M{"ok": false, "error": msg})
	os.Exit(code)
}

func main() {
	a := append(os.Args[1:], "", "", "", "")
	limit := 40 * time.Second
	if a[0] == "ask" {
		limit = 170 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "suggest":
		if a[1] == "--view" {
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(memagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": memagent.Suggested})
		}
	case "insights":
		ag := newAgent()
		s, err := ag.Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "insights": memagent.Insights(s, ag.Env.Now())})
	case "insight-apply":
		if a[1] == "" {
			fail("insight-apply needs a key", 2)
		}
		l, err := newAgent().ApplyInsight(a[1])
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "applied": []string{l}})
	case "ask":
		if a[1] == "" {
			fail("ask needs text", 2)
		}
		view := ""
		for i := 2; i+1 < len(a); i += 2 {
			if a[i] == "--view" {
				view = a[i+1]
			}
		}
		out(newAgent().Ask(ctx, a[1], view))
	case "ask-state", "models":
		out(newAgent().State(ctx))
	case "model":
		if a[1] == "" {
			fail("model needs a name or default", 2)
		}
		if err := agentkit.SetWidgetModel(ctx, "memguard", a[1]); err != nil {
			fail(err.Error(), 1)
		}
		out(newAgent().State(ctx))
	case "ask-apply":
		if a[1] == "" {
			fail("ask-apply needs an id or all", 2)
		}
		done, err := newAgent().Apply(ctx, a[1])
		if err != nil {
			out(M{"ok": false, "error": err.Error(), "applied": done})
			os.Exit(1)
		}
		out(M{"ok": true, "applied": done})
	case "ask-discard":
		newAgent().Discard()
		out(M{"ok": true})
	case "ask-clear":
		newAgent().Clear()
		out(M{"ok": true})
	case "watch":
		// the periodic look (timer): no model, changes nothing, closes nothing
		var n memagent.Notifier
		if a[1] == "--notify" {
			n = memagent.RealNotify
		}
		out(M{"ok": true, "watch": newAgent().Watch(n, "/sys/class/drm", chromeFlagsPath())})
	case "igpu":
		igpu(a[1])
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-mem suggest|insights|insight-apply|watch|igpu|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}

func chromeFlagsPath() string {
	d := os.Getenv("XDG_CONFIG_HOME")
	if d == "" {
		d = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(d, "chrome-flags.conf")
}

// flagsFiles are the option files the browser and the Electron launchers read at start (Chrome, Claude Desktop, any other
// Electron wrapper through the generic file). Only these are ever edited.
func flagsFiles() []string {
	d := filepath.Dir(chromeFlagsPath())
	return []string{chromeFlagsPath(), filepath.Join(d, "claude-desktop-flags.conf"), filepath.Join(d, "electron-flags.conf")}
}

// igpu: status | enable | disable. Enabling sends the graphics of Chrome and of Electron apps to the integrated GPU (the one
// that drives no monitor) at their next start, so the discrete GPU's VRAM is left to the models and the games.
func igpu(sub string) {
	gs := memagent.DetectGPUs("/sys/class/drm")
	spare, ok := memagent.SpareIGPU(gs)
	files := flagsFiles()
	switch sub {
	case "", "status":
		on := map[string]bool{}
		for _, f := range files {
			on[filepath.Base(f)] = memagent.ChromeIGPU(f) != ""
		}
		out(M{"ok": true, "gpus": gs, "spare": ok, "render": spare.Render, "chrome": on["chrome-flags.conf"], "apps": on})
	case "enable", "disable":
		render := ""
		if sub == "enable" {
			if !ok {
				fail("no spare integrated GPU: the discrete card is the only one, or the integrated one drives a monitor", 1)
			}
			render = spare.Render
		}
		changed := []string{}
		for _, f := range files {
			ch, err := memagent.SetChromeIGPU(f, render, time.Now())
			if err != nil {
				fail(err.Error(), 1)
			}
			if ch {
				changed = append(changed, filepath.Base(f))
			}
		}
		out(M{"ok": true, "changed": changed, "render": render, "note": "applies the next time each app starts"})
	default:
		fail("usage: omarchy-mem igpu status|enable|disable", 2)
	}
}
