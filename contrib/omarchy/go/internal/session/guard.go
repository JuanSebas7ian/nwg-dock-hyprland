package session

// Guards for restoring: many tiled windows on one workspace get zero or negative
// sizes, and Hyprland 0.57.2 aborts drawing their border. Duplicated browser
// windows are what made a workspace grow on every login.

import (
	"sort"
	"strings"
)

const (
	MaxTiled = 8   // tiled windows per workspace
	MinSide  = 120 // a smaller saved rectangle is not worth rebuilding
)

// Dedupe drops browser windows and web apps showing exactly the same tabs as
// another one, keeping the most recently focused.
func Dedupe(windows []Window) []Window {
	order := make([]int, len(windows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return windows[order[a]].FocusHistoryID < windows[order[b]].FocusHistoryID })
	seen, drop := map[string]bool{}, map[int]bool{}
	for _, i := range order {
		b := windows[i].Browser
		if b == nil || len(b.Tabs) == 0 {
			continue
		}
		key := []string{b.Profile, b.App}
		for _, t := range b.Tabs {
			key = append(key, t.URL)
		}
		k := strings.Join(key, "\x00")
		drop[i], seen[k] = seen[k], true
	}
	var out []Window
	for i, w := range windows {
		if !drop[i] {
			out = append(out, w)
		}
	}
	return out
}

// Unstack keeps at most MaxTiled tiled windows per workspace (the largest ones)
// and turns the rest, and any too small to use, into floating windows.
func Unstack(windows []Window) []Window {
	out := append([]Window{}, windows...)
	area := func(i int) int {
		r, ok := out[i].TileRect()
		if !ok || r[2] < MinSide || r[3] < MinSide {
			return 0
		}
		return r[2] * r[3]
	}
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return area(order[a]) > area(order[b]) })
	tiled, floated := map[string]int{}, 0
	for _, i := range order {
		w := &out[i]
		if w.Floating {
			continue
		}
		_, known := w.TileRect()
		if tiled[w.Workspace] < MaxTiled && (!known || area(i) > 0) {
			tiled[w.Workspace]++
			continue
		}
		step := 40 * (floated % 8)
		floated++
		w.Floating, w.At, w.Size, w.Tile = true, []int{120 + step, 90 + step}, []int{1100, 700}, nil
	}
	return out
}
