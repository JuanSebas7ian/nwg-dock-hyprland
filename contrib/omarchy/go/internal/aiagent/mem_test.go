package aiagent

import (
	"context"
	"strings"
	"testing"
)

func TestParseMem(t *testing.T) {
	m := parseMem("MemTotal: 32000000 kB\nMemAvailable:   10485760 kB\nSwapTotal: 4194304 kB\nSwapFree: 2097152 kB\n",
		"some avg10=1.50 avg60=0.00 avg300=0.00 total=1\nfull avg10=7.25 avg60=1.00 avg300=0.50 total=2\n")
	if !m.OK || m.Avail != 10*GiB || m.SwapTotal != 4*GiB || m.SwapUsed != 2*GiB || m.PSIFull != 7.25 {
		t.Fatalf("%+v", m)
	}
	if parseMem("", "").OK || parseMem("MemTotal: 1 kB\n", "").OK {
		t.Fatal("without MemAvailable the reading is unknown")
	}
	if real := ReadMem(); !real.OK || real.Avail <= 0 {
		t.Fatalf("the real /proc must be readable: %+v", real)
	}
}

func TestLoadRefusedWhenMemoryIsShort(t *testing.T) {
	cases := []struct {
		name  string
		mod   func(x *fx)
		model string
		want  string // "" = allowed
	}{
		{"healthy, fits on the GPU", func(x *fx) {}, "qwen2.5-coder-7b", ""},
		{"healthy, partial model spills into RAM", func(x *fx) {}, "flint-v1.1-ud-q3_k_xl", ""},
		{"partial model, RAM too short", func(x *fx) { x.mem.Avail = 9 * GiB }, "flint-v1.1-ud-q3_k_xl", "push the machine into swap"},
		{"partial model, RAM just enough", func(x *fx) { x.mem.Avail = 11 * GiB }, "flint-v1.1-ud-q3_k_xl", ""},
		{"gpu model, almost no RAM", func(x *fx) { x.mem.Avail = GiB }, "qwen2.5-coder-7b", "of RAM is available"},
		{"system waiting for memory", func(x *fx) { x.mem.PSIFull = 6 }, "qwen2.5-coder-7b", "waiting for memory"},
		{"a little waiting is fine", func(x *fx) { x.mem.PSIFull = 4 }, "qwen2.5-coder-7b", ""},
		{"swap nearly full", func(x *fx) { x.mem.SwapUsed = 22 * GiB }, "qwen2.5-coder-7b", "swap is 73% full"},
		{"swap busy but below the limit", func(x *fx) { x.mem.SwapUsed = 20 * GiB }, "qwen2.5-coder-7b", ""},
		{"no swap at all is not a refusal", func(x *fx) { x.mem.SwapTotal, x.mem.SwapUsed = 0, 0 }, "qwen2.5-coder-7b", ""},
		{"other programs hold the VRAM", func(x *fx) {
			x.set("gemma4-12b", map[string]any{"status": "unloaded"})
			x.status["gpu"] = map[string]any{"name": "RTX 3060", "total": float64(12 * GiB), "used": float64(10 * GiB), "free": float64(2 * GiB)}
		}, "qwen2.5-coder-7b", "of VRAM"},
		{"the loaded model gives its VRAM back", func(x *fx) {
			x.status["gpu"] = map[string]any{"name": "RTX 3060", "total": float64(12 * GiB), "used": float64(11 * GiB), "free": float64(GiB)}
		}, "qwen2.5-coder-7b", ""},
		{"memory unknown: not blocked", func(x *fx) { x.mem = Mem{} }, "flint-v1.1-ud-q3_k_xl", ""},
	}
	for _, c := range cases {
		x := newFx(t)
		c.mod(x)
		err := x.snap().CheckLoad(c.model)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v (want %q)", c.name, err, c.want)
		}
	}
}

func TestClickRechecksMemory(t *testing.T) {
	x := newFx(t, `{"reply":"ok","actions":[{"type":"load","ref":"M4"}]}`)
	if ans := ask(x, "carga el coder"); len(ans.Proposals) != 1 {
		t.Fatalf("%+v", ans)
	}
	x.mem.PSIFull = 12 // the machine got into trouble between the question and the click
	if _, err := x.ag.Apply(context.Background(), "a1"); err == nil || len(x.acts) != 0 {
		t.Fatalf("%v %v", err, x.acts)
	}
	y := newFx(t, `{"reply":"ok","actions":[{"type":"load","ref":"M1"}]}`)
	y.mem.Avail = 5 * GiB
	if ans := ask(y, "carga flint"); len(ans.Proposals) != 0 || !strings.Contains(strings.Join(ans.Dropped, " "), "swap") {
		t.Fatalf("a load that would saturate must not even be proposed: %+v", ans)
	}
}

func TestMemoryIsInTheModelsContext(t *testing.T) {
	x := newFx(t)
	if txt := x.snap().Text(); !strings.Contains(txt, "Memoria: RAM disponible 20.0 GB") {
		t.Fatalf("%s", txt)
	}
	x.mem = Mem{}
	if strings.Contains(x.snap().Text(), "Memoria:") {
		t.Fatal("unknown memory is not invented")
	}
}

func TestMemoryBoundaries(t *testing.T) {
	gpu := func(x *fx, used, free int64) {
		x.status["gpu"] = map[string]any{"name": "RTX 3060", "total": float64(12 * GiB), "used": float64(used), "free": float64(free)}
	}
	// the desktop needs 1 GB of VRAM after the load: 8 GB of weights + KV = 9 GB, only 9.5 GB can be freed
	x := newFx(t)
	x.set("qwen2.5-coder-7b", map[string]any{"size": float64(8 * GiB)})
	gpu(x, 7*GiB, 5*GiB/2)
	if err := x.snap().CheckLoad("qwen2.5-coder-7b"); err == nil || !strings.Contains(err.Error(), "VRAM") {
		t.Fatalf("the VRAM margin: %v", err)
	}
	// the loaded model can give back at most what the GPU says is in use
	y := newFx(t)
	y.set("qwen2.5-coder-7b", map[string]any{"size": float64(10 * GiB)})
	gpu(y, 5*GiB, 7*GiB) // gemma says 7 GB but only 5 GB are in use: 12 GB can be freed, 11.25+1 are needed
	if err := y.snap().CheckLoad("qwen2.5-coder-7b"); err == nil {
		t.Fatal("a loaded model cannot give back more VRAM than is in use")
	}
	// a model that spills nothing still needs the 3 GB RAM margin
	z := newFx(t)
	z.set("qwen2.5-coder-7b", map[string]any{"fit": "partial"})
	z.mem.Avail = 2900 << 20
	if err := z.snap().CheckLoad("qwen2.5-coder-7b"); err == nil {
		t.Fatal("RAM margin")
	}
	z.mem.Avail = 4 * GiB
	if err := z.snap().CheckLoad("qwen2.5-coder-7b"); err != nil {
		t.Fatal(err)
	}
}
