package crashagent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)

const border = "Plugins:\n\thyprbars (Vaxry) 1.0\n\n\nBacktrace:\n\t#1 void assertImpl<int&>()\n\t\tRender::GL::draw(CBorderPassElement)\nLog tail:\nx\n"
const aborted = "Backtrace:\n\t\tCEventLoopManager::enterLoop()\n"

func put(t *testing.T, path, s string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) Env {
	d := t.TempDir()
	at := now.Add(-time.Hour).UnixMicro()
	put(t, d+"/.cache/hyprland/hyprlandCrashReport10.txt", border)
	put(t, d+"/.cache/hyprland/hyprlandCrashReport11.txt", aborted)
	put(t, d+"/state/omarchy-freeze/boot-20261226-203232-reset.txt", "x")
	put(t, d+"/state/omarchy-freeze/boot-20261001-000000-reset.txt", "too old")
	put(t, d+"/state/omarchy-freeze/hyprland-current.log", "x")
	put(t, d+"/pacman.log", "[2026-12-27T09:00:00-0500] [ALPM] upgraded hyprland (1 -> 2)\n[2026-12-27T09:00:00-0500] [ALPM] upgraded aether (1 -> 2)\n")
	dumps := fmt.Sprintf(`[{"time":%d,"pid":10,"sig":6,"exe":"/usr/bin/Hyprland"},
		{"time":%d,"pid":12,"sig":11,"exe":"/usr/lib/xdg-desktop-portal-hyprland"},
		{"time":%d,"pid":11,"sig":6,"exe":"/usr/bin/Hyprland"},
		{"time":%d,"pid":13,"sig":5,"exe":"/opt/google/chrome/chrome"}]`, at, at+1000, at+600e6, at)
	return Env{Home: d, State: d + "/state", PacmanLog: d + "/pacman.log", Now: func() time.Time { return now },
		Coredumps: func() ([]byte, error) { return []byte(dumps), nil }}
}

func TestCollectClassifies(t *testing.T) {
	e := setup(t)
	ev := Collect(e)
	if len(ev) != 3 {
		t.Fatalf("want reset + 2 Hyprland crashes, got %+v", ev)
	}
	if ev[0].Kind != KindReset || ev[1].Cause != CauseBorder || ev[2].Cause != CauseAborted {
		t.Fatalf("classification: %+v", ev)
	}
	if len(ev[1].With) != 1 || ev[1].Plugins[0] != "hyprbars" {
		t.Fatalf("portal and plugin: %+v", ev[1])
	}
	f := Facts(e, ev[1], ev)
	if !strings.Contains(f, "no prueba") || strings.Contains(f, "aether") {
		t.Fatalf("facts: %s", f)
	}
}

func fake(t *testing.T, status, configerrors string) (System, *[]string) {
	d := t.TempDir()
	put(t, d+"/hypr/window-guard.lua", "local MAX_TILED = 8\n")
	put(t, d+"/hypr/hyprland.lua", "require(\"default.hypr.omarchy\")\n")
	var ran []string
	return System{Config: d, Run: func(n string, a ...string) (string, error) {
		ran = append(ran, n+" "+strings.Join(a, " "))
		switch {
		case n == "omarchy-lastgood" && a[0] == "status":
			return status, nil
		case n == "hyprctl" && a[0] == "configerrors":
			return configerrors, nil
		}
		return "", nil
	}}, &ran
}

func ids(a []Action) string {
	var s []string
	for _, x := range a {
		s = append(s, x.ID)
	}
	return strings.Join(s, ",")
}

var hyprCrash = Event{Kind: KindCrash, Program: "Hyprland", Cause: CauseBorder, Plugins: []string{"hyprbars"}}

func TestOnlyFittingActions(t *testing.T) {
	s, _ := fake(t, "current: changed since", "")
	if got := ids(Actions(s, hyprCrash)); got != "rollback,block-titlebars,lower-tiled" {
		t.Fatal(got)
	}
	for _, ev := range []Event{{Kind: KindReset}, {Kind: KindCrash, Program: "Hyprland", Cause: CauseAborted}, {Kind: KindCrash, Program: "pipewire"}} {
		if len(Actions(s, ev)) != 0 {
			t.Fatalf("no repairs for %+v", ev)
		}
	}
	s, _ = fake(t, "current: same as good", "")
	if _, err := Apply(s, hyprCrash, ActRollback); err == nil {
		t.Fatal("stale rollback must be refused")
	}
}

func TestApplyEditsAndRevalidates(t *testing.T) {
	s, _ := fake(t, "current: same as good", "")
	for _, id := range []string{ActTiled, ActTitlebars, ActTiled} {
		if _, err := Apply(s, hyprCrash, id); err != nil {
			t.Fatal(id, err)
		}
	}
	b, _ := os.ReadFile(s.Config + "/hypr/window-guard.lua")
	h, _ := os.ReadFile(s.Config + "/hypr/hyprland.lua")
	if string(b) != "local MAX_TILED = 4\n" || !strings.HasPrefix(string(h), `require("hypr.no-titlebars")`) {
		t.Fatalf("%q %q", b, h)
	}
	if got := ids(Actions(s, hyprCrash)); got != "" {
		t.Fatalf("nothing left to offer: %s", got)
	}
}

func TestRejectedConfigIsUndone(t *testing.T) {
	s, _ := fake(t, "", "boom")
	if _, err := Apply(s, hyprCrash, ActTiled); err == nil {
		t.Fatal("expected an error")
	}
	if b, _ := os.ReadFile(s.Config + "/hypr/window-guard.lua"); string(b) != "local MAX_TILED = 8\n" {
		t.Fatalf("not undone: %q", b)
	}
}
