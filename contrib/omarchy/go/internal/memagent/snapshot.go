package memagent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

// Snapshot is what `omarchy-memguard ui` reports, plus the top processes by RAM and by VRAM.
type Snapshot struct {
	Service string   `json:"service"`
	Status  Status   `json:"status"`
	Apps    []App    `json:"apps"`
	Events  []Event  `json:"events"`
	Config  Config   `json:"config"`
	Top     []Proc   `json:"top"`
	GPU     []GPUApp `json:"gpu"`
	At      int64    `json:"at"`
}

type Status struct {
	Enabled   bool     `json:"enabled"`
	Level     int      `json:"level"`
	VramLevel int      `json:"vramLevel"`
	Reasons   []string `json:"reasons"`
	RAM       struct {
		AvailPct float64  `json:"availPct"`
		PsiSome  float64  `json:"psiSome"`
		PsiFull  float64  `json:"psiFull"`
		TTE      *float64 `json:"tte"`
		SwapPct  float64  `json:"swapPct"`
		Used     float64  `json:"used"`
		Total    float64  `json:"total"`
		P95      float64  `json:"p95"`
		P99      float64  `json:"p99"`
	} `json:"ram"`
	VRAM struct {
		Used  float64 `json:"used"`
		Total float64 `json:"total"`
		Free  float64 `json:"free"`
		P95   float64 `json:"p95"`
		P99   float64 `json:"p99"`
	} `json:"vram"`
	Frozen    []string `json:"frozen"`
	Throttled []string `json:"throttled"`
	Protected []string `json:"protected"`
	Unloaded  []string `json:"unloaded"`
	Dictation string   `json:"dictation"`
}

type App struct {
	Unit   string  `json:"unit"`
	Label  string  `json:"label"`
	Kind   string  `json:"kind"`
	Why    string  `json:"why"`
	Match  string  `json:"match"`
	Mem    float64 `json:"mem"`
	Swap   float64 `json:"swap"`
	Capped bool    `json:"capped"`
}

type Event struct {
	When string `json:"when"`
	Text string `json:"text"`
}

type Setting struct {
	Key     string  `json:"key"`
	Group   string  `json:"group"`
	Label   string  `json:"label"`
	Unit    string  `json:"unit"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Step    float64 `json:"step"`
	Value   float64 `json:"value"`
	Default float64 `json:"default"`
}

type Config struct {
	Effective map[string]any `json:"effective"`
	User      map[string]any `json:"user"`
	Schema    []Setting      `json:"schema"`
	Builtin   []string       `json:"builtinFreezable"`
}

type Proc struct {
	PID  int     `json:"pid"`
	Name string  `json:"name"`
	RSS  float64 `json:"rss"`
}

type GPUApp struct {
	PID  int     `json:"pid"`
	Name string  `json:"name"`
	MB   float64 `json:"mb"`
}

func (e Env) Take() (Snapshot, error) {
	var s Snapshot
	out, code := e.Run(20*time.Second, "omarchy-memguard", "ui")
	if code != 0 || json.Unmarshal([]byte(out), &s) != nil {
		return Snapshot{}, fmt.Errorf("omarchy-memguard ui did not answer (code %d)", code)
	}
	s.At = e.Now().Unix()
	if o, c := e.Run(5*time.Second, "ps", "-eo", "pid,rss,comm", "--sort=-rss"); c == 0 {
		s.Top = parsePS(o, 10)
	}
	if o, c := e.Run(5*time.Second, "nvidia-smi", "--query-compute-apps=pid,used_memory,name", "--format=csv,noheader,nounits"); c == 0 {
		s.GPU = parseGPU(o)
	}
	return s, nil
}

func parsePS(out string, n int) []Proc {
	var ps []Proc
	for i, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if i == 0 || len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		rss, e2 := strconv.ParseFloat(f[1], 64)
		if e1 != nil || e2 != nil {
			continue
		}
		ps = append(ps, Proc{PID: pid, Name: agentkit.Clean(f[2], 40), RSS: rss * 1024})
		if len(ps) >= n {
			break
		}
	}
	return ps
}

func parseGPU(out string) []GPUApp {
	var gs []GPUApp
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, ",")
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(strings.TrimSpace(f[0]))
		mb, e2 := strconv.ParseFloat(strings.TrimSpace(f[1]), 64)
		if e1 != nil || e2 != nil {
			continue
		}
		name := strings.TrimSpace(f[2])
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		gs = append(gs, GPUApp{PID: pid, Name: agentkit.Clean(name, 40), MB: mb})
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].MB > gs[j].MB })
	return gs
}

func gb(b float64) string { return fmt.Sprintf("%.1f GB", b/1e9) }
func mb(b float64) string {
	if b >= 1e9 {
		return gb(b)
	}
	return fmt.Sprintf("%.0f MB", b/1e6)
}

func (s Snapshot) num(key string) float64 {
	switch v := s.Config.Effective[key].(type) {
	case float64:
		return v
	}
	return 0
}

func (s Snapshot) list(key string) []string {
	var out []string
	if a, ok := s.Config.Effective[key].([]any); ok {
		for _, x := range a {
			if t, ok := x.(string); ok {
				out = append(out, t)
			}
		}
	}
	return out
}

func (s Snapshot) schema(key string) (Setting, bool) {
	for _, x := range s.Config.Schema {
		if x.Key == key {
			return x, true
		}
	}
	return Setting{}, false
}

// Text is the snapshot for the model. App and process names come from the machine: they are cleaned and clipped.
func (s Snapshot) Text() string {
	var b strings.Builder
	st := s.Status
	fmt.Fprintf(&b, "MEMORY GUARD (servicio %s, %s; nivel RAM %d, nivel VRAM %d%s):\n", s.Service, map[bool]string{true: "actúa ante picos", false: "APAGADO: solo mira"}[st.Enabled], st.Level, st.VramLevel,
		map[bool]string{true: "; motivos: " + agentkit.Clean(strings.Join(st.Reasons, "; "), 200), false: ""}[len(st.Reasons) > 0])
	tte := "sin riesgo de agotarse"
	if st.RAM.TTE != nil {
		tte = fmt.Sprintf("se agotaría en %.0f s al ritmo actual", *st.RAM.TTE)
	}
	fmt.Fprintf(&b, "  RAM: %s de %s usados (disponible %.0f %%, p95 %s, p99 %s); espera de procesos por memoria %.1f %% (algunos) / %.1f %% (todos); swap %.0f %%; %s.\n",
		gb(st.RAM.Used), gb(st.RAM.Total), st.RAM.AvailPct, gb(st.RAM.P95), gb(st.RAM.P99), st.RAM.PsiSome, st.RAM.PsiFull, st.RAM.SwapPct, tte)
	if st.VRAM.Total > 0 {
		fmt.Fprintf(&b, "  VRAM: %s de %s usados, libres %s (p95 %s, p99 %s).\n", gb(st.VRAM.Used), gb(st.VRAM.Total), gb(st.VRAM.Free), gb(st.VRAM.P95), gb(st.VRAM.P99))
	}
	if st.Dictation != "" {
		fmt.Fprintf(&b, "  Modelo de dictado: %s.\n", agentkit.Clean(st.Dictation, 60))
	}
	if len(st.Frozen)+len(st.Throttled)+len(st.Unloaded) > 0 {
		fmt.Fprintf(&b, "  Aplicando ahora: pausados %s; con tope %s; descargados %s.\n", agentkit.Clean(strings.Join(st.Frozen, ", "), 120), agentkit.Clean(strings.Join(st.Throttled, ", "), 120), agentkit.Clean(strings.Join(st.Unloaded, ", "), 120))
	}
	b.WriteString("  Apps (código, memoria, swap, tipo; «protegida» = el guardián no la frena):\n")
	for i, a := range s.AppsView() {
		fmt.Fprintf(&b, "    A%d %s — RAM %s, swap %s, tipo %s%s%s\n", i+1, agentkit.Clean(a.Label, 60), mb(a.Mem), mb(a.Swap), map[bool]string{true: a.Kind, false: "común"}[a.Kind != ""],
			map[bool]string{true: ", protegida (" + agentkit.Clean(a.Why, 30) + ")", false: ""}[a.Why != ""], map[bool]string{true: ", con tope de memoria", false: ""}[a.Capped])
	}
	if len(s.Top) > 0 {
		var xs []string
		for _, p := range s.Top[:min(len(s.Top), 8)] {
			xs = append(xs, fmt.Sprintf("%s %s", p.Name, mb(p.RSS)))
		}
		fmt.Fprintf(&b, "  Procesos con más RAM ahora: %s.\n", strings.Join(xs, "; "))
	}
	if len(s.GPU) > 0 {
		var xs []string
		for _, g := range s.GPU {
			xs = append(xs, fmt.Sprintf("%s %.0f MB", g.Name, g.MB))
		}
		fmt.Fprintf(&b, "  Procesos con VRAM: %s.\n", strings.Join(xs, "; "))
	}
	b.WriteString("  Últimos eventos del guardián:\n")
	for i, ev := range s.Events {
		if i >= 12 {
			break
		}
		fmt.Fprintf(&b, "    %s %s\n", ev.When, agentkit.Clean(ev.Text, 140))
	}
	b.WriteString("  Ajustes (valor actual; «*» = cambiado por el usuario; rango permitido):\n")
	for _, x := range s.Config.Schema {
		mark := ""
		if _, ok := s.Config.User[x.Key]; ok {
			mark = "*"
		}
		fmt.Fprintf(&b, "    %s%s = %v %s (por defecto %v, rango %v–%v) — %s\n", x.Key, mark, trim(x.Value), x.Unit, trim(x.Default), trim(x.Min), trim(x.Max), x.Label)
	}
	for _, l := range []string{"protect", "ordinary", "freezable"} {
		fmt.Fprintf(&b, "    lista %s del usuario: %s\n", l, agentkit.Clean(strings.Join(s.list(l), ", "), 300)+map[bool]string{true: "(vacía)", false: ""}[len(s.list(l)) == 0])
	}
	return b.String()
}

func trim(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// AppsView is the list of apps the model may refer to (A1…): the biggest first, at most 25.
func (s Snapshot) AppsView() []App {
	as := append([]App(nil), s.Apps...)
	sort.SliceStable(as, func(i, j int) bool { return as[i].Mem > as[j].Mem })
	if len(as) > 25 {
		as = as[:25]
	}
	return as
}
