// omarchy-ai: backend of the Local AI widget's agent. omarchy-llm manages the models; this explains what is installed,
// what fits the GPU and proposes changes (load, default model, a few settings, downloads, deletions) that only a click applies.
//
//	omarchy-ai suggest [--view <screen>]    ready-made questions for a screen
//	omarchy-ai insights                     what the code notices now (and one-click suggested changes)
//	omarchy-ai insight-apply <key>          the click on an insight's suggested change (validated again)
//	omarchy-ai ask "<text>" [--view <screen>]
//	omarchy-ai ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/aiagent"
)

type M = map[string]any

func newAgent() *aiagent.Agent {
	cfg := agentkit.Load()
	return aiagent.NewAgent(cfg.Widget("localai"), cfg.Model, agentkit.StateDir("localai"),
		strings.TrimSpace(agentkit.Brief("modelos-locales-llm")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "localai") })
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
	switch a[0] {
	case "ask":
		limit = 170 * time.Second
	case "ask-apply", "insight-apply":
		limit = 330 * time.Second // loading a big model can take minutes
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "suggest":
		if a[1] == "--view" {
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(aiagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": aiagent.Suggested})
		}
	case "insights":
		ag := newAgent()
		s, err := ag.Env.Take()
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "insights": aiagent.Insights(s)})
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
		if err := agentkit.SetWidgetModel(ctx, "localai", a[1]); err != nil {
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
		fmt.Fprintln(os.Stderr, "usage: omarchy-ai suggest|insights|insight-apply|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}
