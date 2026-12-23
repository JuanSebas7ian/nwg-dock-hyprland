package memagent

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// GPUInfo is one graphics card as the kernel lists it.
type GPUInfo struct {
	Card      string `json:"card"`   // card0
	Render    string `json:"render"` // /dev/dri/renderD129
	Vendor    string `json:"vendor"` // amd | nvidia | intel | other
	Display   bool   `json:"display"`
	VRAMBytes int64  `json:"vramBytes"`
}

var cardRe = regexp.MustCompile(`^card\d+$`)
var renderRe = regexp.MustCompile(`^/dev/dri/renderD\d+$`)

func rd(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

// DetectGPUs reads /sys/class/drm (sysRoot) and says which cards drive a monitor.
func DetectGPUs(sysRoot string) []GPUInfo {
	var out []GPUInfo
	cards, _ := filepath.Glob(filepath.Join(sysRoot, "card*"))
	sort.Strings(cards)
	for _, c := range cards {
		name := filepath.Base(c)
		if !cardRe.MatchString(name) {
			continue
		}
		g := GPUInfo{Card: name}
		switch rd(filepath.Join(c, "device", "vendor")) {
		case "0x1002":
			g.Vendor = "amd"
		case "0x10de":
			g.Vendor = "nvidia"
		case "0x8086":
			g.Vendor = "intel"
		default:
			g.Vendor = "other"
		}
		if r, _ := filepath.Glob(filepath.Join(c, "device", "drm", "renderD*")); len(r) > 0 {
			g.Render = "/dev/dri/" + filepath.Base(r[0])
		}
		if cs, _ := filepath.Glob(filepath.Join(c, name+"-*", "status")); len(cs) > 0 {
			for _, s := range cs {
				if rd(s) == "connected" {
					g.Display = true
				}
			}
		}
		fmt.Sscan(rd(filepath.Join(c, "device", "mem_info_vram_total")), &g.VRAMBytes)
		out = append(out, g)
	}
	return out
}

// SpareIGPU returns the integrated GPU that drives no monitor while another card does: the one basic desktop
// programs can use so the discrete GPU's VRAM is left to the models.
func SpareIGPU(gs []GPUInfo) (GPUInfo, bool) {
	display := false
	for _, g := range gs {
		if g.Display && g.Vendor == "nvidia" {
			display = true
		}
	}
	for _, g := range gs {
		integrated := g.Vendor == "intel" || g.Vendor == "amd" && g.VRAMBytes <= 2<<30
		if display && integrated && !g.Display && renderRe.MatchString(g.Render) {
			return g, true
		}
	}
	return GPUInfo{}, false
}

const renderFlag = "--render-node-override="

// ChromeIGPU reports whether the Chrome flags file already sends Chrome to a render node.
func ChromeIGPU(flagsFile string) string {
	b, _ := os.ReadFile(flagsFile)
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), renderFlag); ok {
			return v
		}
	}
	return ""
}

// SetChromeIGPU adds (render != "") or removes the render-node flag, keeping every other line. The first change keeps a
// dated backup. It only accepts a /dev/dri/renderD<n> path. It never restarts Chrome: the flag applies at its next start.
func SetChromeIGPU(flagsFile, render string, now time.Time) (bool, error) {
	if render != "" && !renderRe.MatchString(render) {
		return false, fmt.Errorf("«%s» is not a render node", render)
	}
	old, err := os.ReadFile(flagsFile)
	exists := err == nil
	var keep []string
	for _, l := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		if l == "" && !exists || strings.HasPrefix(strings.TrimSpace(l), renderFlag) {
			continue
		}
		keep = append(keep, l)
	}
	if render != "" {
		keep = append(keep, renderFlag+render)
	}
	next := strings.Join(keep, "\n")
	if len(keep) > 0 {
		next += "\n"
	}
	if exists && next == string(old) || !exists && render == "" {
		return false, nil
	}
	if exists {
		bak := flagsFile + ".bak." + now.Format("20060102-150405") + "-igpu"
		if err := os.WriteFile(bak, old, 0o600); err != nil {
			return false, err
		}
	}
	tmp := flagsFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(next), 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, flagsFile)
}
