package hwagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeIO(answer string, show map[string]string, codes map[string]int) (FixIO, *[]string, *strings.Builder) {
	var ran []string
	var out strings.Builder
	return FixIO{
		In: strings.NewReader(answer), Out: &out,
		Show: func(n string, a ...string) (string, int) { return show[n], codes[n] },
		Do:   func(n string, a ...string) error { ran = append(ran, n+" "+strings.Join(a, " ")); return nil },
	}, &ran, &out
}

func TestFixesOnlyChangeOnYes(t *testing.T) {
	failed := map[string]string{"systemctl": "omarchy-backup.service loaded failed failed Daily backup\n"}
	for _, ans := range []string{"", "n\n", "\n"} {
		x, ran, _ := fakeIO(ans, failed, nil)
		FixServices(x)
		FixPacnew(x, []string{"/etc/x.conf.pacnew"})
		if len(*ran) != 0 {
			t.Fatalf("%q must change nothing: %v", ans, *ran)
		}
	}
	x, ran, _ := fakeIO("y\n", failed, nil)
	FixServices(x)
	if want := "systemctl --user restart omarchy-backup.service"; len(*ran) != 2 || (*ran)[1] != want {
		t.Fatalf("ran %v", *ran)
	}
	x, ran, _ = fakeIO("y\n", nil, map[string]int{"diff": 1})
	FixPacnew(x, []string{"/etc/x.conf.pacnew"})
	if len(*ran) != 1 || (*ran)[0] != "sudo rm -- /etc/x.conf.pacnew" {
		t.Fatalf("only the new copy is removed: %v", *ran)
	}
	x, ran, _ = fakeIO("y\n", nil, map[string]int{"diff": 2})
	FixPacnew(x, []string{"/etc/x.conf.pacnew"})
	if len(*ran) != 0 {
		t.Fatalf("no removal without a comparison: %v", *ran)
	}
}

func TestFindPacnew(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"a.conf", "a.conf.pacnew", "b.pacsave", "c.bak"} {
		os.WriteFile(filepath.Join(d, n), nil, 0o600)
	}
	if got := FindPacnew(d); len(got) != 2 {
		t.Fatalf("%v", got)
	}
}

func TestResolveAlertIsProposedAndLaunchedOnlyOnClick(t *testing.T) {
	x := newFx(t, `{"reply":"ok","actions":[{"type":"resolve","ref":"hwcheck-UP06"},{"type":"resolve","ref":"hwcheck-CF02"},{"type":"resolve","ref":"pump"}]}`)
	x.ag.Alerts = []PanelAlert{{ID: "hwcheck-UP06"}, {ID: "pump"}}
	ans := x.ag.Ask(t.Context(), "arregla las alertas", "summary")
	if len(ans.Proposals) != 1 || len(x.termRun) != 0 {
		t.Fatalf("one proposal (the shown, fixable one), nothing launched: %+v %v", ans.Proposals, x.termRun)
	}
	if _, err := x.ag.Apply(t.Context(), ans.Proposals[0].ID); err != nil || len(x.termRun) != 1 || x.termRun[0] != CmdFixServices {
		t.Fatalf("%v %v", err, x.termRun)
	}
	if x.ag.LaunchFix("pump") == nil {
		t.Fatal("no guided fix for the pump")
	}
	x.reply = `{"reply":"ok","actions":[{"type":"resolve","ref":"hwcheck-UP06"}]}`
	if ans := x.ag.Ask(t.Context(), "solo dime qué pasa", "summary"); len(ans.Proposals) != 0 {
		t.Fatal("hold phrases drop the fix too")
	}
}

func TestFixCommandsAreAClosedList(t *testing.T) {
	for _, c := range []string{"sudo rm -- /etc/passwd", "sudo rm -- /etc/../home/x.pacnew", "sudo rm -rf /etc/x.pacnew", "sudo pacman -Syu",
		"systemctl restart sshd.service", "systemctl --user stop a.service", "diff -u /etc/shadow /etc/other.pacnew", "bash -c id"} {
		f := strings.Fields(c)
		if allowedInFix(f[0], f[1:]) {
			t.Errorf("%q must be refused", c)
		}
	}
	for _, c := range []string{"sudo rm -- /etc/bluetooth/main.conf.pacnew", "diff -u /etc/a /etc/a.pacnew", "systemctl --user restart a.service",
		"journalctl --user -u a.service -n 15 --no-pager"} {
		f := strings.Fields(c)
		if !allowedInFix(f[0], f[1:]) {
			t.Errorf("%q must be allowed", c)
		}
	}
}
