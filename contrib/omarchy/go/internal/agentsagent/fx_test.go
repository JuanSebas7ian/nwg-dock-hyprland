package agentsagent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"omarchy/internal/agentkit"
)

var t0 = time.Date(2026, 12, 23, 18, 0, 0, 0, time.UTC)

type fx struct {
	t         *testing.T
	ag        *Agent
	usage     string
	defFile   string
	now       time.Time
	ran       []string
	acts      []string
	installed map[string]bool
	actCode   int
	replies   []string
	prompts   []string
	// what a refresh does to the records (nil = nothing)
	onRefresh func()
}

// rec is a usage record as Omarchy's collectors write it.
func rec(id, name string, ready bool, limits ...Limit) map[string]any {
	ls := []any{}
	for _, l := range limits {
		ls = append(ls, map[string]any{"label": l.Label, "percent": l.Percent, "resetsAt": l.ResetsAt})
	}
	return map[string]any{"id": id, "name": name, "ready": ready, "limits": ls, "tierLabel": "Pro",
		"totalPrompts": 100, "totalSessions": 10, "activeDays": 5, "updatedAt": t0.Add(-10 * time.Minute).Format(time.RFC3339Nano),
		"modelUsage": map[string]any{"m-big": map[string]any{"inputTokens": 1000, "outputTokens": 500}}}
}

func (x *fx) write(id string, r map[string]any) {
	b, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(x.usage, id+".json"), b, 0o600); err != nil {
		x.t.Fatal(err)
	}
}

func resetIn(d time.Duration) string { return t0.Add(d).Format(time.RFC3339) }

func newFx(t *testing.T, replies ...string) *fx {
	dir := t.TempDir()
	x := &fx{t: t, usage: filepath.Join(dir, "usage"), defFile: filepath.Join(dir, "default"), now: t0, replies: replies,
		installed: map[string]bool{"claude": true, "codex": true, "pi": true, "local": true, "agy": true}}
	_ = os.MkdirAll(x.usage, 0o700)
	x.write("claude", rec("claude", "Claude", true, Limit{"Session (5-hour)", 0.10, resetIn(4 * time.Hour)}, Limit{"Weekly (7-day)", 0.30, resetIn(5 * 24 * time.Hour)}))
	x.write("codex", rec("codex", "Codex", true, Limit{"Weekly (7-day)", 0.50, resetIn(3 * 24 * time.Hour)}))
	x.write("pi", map[string]any{"id": "pi", "name": "Pi", "ready": true, "authHelpText": "Local models have no quota; rows show Pi's setup.",
		"limits": []any{map[string]any{"label": "Prompt of every request", "percent": 0.97}}, "totalPrompts": 40,
		"updatedAt": t0.Add(-5 * time.Minute).Format(time.RFC3339Nano)})
	env := Env{UsageDir: x.usage, DefaultFile: x.defFile, Now: func() time.Time { return x.now },
		Run: func(_ time.Duration, name string, args ...string) (string, int) {
			x.ran = append(x.ran, name+" "+strings.Join(args, " "))
			if Allowed(name, args) != nil {
				return "", -2
			}
			if x.installed[args[1]] {
				return "", 0
			}
			return "", 1
		},
		Act: func(_ time.Duration, name string, args ...string) (string, int) {
			x.acts = append(x.acts, name+" "+strings.Join(args, " "))
			if AllowedAct(name, args) != nil {
				return "", -2
			}
			if name == "omarchy-agent-usage-update" && x.onRefresh != nil {
				x.onRefresh()
			}
			return "", x.actCode
		}}
	x.ag = &Agent{Env: env, Dir: filepath.Join(dir, "state"), Cfg: agentkit.WidgetCfg{MaxAsksPerDay: 50}, Model: agentkit.Model{Name: "test-model"}}
	_ = os.MkdirAll(x.ag.Dir, 0o700)
	x.ag.Call = func(_ context.Context, msgs []agentkit.Message) (string, error) {
		x.prompts = append(x.prompts, msgs[len(msgs)-1].Content)
		if len(x.replies) == 0 {
			return `{"reply":"ok","actions":[]}`, nil
		}
		r := x.replies[0]
		x.replies = x.replies[1:]
		return r, nil
	}
	return x
}

func (x *fx) ask(text string) Answer { return x.ag.Ask(context.Background(), text, "overview") }

func (x *fx) setDefault(name string) {
	if err := os.WriteFile(x.defFile, []byte(name+"\n"), 0o600); err != nil {
		x.t.Fatal(err)
	}
}

func (x *fx) snap() Snapshot {
	s, err := x.ag.Env.Take()
	if err != nil {
		x.t.Fatal(err)
	}
	return s
}

func hasAct(x *fx, sub string) bool {
	for _, a := range x.acts {
		if strings.Contains(a, sub) {
			return true
		}
	}
	return false
}
