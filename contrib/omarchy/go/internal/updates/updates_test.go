package updates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func cur(sig string, total int, risk string) State {
	return State{Total: total, Signature: sig, Risk: risk, BootID: "b1"}
}

func TestNewUpdatesNotifyOnce(t *testing.T) {
	cfg := DefaultConfig()
	n, st := Decide(State{}, cur("a", 5, RiskOK), cfg, t0)
	if n == nil || n.Critical || !n.Action || st.NotifiedSig != "a" {
		t.Fatalf("%+v %+v", n, st)
	}
	prev := st
	n, st = Decide(prev, cur("a", 5, RiskOK), cfg, t0.Add(6*time.Hour))
	if n != nil || st.NotifiedSig != "a" || st.NotifiedAt != prev.NotifiedAt {
		t.Fatalf("same set told twice: %+v", n)
	}
}

func TestChangedSetNotifiesAgain(t *testing.T) {
	cfg := DefaultConfig()
	_, st := Decide(State{}, cur("a", 5, RiskOK), cfg, t0)
	n, _ := Decide(st, cur("b", 7, RiskOK), cfg, t0.Add(time.Hour))
	if n == nil {
		t.Fatal("a new set of updates must notify")
	}
}

func TestRemindAfterDays(t *testing.T) {
	cfg := DefaultConfig() // 3 days
	_, st := Decide(State{}, cur("a", 5, RiskOK), cfg, t0)
	if n, _ := Decide(st, cur("a", 5, RiskOK), cfg, t0.Add(2*24*time.Hour)); n != nil {
		t.Fatal("too early to remind")
	}
	n, st2 := Decide(st, cur("a", 5, RiskOK), cfg, t0.Add(3*24*time.Hour))
	if n == nil || st2.NotifiedAt == st.NotifiedAt {
		t.Fatal("must remind after 3 days")
	}
	cfg.RemindDays = 0
	if n, _ := Decide(st, cur("a", 5, RiskOK), cfg, t0.Add(30*24*time.Hour)); n != nil {
		t.Fatal("remindDays 0 never repeats")
	}
}

func TestBlockedIsCriticalWithoutAction(t *testing.T) {
	s := cur("a", 9, RiskBlocked)
	s.RiskLines = []string{"FAIL C01 x", "FAIL C02 y", "FAIL C03 z"}
	n, _ := Decide(State{}, s, DefaultConfig(), t0)
	if n == nil || !n.Critical || n.Action {
		t.Fatalf("%+v", n)
	}
}

func TestOfflineNeverAlarms(t *testing.T) {
	s := cur("a", 0, RiskUnknown)
	s.Error = "checkupdates failed (offline?)"
	prev := State{NotifiedSig: "old", NotifiedAt: 5}
	n, st := Decide(prev, s, DefaultConfig(), t0)
	if n != nil || st.NotifiedSig != "old" {
		t.Fatalf("%+v %+v", n, st)
	}
}

func TestNothingPendingClearsMemory(t *testing.T) {
	prev := State{NotifiedSig: "a", NotifiedAt: 5}
	n, st := Decide(prev, cur(Signature(nil), 0, RiskOK), DefaultConfig(), t0)
	if n != nil || st.NotifiedSig != "" {
		t.Fatalf("%+v %+v", n, st)
	}
	// and the next batch notifies even if it were the same signature as before
	if n, _ := Decide(st, cur("a", 3, RiskOK), DefaultConfig(), t0); n == nil {
		t.Fatal("a returning batch must notify")
	}
}

func TestRebootNoticeOncePerBoot(t *testing.T) {
	s := cur(Signature(nil), 0, RiskOK)
	s.Reboot = true
	n, st := Decide(State{}, s, DefaultConfig(), t0)
	if n == nil || n.Title != "Reboot to load the new drivers" {
		t.Fatalf("%+v", n)
	}
	if n, _ := Decide(st, s, DefaultConfig(), t0.Add(time.Hour)); n != nil {
		t.Fatal("reboot told twice in the same boot")
	}
	s.BootID = "b2"
	if n, _ := Decide(st, s, DefaultConfig(), t0.Add(time.Hour)); n == nil {
		t.Fatal("still pending after another boot: tell again")
	}
}

func TestSignatureIgnoresOrder(t *testing.T) {
	a := []Pkg{{Name: "x", To: "1"}, {Name: "y", To: "2"}}
	b := []Pkg{{Name: "y", To: "2"}, {Name: "x", To: "1"}}
	if Signature(a) != Signature(b) || Signature(a) == Signature([]Pkg{{Name: "x", To: "1"}}) {
		t.Fatal("signature")
	}
}

func TestConfigSetClampsAndValidates(t *testing.T) {
	c, err := Set(DefaultConfig(), "intervalHours", "9999")
	if err != nil || c.IntervalHours != 168 {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Set(c, "intervalHours", "x"); err == nil {
		t.Fatal("non numeric must fail")
	}
	if _, err := Set(c, "nope", "1"); err == nil {
		t.Fatal("unknown key must fail")
	}
	c, _ = Set(c, "autoCheck", "off")
	if c.AutoCheck {
		t.Fatal("off")
	}
}

func TestStateRoundTripAndMissingFiles(t *testing.T) {
	dir := t.TempDir()
	if c := LoadConfig(filepath.Join(dir, "none.json")); c != DefaultConfig() {
		t.Fatalf("%+v", c)
	}
	p := StatePath(dir)
	if err := SaveState(p, State{Total: 3, Signature: "z"}); err != nil {
		t.Fatal(err)
	}
	if s := LoadState(p); s.Total != 3 || s.Signature != "z" {
		t.Fatalf("%+v", s)
	}
}

func withAuto(s State, a *AutoStatus) State { s.Auto = a; return s }

func TestAutoAppliedIsToldOncePerRun(t *testing.T) {
	cfg := DefaultConfig()
	a := &AutoStatus{Mode: "safe", Result: "applied", RunID: "100", Reason: "installed 3 low-risk packages", Packages: []string{"a", "b", "c"}, Snapshot: float64(42)}
	n, st := Decide(State{}, withAuto(cur("", 0, RiskOK), a), cfg, t0)
	if n == nil || n.Critical || n.Action || n.Title != "3 packages updated automatically" || st.AutoNotified != "100" {
		t.Fatalf("%+v %+v", n, st)
	}
	if want := "installed 3 low-risk packages · snapshot #42 to go back"; n.Body != want {
		t.Fatalf("body %q", n.Body)
	}
	n, _ = Decide(st, withAuto(cur("", 0, RiskOK), a), cfg, t0.Add(time.Hour))
	if n != nil {
		t.Fatalf("the same run was announced twice: %+v", n)
	}
	b := *a
	b.RunID = "200"
	if n, _ = Decide(st, withAuto(cur("", 0, RiskOK), &b), cfg, t0.Add(2*time.Hour)); n == nil {
		t.Fatal("a new run must be announced")
	}
}

func TestAutoFailureIsCritical(t *testing.T) {
	a := &AutoStatus{Mode: "safe", Result: "failed", RunID: "7", Reason: "pacman exited 1", Snapshot: "9"}
	n, _ := Decide(State{}, withAuto(cur("", 0, RiskOK), a), DefaultConfig(), t0)
	if n == nil || !n.Critical || n.Title != "Automatic update failed" {
		t.Fatalf("%+v", n)
	}
}

func TestAutoToldEvenIfNetworkIsDown(t *testing.T) {
	c := cur("", 0, RiskUnknown)
	c.Error = "offline"
	a := &AutoStatus{Mode: "safe", Result: "applied", RunID: "5", Packages: []string{"x"}}
	if n, _ := Decide(State{}, withAuto(c, a), DefaultConfig(), t0); n == nil {
		t.Fatal("something already installed must be reported even if this check was offline")
	}
}

func TestAutoIgnoredWhenOffOrDryRunOrNotApplied(t *testing.T) {
	cfg := DefaultConfig()
	for _, a := range []*AutoStatus{
		{Mode: "off", Result: "applied", RunID: "1"},
		{Mode: "safe", Result: "applied", RunID: "1", DryRun: true},
		{Mode: "safe", Result: "none", RunID: "1"},
		{Mode: "safe", Result: "skipped", RunID: "1"},
		{Mode: "safe", Result: "applied"}, // no run id: nothing to remember it by
	} {
		if n, st := Decide(State{}, withAuto(cur("", 0, RiskOK), a), cfg, t0); n != nil || st.AutoNotified != "" {
			t.Fatalf("%+v must say nothing: %+v", a, n)
		}
	}
}

func TestNeedsApprovalNamesThePackages(t *testing.T) {
	a := &AutoStatus{Mode: "safe", Result: "needs-approval", RunID: "3", NeedsApproval: []string{"linux", "nvidia-utils", "mesa", "systemd", "glibc", "pacman"}}
	n, st := Decide(State{}, withAuto(cur("a", 9, RiskOK), a), DefaultConfig(), t0)
	if n == nil || !n.Action || n.Critical {
		t.Fatalf("%+v", n)
	}
	want := "automatic update skipped, needs your approval: linux, nvidia-utils, mesa, systemd +2"
	if !strings.Contains(n.Body, want) {
		t.Fatalf("body %q lacks %q", n.Body, want)
	}
	if st.AutoNotified != "" {
		t.Fatal("a skipped run is not an announcement of its own")
	}
	// automatic off: the plain notice, without talking about an automatic update
	a.Mode = "off"
	n, _ = Decide(State{}, withAuto(cur("a", 9, RiskOK), a), DefaultConfig(), t0)
	if n == nil || strings.Contains(n.Body, "automatic") {
		t.Fatalf("%+v", n)
	}
}

func TestLoadAuto(t *testing.T) {
	dir := t.TempDir()
	if LoadAuto(filepath.Join(dir, "none.json")) != nil {
		t.Fatal("missing file")
	}
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte("{not json"), 0o644)
	if LoadAuto(bad) != nil {
		t.Fatal("invalid json")
	}
	ok := filepath.Join(dir, "ok.json")
	_ = os.WriteFile(ok, []byte(`{"mode":"safe","result":"applied","runId":"9","packages":["a"],"needsApproval":[],"snapshot":42}`), 0o644)
	a := LoadAuto(ok)
	if a == nil || a.Mode != "safe" || a.RunID != "9" || len(a.Packages) != 1 || autoSnapshot(a) != " · snapshot #42 to go back" {
		t.Fatalf("%+v", a)
	}
	_ = os.WriteFile(ok, []byte(`{"mode":"off","result":"never"}`), 0o644)
	if a := LoadAuto(ok); a == nil || a.Result != "never" {
		t.Fatalf("%+v", a)
	}
}
