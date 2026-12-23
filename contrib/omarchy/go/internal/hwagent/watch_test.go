package hwagent

import (
	"strings"
	"testing"
	"time"
)

type note struct{ level, title string }

func collect(x *fx) (*[]note, Notifier) {
	var got []note
	return &got, func(l, t, b string) { got = append(got, note{l, t}) }
}

func TestWatchNotifiesOnceForNewHighFindings(t *testing.T) {
	x := newFx(t, "")
	x.files["/sys/devices/system/cpu/vulnerabilities/tsa"] = "Vulnerable: No microcode"
	got, n := collect(x)
	r := x.ag.Watch(n)
	if len(*got) != 1 || !strings.Contains((*got)[0].title, "tsa") || r.Verdict != "risk" {
		t.Fatalf("%+v %+v", *got, r)
	}
	x.now = x.now.Add(7 * time.Hour)
	x.ag.Watch(n)
	if len(*got) != 1 {
		t.Fatalf("the same problem must not be repeated every run: %+v", *got)
	}
	x.now = x.now.Add(4 * 24 * time.Hour)
	x.ag.Watch(n)
	if len(*got) != 2 {
		t.Fatalf("after three days it reminds again: %+v", *got)
	}
}

func TestWatchSkipsAcceptedLowAndMediumAndIsSilentWhenHealthy(t *testing.T) {
	x := newFx(t, "")
	got, n := collect(x)
	x.ag.Watch(n)
	if len(*got) != 0 {
		t.Fatal("a healthy machine is silent")
	}
	x.files["/sys/firmware/efi/efivars/SecureBoot-8be4df61"] = "\x06\x00\x00\x00\x00" // medium
	x.ag.Watch(n)
	if len(*got) != 0 {
		t.Fatal("medium findings do not interrupt")
	}
	x.files["/sys/devices/system/cpu/vulnerabilities/tsa"] = "Vulnerable: No microcode"
	x.ag.Sec.Accepted = func() []string { return []string{"cpu-vuln-tsa"} }
	x.ag.Watch(n)
	if len(*got) != 0 {
		t.Fatal("an accepted risk is not notified")
	}
}

func TestWatchCriticalIsUrgentAndWatchChangesNothing(t *testing.T) {
	x := newFx(t, "")
	x.ag.Sec.Disks = func() []DiskHealth { return []DiskHealth{{Name: "a", CriticalWarn: []string{"spare"}}} }
	got, n := collect(x)
	x.ag.Watch(n)
	if len(*got) != 1 || (*got)[0].level != "critical" {
		t.Fatalf("%+v", *got)
	}
	if len(x.termRun) != 0 {
		t.Fatal("watch must never launch an update")
	}
	for _, r := range x.ran {
		if strings.HasPrefix(r, "REFUSED") {
			t.Fatal(r)
		}
	}
}

func TestWatchTellsAboutSecurityUpdatesWaitingAWeek(t *testing.T) {
	x := newFx(t, "")
	x.cmds["checkupdates"] = "openssl 1 -> 2\ncowsay 1 -> 2\n"
	x.codes["checkupdates"] = 0
	got, n := collect(x)
	x.ag.Watch(n)
	if len(*got) != 0 {
		t.Fatalf("not waiting long enough: %+v", *got)
	}
	x.now = x.now.Add(8 * 24 * time.Hour)
	x.ag.Watch(n)
	if len(*got) != 1 || !strings.Contains((*got)[0].title, "openssl") {
		t.Fatalf("%+v", *got)
	}
}

func TestWatchWarnsWhenAChangeFailsValidation(t *testing.T) {
	x := newFx(t, "")
	key := "pacman -Q linux nvidia-open-dkms nvidia-utils cuda linux-firmware amd-ucode intel-ucode mesa fwupd limine systemd mkinitcpio dkms"
	x.cmds[key] = "linux 1\n"
	got, n := collect(x)
	x.ag.Watch(n)
	x.cmds[key] = "linux 2\n"
	x.cmds["omarchy-hwcheck --json"] = `{"findings":[{"id":"UP04","level":"fail","title":"nvidia mismatch"}]}`
	x.now = x.now.Add(7 * time.Hour)
	x.ag.Watch(n)
	if len(*got) != 1 || (*got)[0].level != "critical" || !strings.Contains((*got)[0].title, "validation") {
		t.Fatalf("%+v", *got)
	}
}
