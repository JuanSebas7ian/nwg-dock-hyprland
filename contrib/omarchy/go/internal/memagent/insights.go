package memagent

import (
	"fmt"
	"strings"
	"time"
)

// Insight is something the code noticed (never the model): what it means and, when there is a sensible fix, one change
// the user can apply with a click. The model only explains these; it cannot add, remove or downgrade them.
type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // warn | info
	Title  string  `json:"title"`
	Detail string  `json:"detail"`
	Action *Action `json:"action,omitempty"`
}

// Insights reads a snapshot (and the time) and returns what is worth knowing, most important first.
func Insights(s Snapshot, now time.Time) []Insight {
	var out []Insight
	add := func(i Insight) { out = append(out, i) }
	st := s.Status
	if s.Service != "active" {
		add(Insight{Key: "service-down", Level: "warn", Title: "The guard is not running", Detail: "Nothing is protecting against RAM or VRAM spikes. Start it with: systemctl --user restart omarchy-memguard (the panel's «Start» does the same)."})
	}
	if !st.Enabled && s.Service == "active" {
		add(Insight{Key: "guard-off", Level: "warn", Title: "The guard is only watching", Detail: "It is switched off (enabled = 0): it will not pause jobs, cap apps or free VRAM. Switch it back on if that was not on purpose.", Action: setAction("enabled", 1, "Switch the guard back on")})
	}
	if st.RAM.Total > 0 && st.RAM.P99/st.RAM.Total > 0.9 {
		add(Insight{Key: "ram-tight", Level: "warn", Title: "RAM often almost full", Detail: fmt.Sprintf("In the last hour RAM peaked at %s of %s (p99). With swap and zram that is survivable, but a leak or one more big app would be felt.", gb(st.RAM.P99), gb(st.RAM.Total))})
	}
	if st.RAM.SwapPct >= 60 && st.RAM.PsiSome < 1 {
		add(Insight{Key: "swap-cold", Level: "info", Title: "Swap is high but nothing waits", Detail: fmt.Sprintf("Swap is %.0f %% yet work waits only %.1f %% for memory: it holds cold pages of idle apps (zram), which is the intended use. No action needed.", st.RAM.SwapPct, st.RAM.PsiSome)})
	}
	// frequent VRAM notices while a model stays loaded
	n := 0
	for _, e := range s.Events {
		if strings.HasPrefix(e.Text, "VRAM level") && within(e.When, now, 24*time.Hour) {
			n++
		}
	}
	if n >= 6 {
		cur := s.num("vramWarnFreeMB")
		next := cur - 500
		in := Insight{Key: "vram-notices", Level: "info", Title: fmt.Sprintf("%d VRAM notices in the last day", n),
			Detail: fmt.Sprintf("It warns when free VRAM drops below %v MB while someone asks for more. If it fires only because a model stays loaded, you can let it warn a bit later.", trim(cur))}
		if sc, ok := s.schema("vramWarnFreeMB"); ok && next >= sc.Min && s.CheckSet("vramWarnFreeMB", next, "") == nil {
			in.Action = setAction("vramWarnFreeMB", next, fmt.Sprintf("Warn about VRAM below %v MB (now %v)", trim(next), trim(cur)))
		}
		add(in)
	}
	// big app sitting in swap: informational
	for _, a := range s.AppsView() {
		if a.Swap > 4e9 && a.Kind == "" && st.RAM.PsiSome < 1 {
			add(Insight{Key: "cold-app", Level: "info", Title: agentClean(a.Label) + " lives mostly in swap", Detail: fmt.Sprintf("%s of it is in swap and %s in RAM; the guard gave its cold memory to zram. It will be slow for a moment when you come back to it.", mb(a.Swap), mb(a.Mem))})
			break
		}
	}
	if len(s.GPU) > 0 && st.VRAM.Total > 0 && st.VRAM.Free < 1.5e9 {
		add(Insight{Key: "vram-held", Level: "info", Title: "VRAM is held by " + agentClean(s.GPU[0].Name), Detail: fmt.Sprintf("%.0f MB of VRAM (%s free). A language model stays resident until it idles out; this is normal while it is loaded.", s.GPU[0].MB, gb(st.VRAM.Free))})
	}
	if len(out) == 0 {
		add(Insight{Key: "all-calm", Level: "info", Title: "All calm", Detail: "No pressure, no waiting, nothing applied."})
	}
	return out
}

func setAction(key string, v float64, label string) *Action {
	return &Action{Type: "set", Key: key, Value: trim(v), Label: label}
}

func agentClean(s string) string {
	if len(s) > 50 {
		return s[:50]
	}
	return s
}

func within(when string, now time.Time, d time.Duration) bool {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", when, time.Local)
	return err == nil && now.Sub(t) < d && now.Sub(t) > -time.Minute
}

// InsightsText is the block the model reads.
func InsightsText(in []Insight) string {
	var b strings.Builder
	b.WriteString("OBSERVACIONES CALCULADAS POR CÓDIGO (no las cambies ni las niegues):\n")
	for _, i := range in {
		fmt.Fprintf(&b, "  [%s] %s — %s%s\n", i.Level, i.Title, i.Detail, map[bool]string{true: " (hay un cambio sugerido: «" + labelOf(i.Action) + "», con clic)", false: ""}[i.Action != nil])
	}
	return b.String()
}

func labelOf(a *Action) string {
	if a == nil {
		return ""
	}
	return a.Label
}
