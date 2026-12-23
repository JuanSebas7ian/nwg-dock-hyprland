// omarchy-agentsai: backend of the Agents widget's agent. Omarchy's collectors write the usage records; this reads them,
// explains limits, pace and usage, recommends which agent to use and proposes two changes only (the default agent and a
// refresh of the records) that a click applies.
//
//	omarchy-agentsai ui                        the records, the default agent and what the code notices (for the panel)
//	omarchy-agentsai suggest [--view <screen>] ready-made questions for a screen
//	omarchy-agentsai insight-apply <key>       the click on an insight's suggested change (validated again)
//	omarchy-agentsai set-default <agent>       the click on «make default» in the Setup tab (validated)
//	omarchy-agentsai refresh                   re-read the usage records (spaced and budgeted)
//	omarchy-agentsai ask "<text>" [--view <screen>]
//	omarchy-agentsai ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/agentsagent"
)

type M = map[string]any

func newAgent() *agentsagent.Agent {
	cfg := agentkit.Load()
	return agentsagent.NewAgent(cfg.Widget("agents"), cfg.Model, agentkit.StateDir("agents"),
		strings.TrimSpace(agentkit.Brief("agentes-uso-limites")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "agents") })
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
	case "ask-apply", "insight-apply", "refresh", "set-default":
		limit = 170 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "suggest":
		if a[1] == "--view" {
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(agentsagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": agentsagent.Suggested})
		}
	case "ui":
		ag := newAgent()
		s, err := ag.Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "default": s.Default, "providers": s.Providers, "insights": agentsagent.Insights(s), "now": s.Now.Unix()})
	case "insights":
		s, err := newAgent().Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "insights": agentsagent.Insights(s)})
	case "insight-apply":
		if a[1] == "" {
			fail("insight-apply needs a key", 2)
		}
		l, err := newAgent().ApplyInsight(a[1])
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "applied": []string{l}})
	case "set-default":
		if a[1] == "" {
			fail("set-default needs an agent", 2)
		}
		if err := newAgent().SetDefault(a[1]); err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true})
	case "refresh":
		if err := newAgent().Refresh(); err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true})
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
		if err := agentkit.SetWidgetModel(ctx, "agents", a[1]); err != nil {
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
		fmt.Fprintln(os.Stderr, "usage: omarchy-agentsai ui|suggest|insights|insight-apply|set-default|refresh|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}
