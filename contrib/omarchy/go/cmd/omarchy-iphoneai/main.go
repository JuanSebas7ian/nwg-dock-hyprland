// omarchy-iphoneai: backend of the iPhone widget's agent. It reads the live device state (the same data the panel
// shows), explains backups, photos and space, and proposes a short closed list of changes (import, backup, upload to
// Drive, safe-to-free check, AirPlay, two settings) that a click applies. It cannot delete anything.
//
//	omarchy-iphoneai ui                        state and what the code notices (for the panel)
//	omarchy-iphoneai suggest [--view <tab>]    ready-made questions for a tab
//	omarchy-iphoneai insight-apply <key>       the click on an insight's suggested change (validated again)
//	omarchy-iphoneai ask "<text>" [--view <tab>]
//	omarchy-iphoneai ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/iphoneagent"
)

type M = map[string]any

func newAgent() *iphoneagent.Agent {
	cfg := agentkit.Load()
	return iphoneagent.NewAgent(cfg.Widget("iphone"), cfg.Model, agentkit.StateDir("iphone"),
		strings.TrimSpace(agentkit.Brief("iphone-respaldos-fotos")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "iphone") })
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
	limit := 30 * time.Second
	switch a[0] {
	case "ask":
		limit = 200 * time.Second
	case "ask-apply", "insight-apply":
		limit = 170 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "suggest":
		if a[1] == "--view" {
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(iphoneagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": iphoneagent.Suggested})
		}
	case "ui":
		ag := newAgent()
		s, err := ag.Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "state": s, "insights": iphoneagent.Insights(s), "now": s.Now.Unix()})
	case "insights":
		s, err := newAgent().Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "insights": iphoneagent.Insights(s)})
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
		if err := agentkit.SetWidgetModel(ctx, "iphone", a[1]); err != nil {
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
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-iphoneai ui|suggest|insights|insight-apply|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}
