package memagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type notice struct{ level, title, body string }

func collect(n *[]notice) Notifier {
	return func(l, t, b string) { *n = append(*n, notice{l, t, b}) }
}

func writeDRM(t *testing.T, root, card, vendor, render string, vram string, connected bool) {
	t.Helper()
	dev := filepath.Join(root, card, "device")
	must(t, os.MkdirAll(filepath.Join(dev, "drm", render), 0o755))
	must(t, os.WriteFile(filepath.Join(dev, "vendor"), []byte(vendor+"\n"), 0o644))
	if vram != "" {
		must(t, os.WriteFile(filepath.Join(dev, "mem_info_vram_total"), []byte(vram+"\n"), 0o644))
	}
	st := "disconnected"
	if connected {
		st = "connected"
	}
	must(t, os.MkdirAll(filepath.Join(root, card, card+"-DP-1"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, card, card+"-DP-1", "status"), []byte(st+"\n"), 0o644))
}

// this machine: the NVIDIA card drives the monitor, the Radeon 610M does not
func twoGPUs(t *testing.T) string {
	root := t.TempDir()
	writeDRM(t, root, "card0", "0x1002", "renderD129", "536870912", false)
	writeDRM(t, root, "card1", "0x10de", "renderD128", "", true)
	return root
}

func TestDetectSpareIGPU(t *testing.T) {
	root := twoGPUs(t)
	ig, ok := SpareIGPU(DetectGPUs(root))
	if !ok || ig.Render != "/dev/dri/renderD129" || ig.Vendor != "amd" {
		t.Fatalf("%+v %v", ig, ok)
	}
	// only the discrete card: nothing to offload to
	one := t.TempDir()
	writeDRM(t, one, "card0", "0x10de", "renderD128", "", true)
	if _, ok := SpareIGPU(DetectGPUs(one)); ok {
		t.Fatal("a single card has no spare")
	}
	// the integrated GPU drives the monitor itself: it is not spare
	busy := t.TempDir()
	writeDRM(t, busy, "card0", "0x1002", "renderD129", "536870912", true)
	writeDRM(t, busy, "card1", "0x10de", "renderD128", "", false)
	if _, ok := SpareIGPU(DetectGPUs(busy)); ok {
		t.Fatal("an iGPU that drives a monitor is not spare")
	}
	// a second discrete AMD card with 12 GB is not an integrated GPU
	big := t.TempDir()
	writeDRM(t, big, "card0", "0x1002", "renderD129", "12884901888", false)
	writeDRM(t, big, "card1", "0x10de", "renderD128", "", true)
	if _, ok := SpareIGPU(DetectGPUs(big)); ok {
		t.Fatal("a 12 GB card is not an integrated GPU")
	}
	// the monitor sits on an AMD card and the other one is Intel: the rule is about offloading from NVIDIA only
	am := t.TempDir()
	writeDRM(t, am, "card0", "0x8086", "renderD129", "", false)
	writeDRM(t, am, "card1", "0x1002", "renderD128", "12884901888", true)
	if _, ok := SpareIGPU(DetectGPUs(am)); ok {
		t.Fatal("only a discrete NVIDIA card with the monitor makes the iGPU worth using")
	}
	// Intel integrated
	in := t.TempDir()
	writeDRM(t, in, "card0", "0x8086", "renderD129", "", false)
	writeDRM(t, in, "card1", "0x10de", "renderD128", "", true)
	if g, ok := SpareIGPU(DetectGPUs(in)); !ok || g.Vendor != "intel" {
		t.Fatal("intel")
	}
	// no render node: nothing to point Chrome at
	nr := t.TempDir()
	writeDRM(t, nr, "card0", "0x8086", "notarender", "", false)
	writeDRM(t, nr, "card1", "0x10de", "renderD128", "", true)
	if _, ok := SpareIGPU(DetectGPUs(nr)); ok {
		t.Fatal("needs a renderD node")
	}
}

func TestChromeFlagFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "chrome-flags.conf")
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	if ch, err := SetChromeIGPU(f, "", now); err != nil || ch {
		t.Fatalf("disabling a file that does not exist changes nothing: %v %v", ch, err)
	}
	if ch, err := SetChromeIGPU(f, "/dev/dri/renderD129", now); err != nil || !ch {
		t.Fatalf("%v %v", ch, err)
	}
	if got := ChromeIGPU(f); got != "/dev/dri/renderD129" {
		t.Fatalf("%q", got)
	}
	must(t, os.WriteFile(f, []byte("# my flags\n--ozone-platform=wayland\n--render-node-override=/dev/dri/renderD128\n--enable-features=Foo\n"), 0o644))
	if ch, _ := SetChromeIGPU(f, "/dev/dri/renderD129", now); !ch {
		t.Fatal("replaces the old value")
	}
	b, _ := os.ReadFile(f)
	if string(b) != "# my flags\n--ozone-platform=wayland\n--enable-features=Foo\n--render-node-override=/dev/dri/renderD129\n" {
		t.Fatalf("other lines must be kept:\n%s", b)
	}
	if ch, _ := SetChromeIGPU(f, "/dev/dri/renderD129", now); ch {
		t.Fatal("idempotent")
	}
	baks, _ := filepath.Glob(f + ".bak.*")
	if len(baks) == 0 {
		t.Fatal("a backup of the previous file")
	}
	if ch, _ := SetChromeIGPU(f, "", now.Add(time.Second)); !ch {
		t.Fatal("disable")
	}
	b, _ = os.ReadFile(f)
	if string(b) != "# my flags\n--ozone-platform=wayland\n--enable-features=Foo\n" || ChromeIGPU(f) != "" {
		t.Fatalf("%s", b)
	}
	for _, bad := range []string{"/dev/dri/renderD129 --evil", "/etc/passwd", "renderD129", "/dev/dri/card0", "/dev/dri/renderD1\n--x"} {
		if _, err := SetChromeIGPU(f, bad, now); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestWatchIsQuietWhenCalm(t *testing.T) {
	x := newFx(t)
	var n []notice
	res := x.ag.Watch(collect(&n), twoGPUs(t), filepath.Join(t.TempDir(), "flags"))
	if len(n) != 0 || len(res.Notified) != 0 {
		t.Fatalf("%+v", n)
	}
	if len(x.edits) != 0 {
		t.Fatal("watching changes nothing")
	}
	for _, r := range x.ran {
		if strings.HasPrefix(r, "REFUSED") || strings.Contains(r, "set") {
			t.Fatalf("only read-only commands: %v", x.ran)
		}
	}
}

func TestWatchNoticesAreSpacedOut(t *testing.T) {
	x := newFx(t)
	x.ui["service"] = "inactive"
	var n []notice
	flags := filepath.Join(t.TempDir(), "flags")
	x.ag.Watch(collect(&n), t.TempDir(), flags)
	if len(n) != 1 || n[0].level != "warn" || !strings.Contains(n[0].title, "not running") {
		t.Fatalf("%+v", n)
	}
	x.now = x.now.Add(2 * time.Hour)
	x.ag.Watch(collect(&n), t.TempDir(), flags)
	if len(n) != 1 {
		t.Fatalf("the same problem is not repeated within a day: %+v", n)
	}
	x.now = x.now.Add(25 * time.Hour)
	x.ag.Watch(collect(&n), t.TempDir(), flags)
	if len(n) != 2 {
		t.Fatalf("it is mentioned again after a day: %+v", n)
	}
}

func TestWatchMemoryPressureNamesTheApps(t *testing.T) {
	x := newFx(t)
	x.ui["status"].(map[string]any)["ram"].(map[string]any)["availPct"] = 8.0
	var n []notice
	res := x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
	if len(n) != 1 || !strings.Contains(n[0].body, "Chrome") || strings.Contains(n[0].body, "llama") {
		t.Fatalf("only apps the user can close are named (not the model server): %+v", n)
	}
	if len(res.Heavy) != 1 {
		t.Fatalf("%v", res.Heavy)
	}
	if !strings.Contains(n[0].body, "Nothing was closed") {
		t.Fatal("it says it closed nothing")
	}
	// no repeat for 6 hours, then again
	x.now = x.now.Add(5 * time.Hour)
	x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
	if len(n) != 1 {
		t.Fatal("repeated too soon")
	}
	x.now = x.now.Add(2 * time.Hour)
	x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
	if len(n) != 2 {
		t.Fatal("not repeated after 6 hours")
	}
}

func TestWatchPressureTriggers(t *testing.T) {
	for name, set := range map[string]func(r map[string]any){
		"low RAM":  func(r map[string]any) { r["availPct"] = 14.0 },
		"waiting":  func(r map[string]any) { r["psiSome"] = 5.0 },
		"swap 80%": func(r map[string]any) { r["swapPct"] = 80.0 },
	} {
		x := newFx(t)
		set(x.ui["status"].(map[string]any)["ram"].(map[string]any))
		var n []notice
		x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
		if len(n) != 1 {
			t.Errorf("%s must notify", name)
		}
	}
	for name, set := range map[string]func(r map[string]any){
		"RAM 15%":   func(r map[string]any) { r["availPct"] = 15.0 },
		"waiting 4": func(r map[string]any) { r["psiSome"] = 4.9 },
		"swap 79%":  func(r map[string]any) { r["swapPct"] = 79.0 },
	} {
		x := newFx(t)
		set(x.ui["status"].(map[string]any)["ram"].(map[string]any))
		var n []notice
		x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
		if len(n) != 0 {
			t.Errorf("%s must stay quiet: %+v", name, n)
		}
	}
	// pressure but no app is heavy enough: nothing useful to say
	x := newFx(t)
	x.ui["status"].(map[string]any)["ram"].(map[string]any)["availPct"] = 5.0
	for _, a := range x.ui["apps"].([]any) {
		a.(map[string]any)["mem"] = 1e9
	}
	var n []notice
	x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
	if len(n) != 0 {
		t.Fatalf("%+v", n)
	}
}

func withGPUHolders(x *fx, out string) {
	run := x.ag.Env.Run
	x.ag.Env.Run = func(d time.Duration, name string, args ...string) (string, int) {
		if name == "nvidia-smi" {
			return out, 0
		}
		return run(d, name, args...)
	}
}

func TestWatchSuggestsTheIntegratedGPU(t *testing.T) {
	flags := filepath.Join(t.TempDir(), "chrome-flags.conf")
	x := newFx(t)
	vr := x.ui["status"].(map[string]any)["vram"].(map[string]any)
	vr["free"] = 2e9
	withGPUHolders(x, "11, 484, /opt/google/chrome/chrome --type=gpu-process\n12, 7, /opt/1Password/1password\n10, 9000, /usr/bin/llama-server\n")
	var n []notice
	res := x.ag.Watch(collect(&n), twoGPUs(t), flags)
	if !res.IGPU || len(n) != 1 || !strings.Contains(n[0].body, "omarchy-mem igpu enable") || !strings.Contains(n[0].body, "renderD129") {
		t.Fatalf("%+v", n)
	}
	if _, err := os.Stat(flags); err == nil {
		t.Fatal("watching must not write the Chrome flags itself")
	}
	// once a week at most
	x.now = x.now.Add(24 * time.Hour)
	x.ag.Watch(collect(&n), twoGPUs(t), flags)
	if len(n) != 1 {
		t.Fatal("the hint repeats only weekly")
	}
	// already enabled: no hint
	must(t, os.WriteFile(flags, []byte("--render-node-override=/dev/dri/renderD129\n"), 0o644))
	y := newFx(t)
	y.ui["status"].(map[string]any)["vram"].(map[string]any)["free"] = 2e9
	withGPUHolders(y, "11, 484, /opt/google/chrome/chrome\n")
	var m []notice
	y.ag.Watch(collect(&m), twoGPUs(t), flags)
	if len(m) != 0 {
		t.Fatalf("%+v", m)
	}
	// plenty of VRAM free: no reason to bother
	z := newFx(t)
	withGPUHolders(z, "11, 484, /opt/google/chrome/chrome\n")
	var k []notice
	z.ag.Watch(collect(&k), twoGPUs(t), filepath.Join(t.TempDir(), "f"))
	if len(k) != 0 {
		t.Fatalf("%+v", k)
	}
	// the desktop holds almost nothing: no hint
	w := newFx(t)
	w.ui["status"].(map[string]any)["vram"].(map[string]any)["free"] = 2e9
	withGPUHolders(w, "12, 7, /opt/1Password/1password\n10, 9000, /usr/bin/llama-server\n")
	var j []notice
	w.ag.Watch(collect(&j), twoGPUs(t), filepath.Join(t.TempDir(), "f"))
	if len(j) != 0 {
		t.Fatalf("%+v", j)
	}
	// no spare GPU: no hint
	v := newFx(t)
	v.ui["status"].(map[string]any)["vram"].(map[string]any)["free"] = 2e9
	withGPUHolders(v, "11, 484, /opt/google/chrome/chrome\n")
	var h []notice
	v.ag.Watch(collect(&h), t.TempDir(), filepath.Join(t.TempDir(), "f"))
	if len(h) != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestDryRunDoesNotConsumeTheNotice(t *testing.T) {
	x := newFx(t)
	x.ui["service"] = "inactive"
	x.ag.Watch(nil, t.TempDir(), filepath.Join(t.TempDir(), "f"))
	var n []notice
	x.ag.Watch(collect(&n), t.TempDir(), filepath.Join(t.TempDir(), "f"))
	if len(n) != 1 {
		t.Fatalf("the real pass after a dry run must still notify: %+v", n)
	}
}
