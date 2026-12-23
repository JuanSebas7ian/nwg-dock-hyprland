// omarchy-calai: backend of the calendar widget's agent. It reads the cached Google Calendar (the same data the panel
// shows), explains the agenda, finds free time and spots clashes, and proposes two things only (create an event,
// refresh the calendar) that a click applies. It cannot delete, move or edit an event, invite anyone or sign in.
//
//	omarchy-calai ui                        what the code notices (for the panel)
//	omarchy-calai suggest [--view <screen>] ready-made questions for a screen
//	omarchy-calai insight-apply <key>       the click on an insight's suggested change (validated again)
//	omarchy-calai ask "<text>" [--view <screen>]
//	omarchy-calai ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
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
	"omarchy/internal/calagent"
	"omarchy/internal/gcal"
	"omarchy/internal/google"
)

type M = map[string]any

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// service is the same one omarchy-gcal uses: the agent reads its cache and creates events through it.
func service() *gcal.Service {
	home, _ := os.UserHomeDir()
	cfg := env("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return &gcal.Service{
		Auth: &google.Auth{ClientPath: filepath.Join(cfg, "omarchy-google", "client.json"),
			TokenPath: filepath.Join(cfg, "omarchy-gcal", "token.json"), SetupCmd: "omarchy-gcal setup"},
		Cache:    filepath.Join(env("XDG_CACHE_HOME", filepath.Join(home, ".cache")), "omarchy-gcal", "events.json"),
		Notified: filepath.Join(env("XDG_STATE_HOME", filepath.Join(home, ".local", "state")), "omarchy-gcal", "notified.json"),
	}
}

func newAgent() *calagent.Agent {
	cfg := agentkit.Load()
	return calagent.NewAgent(calagent.RealEnv(service()), cfg.Widget("calendar"), cfg.Model, agentkit.StateDir("calendar"),
		strings.TrimSpace(agentkit.Brief("calendario-agenda")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "calendar") })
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
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(calagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": calagent.Suggested})
		}
	case "ui":
		ag := newAgent()
		s, err := ag.Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "connected": s.Configured, "events": len(s.Evs), "insights": calagent.Insights(s), "now": s.Now.Unix()})
	case "insights":
		s, err := newAgent().Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "insights": calagent.Insights(s)})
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
		if err := agentkit.SetWidgetModel(ctx, "calendar", a[1]); err != nil {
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
		fmt.Fprintln(os.Stderr, "usage: omarchy-calai ui|suggest|insights|insight-apply|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}
