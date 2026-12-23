package aiagent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"omarchy/internal/agentkit"
)

var t0 = time.Date(2026, 12, 22, 22, 30, 0, 0, time.Local)

const GiB = int64(1 << 30)

type fx struct {
	mem     Mem
	t       *testing.T
	ag      *Agent
	now     time.Time
	status  map[string]any
	files   map[string]any // hf-files answers by repo
	ran     []string
	acts    []string
	actCode int
	actOut  string
	replies []string
	prompts []string
	units   string // output of list-units
}

func mdl(id, src string, size int64, status, fit string, ctx, native int) map[string]any {
	return map[string]any{"id": id, "name": id, "source": src, "size": float64(size), "quant": "Q4_K_M", "status": status, "fit": fit, "ctx": float64(ctx), "nativeCtx": float64(native), "moe": false, "cache": "q8_0", "arch": "llama"}
}

func baseStatus() map[string]any {
	return map[string]any{
		"backend": "llama",
		"llama": map[string]any{"running": true, "pendingRestart": false, "defaultModel": "flint-v1.1-ud-q3_k_xl", "models": []any{
			mdl("flint-v1.1-ud-q3_k_xl", "hf", 17*GiB, "unloaded", "partial", 32768, 262144),
			mdl("gemma4-12b", "hf", 7*GiB, "loaded", "gpu", 65536, 131072),
			mdl("qwen-big-70b", "hf", 40*GiB, "unloaded", "cpu", 8192, 32768),
			mdl("qwen2.5-coder-7b", "ollama", 5*GiB, "unloaded", "gpu", 32768, 32768),
		}},
		"ollama":   map[string]any{"running": true, "version": "0.40", "models": []any{map[string]any{"name": "embeddinggemma:latest", "size": float64(GiB / 2), "family": "gemma3", "params": "300M", "quant": "BF16", "loaded": false}}},
		"gpu":      map[string]any{"name": "RTX 3060", "total": float64(12 * GiB), "used": float64(7 * GiB), "free": float64(5 * GiB)},
		"diskFree": float64(120 * GiB),
		"decider":  map[string]any{"up": true, "model": "decider-2b-4bit"},
		"config":   map[string]any{"idleSeconds": 900.0, "maxLoaded": 1.0, "autoTune": true, "defaults": map[string]any{}, "models": map[string]any{}},
	}
}

func newFx(t *testing.T, replies ...string) *fx {
	x := &fx{t: t, mem: Mem{OK: true, Avail: 20 * GiB, SwapTotal: 30 * GiB, SwapUsed: 2 * GiB}, now: t0, status: baseStatus(), replies: replies, files: map[string]any{}}
	x.files["acme/Coder-7B-GGUF"] = map[string]any{"ok": true, "files": []any{
		map[string]any{"quant": "Q4_K_M", "size": float64(5 * GiB), "fit": "gpu", "files": []any{"a.gguf"}},
		map[string]any{"quant": "Q8_0", "size": float64(8 * GiB), "fit": "gpu", "mmproj": "mm.gguf"},
		map[string]any{"quant": "F16", "size": float64(15 * GiB), "fit": "partial"},
	}}
	x.files["acme/Giant-70B-GGUF"] = map[string]any{"ok": true, "files": []any{
		map[string]any{"quant": "Q4_K_M", "size": float64(40 * GiB), "fit": "cpu"},
		map[string]any{"quant": "IQ2_XS", "size": float64(24 * GiB), "fit": "partial"},
	}}
	x.ag = &Agent{Dir: t.TempDir(), Cfg: agentkit.WidgetCfg{MaxAsksPerDay: 200}, Model: agentkit.Model{Name: "gemma4-12b"}}
	x.ag.Env = Env{
		Now: func() time.Time { return x.now },
		Mem: func() Mem { return x.mem },
		Run: func(_ time.Duration, name string, args ...string) (string, int) {
			if err := Allowed(name, args); err != nil {
				x.ran = append(x.ran, "REFUSED "+name+" "+strings.Join(args, " "))
				return "", -2
			}
			x.ran = append(x.ran, name+" "+strings.Join(args, " "))
			switch {
			case name == "systemctl":
				return x.units, 0
			case args[0] == "status":
				b, _ := json.Marshal(x.status)
				return string(b), 0
			case args[0] == "hf-search":
				return `{"results":[{"name":"acme/Coder-7B-GGUF","description":"text-generation · 2k likes","pulls":"1M"},{"name":"acme/Giant-70B-GGUF","description":"big","pulls":"3M"},{"name":"bad name/x","description":"","pulls":""}]}`, 0
			case args[0] == "hf-files":
				if v, ok := x.files[args[1]]; ok {
					b, _ := json.Marshal(v)
					return string(b), 0
				}
				return `{"ok":false,"error":"nope"}`, 1
			case args[0] == "ollama-search":
				return `{"results":[{"name":"llama3.1","description":"Meta","sizes":["8b","70b"]},{"name":"tiny","description":"x","sizes":[]}]}`, 0
			}
			return "{}", 0
		},
		Act: func(args ...string) (string, int) {
			if AllowedAct(args) != nil {
				x.acts = append(x.acts, "REFUSED "+strings.Join(args, " "))
				return "", -2
			}
			if x.actCode != 0 {
				return x.actOut, x.actCode
			}
			x.acts = append(x.acts, strings.Join(args, " "))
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

func (x *fx) llama() map[string]any { return x.status["llama"].(map[string]any) }
func (x *fx) set(id string, kv map[string]any) {
	for _, m := range x.llama()["models"].([]any) {
		if m.(map[string]any)["id"] == id {
			for k, v := range kv {
				m.(map[string]any)[k] = v
			}
		}
	}
}
func (x *fx) snap() Snapshot {
	s, err := x.ag.Env.Take()
	if err != nil {
		x.t.Fatal(err)
	}
	s.Self = x.ag.Model.Name
	return s
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
