package session

import "testing"

func browser(focus int, urls ...string) Window {
	b := &BrowserWindow{Profile: "Default"}
	for _, u := range urls {
		b.Tabs = append(b.Tabs, Tab{URL: u})
	}
	return Window{Class: "google-chrome", Workspace: "1", FocusHistoryID: focus, Browser: b}
}

func TestDedupe(t *testing.T) {
	got := Dedupe([]Window{browser(5, "a"), browser(1, "a"), browser(2, "a", "b"), {Class: "foot"}, {Class: "foot"}})
	if len(got) != 4 || got[0].FocusHistoryID != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestUnstack(t *testing.T) {
	var in []Window
	for i := 0; i < 20; i++ {
		in = append(in, Window{Workspace: "1", At: []int{0, 0}, Size: []int{200 + i, 200}})
	}
	in = append(in, Window{Workspace: "2", At: []int{0, 0}, Size: []int{0, -13}})
	in = append(in, Window{Workspace: "3", At: []int{0, 0}, Size: []int{2536, 1390}})
	got := Unstack(in)
	tiled := map[string]int{}
	for _, w := range got {
		if !w.Floating {
			tiled[w.Workspace]++
		} else if w.Size[0] < MinSide || w.Size[1] < MinSide {
			t.Fatalf("floating window too small: %v", w.Size)
		}
	}
	if len(got) != len(in) || tiled["1"] != MaxTiled || tiled["2"] != 0 || tiled["3"] != 1 {
		t.Fatalf("tiled %v", tiled)
	}
	if got[0].Floating == false || got[19].Floating {
		t.Fatal("the largest windows must stay tiled")
	}
	if in[0].Floating {
		t.Fatal("input modified")
	}
}
