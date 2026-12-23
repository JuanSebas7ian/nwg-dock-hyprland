package hwagent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"omarchy/internal/agentkit"
)

func (x *fx) cred(rel string, mode os.FileMode) string {
	p := filepath.Join(x.env.Home, rel)
	must(x.t, os.MkdirAll(filepath.Dir(p), 0o700))
	must(x.t, os.WriteFile(p, []byte("SECRET-CONTENT"), mode))
	must(x.t, os.Chmod(p, mode))
	return p
}

func modeOf(t *testing.T, p string) os.FileMode {
	st, err := os.Lstat(p)
	must(t, err)
	return st.Mode().Perm()
}

func TestAllowedFixIsOnlyRestartingOneUserService(t *testing.T) {
	for _, c := range [][]string{{"systemctl", "--user", "restart", "foo.service"}, {"systemctl", "--user", "restart", "app@1.service"}} {
		if AllowedFix(c[0], c[1:]) != nil {
			t.Errorf("%v must be allowed", c)
		}
	}
	for _, c := range [][]string{
		{"systemctl", "restart", "foo.service"}, {"systemctl", "--user", "stop", "foo.service"}, {"systemctl", "--user", "disable", "foo.service"},
		{"systemctl", "--user", "restart", "foo"}, {"systemctl", "--user", "restart", "a.service", "b.service"}, {"systemctl", "--user", "restart", "x;id.service"},
		{"systemctl", "--user", "restart", "--now", "a.service"}, {"sudo", "systemctl", "--user", "restart", "a.service"}, {"chmod", "777", "x"}, {"rm", "-rf", "x"},
		{"systemctl", "--system", "restart", "a.service"}, {"systemctl", "--user", "restart", "../a.service"},
	} {
		if AllowedFix(c[0], c[1:]) == nil {
			t.Errorf("%v must be refused", c)
		}
	}
	// the read-only list never gained the power to restart
	if Allowed("systemctl", []string{"--user", "restart", "a.service"}) == nil {
		t.Fatal("Allowed must stay read-only")
	}
	if _, code := SafeFix("rm", "-rf", "x"); code != -2 {
		t.Fatal("SafeFix must refuse")
	}
}

func TestAutopilotTightensPermissionsAndCanUndo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	a := x.cred(".config/rclone/rclone.conf", 0o644)
	b := x.cred(".ssh/id_ed25519", 0o640)
	ok := x.cred(".config/omarchy-backup/.env", 0o600)
	must(t, os.Chmod(filepath.Join(x.env.Home, ".ssh"), 0o755))
	res := x.ag.Autopilot(nil)
	if modeOf(t, a) != 0o600 || modeOf(t, b) != 0o600 || modeOf(t, ok) != 0o600 || modeOf(t, filepath.Join(x.env.Home, ".ssh")) != 0o700 {
		t.Fatalf("modes: %o %o", modeOf(t, a), modeOf(t, b))
	}
	if len(res.Fixed) != 3 {
		t.Fatalf("%+v", res.Fixed)
	}
	for _, f := range res.Fixed {
		if f.Kind != "perms" || f.From == "" || f.To == "" || strings.Contains(f.Target, x.env.Home) {
			t.Fatalf("a record needs the old mode and a ~ path, never the content or the absolute home: %+v", f)
		}
	}
	if raw, _ := os.ReadFile(a); string(raw) != "SECRET-CONTENT" {
		t.Fatal("the content must not change")
	}
	if n := len(x.ag.Autopilot(nil).Fixed); n != 0 {
		t.Fatalf("nothing left to fix: %d", n)
	}
	back, err := x.ag.Undo()
	if err != nil || len(back) != 3 || modeOf(t, a) != 0o644 || modeOf(t, b) != 0o640 {
		t.Fatalf("%v %v %o", back, err, modeOf(t, a))
	}
	if _, err := x.ag.Undo(); err == nil {
		t.Fatal("undo twice does nothing")
	}
}

func TestAutopilotNeverFollowsLinksOrTouchesOtherFiles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	outside := filepath.Join(t.TempDir(), "target")
	must(t, os.WriteFile(outside, []byte("x"), 0o644))
	link := filepath.Join(x.env.Home, ".config/rclone/rclone.conf")
	must(t, os.MkdirAll(filepath.Dir(link), 0o700))
	must(t, os.Symlink(outside, link))
	other := filepath.Join(x.env.Home, "notes.txt")
	must(t, os.WriteFile(other, []byte("x"), 0o644))
	x.ag.Autopilot(nil)
	if modeOf(t, outside) != 0o644 {
		t.Fatal("a symlink target was changed")
	}
	if modeOf(t, other) != 0o644 {
		t.Fatal("an unrelated file was changed")
	}
}

func TestAutopilotFixSwitchAndBudget(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	p := x.cred(".config/rclone/rclone.conf", 0o644)
	if !AutopilotFixOn() {
		t.Fatal("on by default")
	}
	must(t, SetAutopilotFix(false))
	res := x.ag.Autopilot(nil)
	if len(res.Fixed) != 0 || modeOf(t, p) != 0o644 {
		t.Fatal("switched off: it must only look")
	}
	if x.ag.AutopilotState().FixOn {
		t.Fatal("state must say off")
	}
	must(t, SetAutopilotFix(true))
	for i := 0; i < fixesPerDay; i++ {
		x.ag.budget("fixes", fixesPerDay).Charge(1)
	}
	if res := x.ag.Autopilot(nil); len(res.Fixed) != 0 || modeOf(t, p) != 0o644 {
		t.Fatal("daily fix budget must stop it")
	}
}

func TestAutopilotRestartsFailedUserServicesWithLimits(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cmds["systemctl --user --failed --no-legend --plain"] = "foo.service loaded failed failed Foo\nrclone-gdrive.service loaded failed failed Drive\nmemguard-x.service loaded failed failed M\n"
	res := x.ag.Autopilot(nil)
	if len(res.Fixed) != 1 || res.Fixed[0].Kind != "restart" || res.Fixed[0].Target != "foo.service" {
		t.Fatalf("%+v", res.Fixed)
	}
	if strings.Join(x.fixRan, "|") != "systemctl --user restart foo.service" {
		t.Fatalf("%v", x.fixRan)
	}
	x.now = x.now.Add(2 * time.Hour)
	x.fixRan = nil
	x.ag.Autopilot(nil)
	if len(x.fixRan) != 0 {
		t.Fatal("a unit is restarted at most once every 6 hours")
	}
	x.now = x.now.Add(7 * time.Hour)
	x.ag.Autopilot(nil)
	if len(x.fixRan) != 1 {
		t.Fatalf("after 6 hours it may try again: %v", x.fixRan)
	}
}

func TestAutopilotDoesNotRestartSystemServicesOrFailedRestarts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cmds["systemctl --failed --no-legend --plain"] = "sshd.service loaded failed failed ssh\n"
	x.ag.Autopilot(nil)
	if len(x.fixRan) != 0 {
		t.Fatalf("system services need root: %v", x.fixRan)
	}
	x.cmds["systemctl --user --failed --no-legend --plain"] = "foo.service loaded failed failed Foo\n"
	x.fixCode = 1
	if res := x.ag.Autopilot(nil); len(res.Fixed) != 0 {
		t.Fatalf("a restart that failed is not a fix: %+v", res.Fixed)
	}
	x.fixCode = 0
	x.now = x.now.Add(7 * time.Hour)
	for i := 0; i < restartsPerDay; i++ {
		x.ag.budget("restarts", restartsPerDay).Charge(1)
	}
	x.fixRan = nil
	x.ag.Autopilot(nil)
	if len(x.fixRan) != 0 {
		t.Fatal("daily restart budget")
	}
}

func TestAutopilotSuggestsWhatNeedsAClick(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cmds["checkupdates"] = "openssl 1 -> 2\nlinux 7.3.6 -> 7.3.7\n"
	x.codes["checkupdates"] = 0
	x.ag.Autopilot(nil) // first sight: nothing has waited yet
	if len(x.ag.AutopilotState().Suggested) != 0 {
		t.Fatalf("%+v", x.ag.AutopilotState().Suggested)
	}
	x.now = x.now.Add(8 * 24 * time.Hour)
	var told []note
	res := x.ag.Autopilot(func(l, ti, b string) { told = append(told, note{l, ti}) })
	if len(res.Suggested) != 1 || res.Suggested[0].Action.Type != "update_drivers" || res.Suggested[0].ID != "p1" || !res.Suggested[0].Action.Confirm() {
		t.Fatalf("%+v", res.Suggested)
	}
	if len(x.termRun) != 0 {
		t.Fatal("a suggestion never launches by itself")
	}
	found := false
	for _, n := range told {
		found = found || strings.HasPrefix(n.title, "Suggestion")
	}
	if !found {
		t.Fatalf("it must tell once: %+v", told)
	}
	told = nil
	x.now = x.now.Add(3 * time.Hour)
	x.ag.Autopilot(func(l, ti, b string) { told = append(told, note{l, ti}) })
	for _, n := range told {
		if strings.HasPrefix(n.title, "Suggestion") {
			t.Fatal("the same suggestion must not be repeated every run")
		}
	}
}

func TestSuggestionNeedsAHealthyValidation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cmds["checkupdates"] = "openssl 1 -> 2\n"
	x.codes["checkupdates"] = 0
	x.ag.Autopilot(nil)
	x.now = x.now.Add(10 * 24 * time.Hour)
	x.codes["/usr/local/lib/omarchy/omarchy-compat preflight"] = 2
	if res := x.ag.Autopilot(nil); len(res.Suggested) != 0 {
		t.Fatal("a blocked compatibility check must not produce a suggestion")
	}
	x.codes["/usr/local/lib/omarchy/omarchy-compat preflight"] = 0
	x.cmds["omarchy-hwcheck --json"] = `{"findings":[{"id":"UP04","level":"fail","title":"x"}]}`
	if res := x.ag.Autopilot(nil); len(res.Suggested) != 0 {
		t.Fatal("failing hardware checks must not produce a suggestion")
	}
}

func TestSuggestionsApplyDismissAndExpire(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cmds["checkupdates"] = "openssl 1 -> 2\n"
	x.codes["checkupdates"] = 0
	x.ag.Autopilot(nil)
	x.now = x.now.Add(10 * 24 * time.Hour)
	x.ag.Autopilot(nil)
	done, err := x.ag.Apply(t.Context(), "p1")
	if err != nil || len(done) != 1 || len(x.termRun) != 1 || x.termRun[0] != CmdUpdateDrivers {
		t.Fatalf("%v %v %v", done, err, x.termRun)
	}
	if len(x.ag.AutopilotState().Suggested) != 0 {
		t.Fatal("an applied suggestion is gone")
	}
	if _, err := x.ag.Apply(t.Context(), "p1"); err == nil {
		t.Fatal("no second use")
	}
	// dismiss hides it for a week, then it may come back
	x.now = x.now.Add(40 * time.Minute)
	x.ag.Autopilot(nil)
	must(t, x.ag.Dismiss("p1"))
	x.ag.Autopilot(nil)
	if len(x.ag.AutopilotState().Suggested) != 0 {
		t.Fatal("dismissed")
	}
	x.now = x.now.Add(8 * 24 * time.Hour)
	x.ag.Autopilot(nil)
	if len(x.ag.AutopilotState().Suggested) != 1 {
		t.Fatal("it may come back after a week")
	}
	x.now = x.now.Add(25 * time.Hour)
	if len(x.ag.AutopilotState().Suggested) != 0 {
		t.Fatal("suggestions expire after 24 hours")
	}
	if x.ag.Dismiss("p9") == nil {
		t.Fatal("unknown id")
	}
}

func TestSuggestedApplyRevalidates(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cmds["checkupdates"] = "openssl 1 -> 2\n"
	x.codes["checkupdates"] = 0
	x.ag.Autopilot(nil)
	x.now = x.now.Add(10 * 24 * time.Hour)
	x.ag.Autopilot(nil)
	x.codes["/usr/local/lib/omarchy/omarchy-compat preflight"] = 2
	if _, err := x.ag.Apply(t.Context(), "p1"); err == nil || len(x.termRun) != 0 {
		t.Fatal("the click re-checks compatibility")
	}
}

func TestAutopilotTrustsUSBOnlyByClick(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	set := func(n, v, p, name string) {
		b := "/sys/bus/usb/devices/" + n + "/"
		x.files[b+"idVendor"], x.files[b+"idProduct"], x.files[b+"product"] = v, p, name
	}
	set("1-1", "046d", "c548", "Receiver")
	x.ag.Autopilot(nil)
	set("1-2", "dead", "beef", "USB Keyboard")
	res := x.ag.Autopilot(nil)
	if len(res.Suggested) != 1 || res.Suggested[0].Action.Type != "trust_usb" {
		t.Fatalf("%+v", res.Suggested)
	}
	if find(x.scan(), "usb-new:dead:beef") == nil {
		t.Fatal("not trusted without a click")
	}
	if _, err := x.ag.Apply(t.Context(), "p1"); err != nil {
		t.Fatal(err)
	}
	if find(x.scan(), "usb-new:dead:beef") != nil {
		t.Fatal("trusted after the click")
	}
}

func TestAutopilotIsNotTheModelAndTheAgentKnowsWhatItDid(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, `{"reply":"Bajó permisos.","actions":[]}`)
	x.cred(".config/rclone/rclone.conf", 0o644)
	calls := 0
	inner := x.ag.Call
	x.ag.Call = func(c context.Context, m []agentkit.Message) (string, error) { calls++; return inner(c, m) }
	x.ag.Autopilot(nil)
	if calls != 0 {
		t.Fatal("the autopilot decides in code, it must never call the model")
	}
	x.ag.Ask(t.Context(), "¿qué arreglaste?", "security")
	if !strings.Contains(x.prompts[0], "PILOTO AUTOMÁTICO") || !strings.Contains(x.prompts[0], "bajó permisos de ~/.config/rclone/rclone.conf (644 → 600)") {
		t.Fatalf("the agent must know what the autopilot did:\n%s", x.prompts[0])
	}
	if strings.Contains(x.prompts[0], "SECRET-CONTENT") {
		t.Fatal("content leaked")
	}
}

func TestAutopilotStateJSONAndAudit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	x.cred(".config/rclone/rclone.conf", 0o644)
	x.ag.Autopilot(nil)
	st := x.ag.AutopilotState()
	if len(st.Recent) != 1 || st.Fixed == nil || st.Suggested == nil {
		t.Fatalf("%+v", st)
	}
	b, _ := os.ReadFile(filepath.Join(x.dir, "actions.jsonl"))
	if !strings.Contains(string(b), "autopilot-fix") || strings.Contains(string(b), "SECRET") {
		t.Fatalf("%s", b)
	}
	if fi, err := os.Stat(filepath.Join(x.dir, "fixes.jsonl")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("the fix log must be private")
	}
}

func TestEmptyStateIsListsNotNull(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	x := newFx(t, "")
	for _, v := range []any{x.ag.Autopilot(nil), x.ag.AutopilotState()} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "null") {
			t.Fatalf("the panel expects lists, got null: %s", b)
		}
	}
}
