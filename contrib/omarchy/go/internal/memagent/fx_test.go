package memagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"omarchy/internal/agentkit"
)

var t0 = time.Date(2026, 12, 22, 22, 30, 0, 0, time.Local)

type fx struct {
	t       *testing.T
	ag      *Agent
	now     time.Time
	ui      map[string]any // the guard's `ui` answer, editable per test
	ran     []string       // every read-only command asked
	edits   []string       // every settings change applied
	editErr string
	reply   string
	prompts []string
	replies []string // scripted model answers, used in order (the last repeats)
}

func baseUI() map[string]any {
	eff := map[string]any{"enabled": 1.0, "every": 2.0, "ramWarnAvailPct": 12.0, "ramCritAvailPct": 6.0, "ramPanicAvailPct": 3.0, "psiWarn": 10.0, "psiConfirm": 5.0, "psiCrit": 25.0,
		"tteWarn": 60.0, "tteCrit": 25.0, "ttePanic": 10.0, "swapCritPct": 60.0, "vramWarnFreeMB": 1500.0, "vramCritFreeMB": 600.0, "vramGrowMB": 200.0, "voxtypeOffload": 1.0,
		"voxtypeReloadFreeMB": 4500.0, "voxtypeReloadCalmMin": 5.0, "calmSeconds": 30.0, "reclaimIdleMin": 10.0, "reclaimMB": 512.0, "maxFreezeMin": 30.0,
		"protect": []any{}, "ordinary": []any{}, "freezable": []any{}}
	type sc struct {
		k, u   string
		lo, hi float64
	}
	var schema []any
	for _, s := range []sc{{"enabled", "bool", 0, 1}, {"every", "s", 1, 30}, {"ramWarnAvailPct", "%", 1, 50}, {"ramCritAvailPct", "%", 1, 40}, {"ramPanicAvailPct", "%", 1, 20}, {"psiWarn", "%", 1, 90}, {"psiConfirm", "%", 0, 50},
		{"psiCrit", "%", 5, 95}, {"tteWarn", "s", 5, 600}, {"tteCrit", "s", 5, 600}, {"ttePanic", "s", 2, 120}, {"swapCritPct", "%", 10, 95}, {"vramWarnFreeMB", "MB", 100, 8000}, {"vramCritFreeMB", "MB", 100, 4000},
		{"vramGrowMB", "MB", 50, 4000}, {"voxtypeOffload", "bool", 0, 1}, {"voxtypeReloadFreeMB", "MB", 1000, 11000}, {"voxtypeReloadCalmMin", "min", 1, 120}, {"calmSeconds", "s", 5, 600}, {"maxFreezeMin", "min", 1, 240},
		{"reclaimIdleMin", "min", 1, 240}, {"reclaimMB", "MB", 64, 4096}} {
		schema = append(schema, map[string]any{"key": s.k, "group": "G", "label": "label of " + s.k, "unit": s.u, "min": s.lo, "max": s.hi, "step": 1.0, "value": eff[s.k], "default": eff[s.k]})
	}
	return map[string]any{
		"service": "active", "age": 1.0,
		"status": map[string]any{"enabled": true, "level": 0, "vramLevel": 0, "reasons": []any{},
			"ram":    map[string]any{"availPct": 47.0, "psiSome": 0.0, "psiFull": 0.0, "tte": nil, "swapPct": 38.0, "used": 17e9, "total": 32.7e9, "p95": 24e9, "p99": 26e9},
			"vram":   map[string]any{"used": 9e9, "total": 12.9e9, "free": 3.9e9, "p95": 10e9, "p99": 11e9},
			"frozen": []any{}, "throttled": []any{}, "protected": []any{}, "unloaded": []any{}, "dictation": "on demand"},
		"apps": []any{
			map[string]any{"unit": "llama-router.service", "label": "llama-router (llama-server)", "kind": "ai", "why": "llama-server", "match": "llama-server", "mem": 16e9, "swap": 2e8, "capped": false},
			map[string]any{"unit": "app-com.google.Chrome-1.scope", "label": "com.google.Chrome-1", "kind": "", "why": "", "match": "chrome", "mem": 6e9, "swap": 2e9, "capped": false},
			map[string]any{"unit": "run-p1.scope", "label": "dock (nwg-dock-hyprla)", "kind": "desktop", "why": "nwg-dock-hyprla", "match": "nwg-dock-hyprla", "mem": 8e7, "swap": 0.0, "capped": false},
			map[string]any{"unit": "omarchy-iphone.service", "label": "omarchy-iphone", "kind": "", "why": "", "match": "omarchy-iphone", "mem": 1.4e7, "swap": 0.0, "capped": false},
			map[string]any{"unit": "rclone-gdrive.service", "label": "rclone-gdrive", "kind": "desktop", "why": "rclone", "match": "rclone", "mem": 2.4e7, "swap": 0.0, "capped": false},
			map[string]any{"unit": "gphotos-sync.service", "label": "gphotos-sync", "kind": "", "why": "", "match": "gphotos-sync", "mem": 1e7, "swap": 0.0, "capped": false},
		},
		"events": []any{map[string]any{"when": "2026-12-22 22:14:24", "text": "VRAM level 1: 966 MB free"}},
		"config": map[string]any{"effective": eff, "user": map[string]any{}, "defaults": map[string]any{}, "schema": schema, "builtinFreezable": []any{}},
	}
}

func newFx(t *testing.T, replies ...string) *fx {
	x := &fx{t: t, now: t0, ui: baseUI(), replies: replies}
	x.ag = &Agent{Dir: t.TempDir(), Cfg: agentkit.WidgetCfg{MaxAsksPerDay: 200}, Model: agentkit.Model{Name: "test-model"}}
	x.ag.Env = Env{
		Now: func() time.Time { return x.now },
		Run: func(_ time.Duration, name string, args ...string) (string, int) {
			if err := Allowed(name, args); err != nil {
				x.ran = append(x.ran, "REFUSED "+name+" "+strings.Join(args, " "))
				return "", -2
			}
			x.ran = append(x.ran, name+" "+strings.Join(args, " "))
			switch name {
			case "omarchy-memguard":
				b, _ := json.Marshal(x.ui)
				return string(b), 0
			case "ps":
				return "  PID   RSS COMMAND\n 10 16000000 llama-server\n 11 6000000 chrome\n", 0
			case "nvidia-smi":
				return "10, 9000, /usr/bin/llama-server\n", 0
			}
			return "", 0
		},
		Edit: func(op, key, value string) (string, int) {
			if AllowedEdit(op, key, value) != nil {
				x.edits = append(x.edits, "REFUSED "+op+" "+key+" "+value)
				return "", -2
			}
			if x.editErr != "" {
				return `{"ok":false,"error":"` + x.editErr + `"}`, 1
			}
			x.edits = append(x.edits, strings.TrimSpace(op+" "+key+" "+value))
			x.apply(op, key, value)
			return `{"ok":true}`, 0
		},
	}
	x.ag.Call = func(_ context.Context, m []agentkit.Message) (string, error) {
		x.prompts = append(x.prompts, m[len(m)-1].Content)
		i := len(x.prompts) - 1
		if i >= len(x.replies) {
			i = len(x.replies) - 1
		}
		if i < 0 {
			return `{"reply":"ok","actions":[]}`, nil
		}
		return x.replies[i], nil
	}
	return x
}

// apply mirrors what the real guard stores, so a test can see the effect of a click.
func (x *fx) apply(op, key, value string) {
	cfg := x.ui["config"].(map[string]any)
	eff, user := cfg["effective"].(map[string]any), cfg["user"].(map[string]any)
	switch op {
	case "set":
		var f float64
		fmt.Sscan(value, &f)
		eff[key], user[key] = f, f
	case "add":
		eff[key] = append(eff[key].([]any), value)
		user[key] = eff[key]
	case "remove":
		var n []any
		for _, v := range eff[key].([]any) {
			if v != value {
				n = append(n, v)
			}
		}
		if n == nil {
			n = []any{}
		}
		eff[key] = n
	case "reset":
		for k := range user {
			delete(user, k)
		}
	}
}

func (x *fx) setEff(k string, v any) {
	x.ui["config"].(map[string]any)["effective"].(map[string]any)[k] = v
}
func (x *fx) setUser(k string, v any) {
	x.ui["config"].(map[string]any)["user"].(map[string]any)[k] = v
}
func (x *fx) snap() Snapshot { s, err := x.ag.Env.Take(); must(x.t, err); return s }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
