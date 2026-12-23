package memagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

// Notifier shows one desktop notice (level: warn | info). Nil only records.
type Notifier func(level, title, body string)

const (
	renotifyHeavy = 6 * time.Hour
	renotifyGuard = 24 * time.Hour
	renotifyIGPU  = 7 * 24 * time.Hour
	heavyAppBytes = 3e9 // an app holding this much counts as heavy when the machine is under pressure
)

// WatchResult is what one pass noticed.
type WatchResult struct {
	Notified []string `json:"notified"`
	Heavy    []string `json:"heavy"`
	IGPU     bool     `json:"igpuHint"`
}

// Watch is the periodic, model-free look: it never changes anything and never closes or freezes an app. It
// warns about (1) the guard being down or off, (2) memory pressure with the apps that hold most memory, and (3) desktop
// programs holding VRAM while a spare integrated GPU could carry them. Each notice repeats only after a while.
func (g *Agent) Watch(notify Notifier, sysRoot, chromeFlags string) WatchResult {
	var res WatchResult
	s, err := g.Env.Take()
	if err != nil {
		return res
	}
	now := g.now()
	seenPath := filepath.Join(g.Dir, "watch-seen.json")
	seen := map[string]int64{}
	if b, err := os.ReadFile(seenPath); err == nil {
		_ = json.Unmarshal(b, &seen)
	}
	say := func(key string, every time.Duration, level, title, body string) {
		if last, ok := seen[key]; ok && now.Sub(time.Unix(last, 0)) < every {
			return
		}
		seen[key] = now.Unix()
		res.Notified = append(res.Notified, key)
		if notify != nil {
			notify(level, title, body)
		}
	}
	for _, in := range Insights(s, now) {
		if in.Key == "service-down" || in.Key == "guard-off" {
			say(in.Key, renotifyGuard, "warn", in.Title, in.Detail)
		}
	}
	st := s.Status
	pressure := st.RAM.AvailPct > 0 && st.RAM.AvailPct < 15 || st.RAM.PsiSome >= 5 || st.RAM.SwapPct >= 80
	if pressure {
		var top []string
		for _, a := range s.AppsView() {
			if a.Kind == "" && a.Mem >= heavyAppBytes && len(top) < 3 {
				top = append(top, fmt.Sprintf("%s %s", agentClean(a.Label), gb(a.Mem)))
			}
		}
		res.Heavy = top
		if len(top) > 0 {
			say("heavy", renotifyHeavy, "info", "Memory is tight",
				fmt.Sprintf("RAM free %.0f%%, swap %.0f%%. Heaviest apps: %s. Nothing was closed; closing one of them frees the most.", st.RAM.AvailPct, st.RAM.SwapPct, strings.Join(top, ", ")))
		}
	}
	if h := g.igpuHint(s, sysRoot, chromeFlags); h != "" {
		res.IGPU = true
		say("igpu", renotifyIGPU, "info", "The integrated GPU is free", h)
	}
	if b, err := json.Marshal(seen); err == nil && notify != nil { // a dry run must not use up a real notice
		agentkit.WriteFile(seenPath, b)
	}
	return res
}

// desktopGPU lists the programs that are not models but hold VRAM on the discrete card.
func desktopVRAM(s Snapshot) float64 {
	var mb float64
	for _, p := range s.GPU {
		n := strings.ToLower(p.Name)
		for _, k := range []string{"chrome", "electron", "claude-desktop", "1password", "firefox", "slack", "discord", "code"} {
			if strings.Contains(n, k) {
				mb += p.MB
				break
			}
		}
	}
	return mb
}

func (g *Agent) igpuHint(s Snapshot, sysRoot, chromeFlags string) string {
	ig, ok := SpareIGPU(DetectGPUs(sysRoot))
	if !ok || ChromeIGPU(chromeFlags) != "" {
		return ""
	}
	if mb := desktopVRAM(s); mb >= 400 && s.Status.VRAM.Total > 0 && s.Status.VRAM.Free < 3e9 {
		return fmt.Sprintf("Browser and desktop apps hold %.0f MB of the discrete GPU's VRAM and only %s is free. The integrated GPU (%s) drives no monitor: `omarchy-mem igpu enable` sends Chrome to it at its next start.", mb, gb(s.Status.VRAM.Free), ig.Render)
	}
	return ""
}
