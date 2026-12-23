package hwagent

import (
	"strings"
	"testing"
	"time"
)

const fwJSON = `{"Devices":[
 {"Name":"Logi Bolt","Plugin":"logitech_bulkcontroller","Version":"1.0","Flags":["updatable"],"Releases":[{"Version":"1.1","Summary":"fixes","RemoteId":"lvfs","TrustFlags":["payload","metadata"]}]},
 {"Name":"System Firmware","Plugin":"uefi_capsule","Version":"1402","Flags":["is-system-firmware"],"Releases":[{"Version":"1816","Summary":"BIOS","RemoteId":"lvfs","TrustFlags":["payload","metadata"]}]},
 {"Name":"Sketchy Dock","Plugin":"x","Version":"1","Flags":[],"Releases":[{"Version":"2","Summary":"new","RemoteId":"my-remote","TrustFlags":["payload"]}]},
 {"Name":"Half Trusted","Plugin":"x","Version":"1","Flags":[],"Releases":[{"Version":"2","Summary":"new","RemoteId":"lvfs","TrustFlags":["metadata"]}]}
]}`

func TestFirmwareOnlyVerifiedNonBiosIsProposable(t *testing.T) {
	us := ParseFwupdUpdates(fwJSON)
	if len(us) != 4 {
		t.Fatalf("%+v", us)
	}
	by := map[string]FwUpdate{}
	for _, u := range us {
		by[u.Device] = u
	}
	if u := by["Logi Bolt"]; !u.Verified || u.System || u.Why != "" {
		t.Errorf("%+v", u)
	}
	if u := by["System Firmware"]; !u.System || u.Why == "" {
		t.Errorf("BIOS/UEFI must be manual: %+v", u)
	}
	if u := by["Sketchy Dock"]; u.Verified || u.Why == "" {
		t.Errorf("a third-party remote is not trusted: %+v", u)
	}
	if u := by["Half Trusted"]; u.Verified {
		t.Errorf("both payload and metadata must be trusted: %+v", u)
	}
	if len(ParseFwupdUpdates("garbage")) != 0 || len(ParseFwupdUpdates("")) != 0 {
		t.Fatal("bad input must give an empty list")
	}
}

func TestTrackingClassifiesAndRemembersSinceWhen(t *testing.T) {
	x := newFx(t, "")
	x.cmds["checkupdates"] = "linux 7.3.6.arch1-2 -> 7.3.7.arch1-1\nnvidia-open-dkms 620.85.02-1 -> 620.90-1\ncowsay 1 -> 2\nmesa 1 -> 2\n"
	x.codes["checkupdates"] = 0
	tr := x.ag.Trk.Run(true)
	if len(tr.Pending) != 4 {
		t.Fatalf("%+v", tr.Pending)
	}
	by := map[string]Pkg{}
	for _, p := range tr.Pending {
		by[p.Name] = p
	}
	if p := by["linux"]; p.Class != "kernel" || !p.Risky {
		t.Errorf("%+v", p)
	}
	if p := by["nvidia-open-dkms"]; p.Class != "nvidia" || !p.Risky {
		t.Errorf("%+v", p)
	}
	if p := by["mesa"]; p.Class != "graphics" || p.Risky {
		t.Errorf("%+v", p)
	}
	if p := by["cowsay"]; p.Class != "other" || p.Risky {
		t.Errorf("%+v", p)
	}
	if tr.Pending[0].Risky != true || tr.Pending[len(tr.Pending)-1].Risky {
		t.Errorf("risky ones first: %+v", tr.Pending)
	}
	first := by["linux"].Since
	x.now = t0.Add(72 * time.Hour)
	tr = x.ag.Trk.Run(true)
	for _, p := range tr.Pending {
		if p.Name == "linux" && p.Since != first {
			t.Fatal("how long it has been waiting must survive a refresh")
		}
	}
	if !strings.Contains(tr.Text(x.now), "esperando 3 días") {
		t.Fatalf("%s", tr.Text(x.now))
	}
}

func TestTrackingCacheAndOfflineFailureKeepOldData(t *testing.T) {
	x := newFx(t, "")
	x.cmds["checkupdates"] = "linux 1 -> 2\n"
	x.codes["checkupdates"] = 0
	x.ag.Trk.Run(true)
	x.ran = nil
	x.now = t0.Add(10 * time.Minute)
	x.ag.Trk.Run(false)
	for _, r := range x.ran {
		if r == "checkupdates" {
			t.Fatal("the pending list is cached for an hour")
		}
	}
	x.now = t0.Add(2 * time.Hour)
	x.codes["checkupdates"] = 1
	tr := x.ag.Trk.Run(false)
	if len(tr.Pending) != 1 || len(tr.Errors) == 0 {
		t.Fatalf("offline must keep the old list and say so: %+v", tr)
	}
}

func TestVersionChangesAreRecordedAndValidatedRightAway(t *testing.T) {
	x := newFx(t, "")
	x.cmds["pacman -Q linux nvidia-open-dkms nvidia-utils cuda linux-firmware amd-ucode intel-ucode mesa fwupd limine systemd mkinitcpio dkms"] = "linux 7.3.6\nnvidia-utils 620.85\n"
	x.ag.Trk.Run(true)
	x.ran = nil
	x.cmds["pacman -Q linux nvidia-open-dkms nvidia-utils cuda linux-firmware amd-ucode intel-ucode mesa fwupd limine systemd mkinitcpio dkms"] = "linux 7.3.7\nnvidia-utils 620.85\n"
	x.now = t0.Add(time.Hour)
	tr := x.ag.Trk.Run(true)
	if len(tr.Changes) != 1 || tr.Changes[0].Key != "linux" || tr.Changes[0].From != "7.3.6" || tr.Changes[0].To != "7.3.7" {
		t.Fatalf("%+v", tr.Changes)
	}
	if tr.Validation == nil {
		t.Fatal("a changed kernel must be validated immediately")
	}
	ranValidators := 0
	for _, r := range x.ran {
		if strings.HasPrefix(r, "omarchy-hwcheck") || strings.Contains(r, "omarchy-compat") {
			ranValidators++
		}
	}
	if ranValidators != 2 {
		t.Fatalf("%v", x.ran)
	}
	if h := x.ag.Trk.History(10); len(h) != 1 || h[0].Key != "linux" {
		t.Fatalf("%+v", h)
	}
	x.now = t0.Add(2 * time.Hour) // nothing changed: nothing recorded, validation not repeated
	x.ran = nil
	x.ag.Trk.Run(true)
	if len(x.ag.Trk.History(10)) != 1 {
		t.Fatal("no change, no history")
	}
}

func TestValidationReadsHwcheckAndCompat(t *testing.T) {
	x := newFx(t, "")
	x.cmds["omarchy-hwcheck --json"] = `{"findings":[{"id":"HW01","level":"ok","title":"a"},{"id":"HW05","level":"warn","title":"gsp"},{"id":"UP04","level":"fail","title":"nvidia mismatch"}]}`
	x.cmds["/usr/local/lib/omarchy/omarchy-compat preflight"] = "WARN C11 something\nOK C01\n"
	x.codes["/usr/local/lib/omarchy/omarchy-compat preflight"] = 1
	v := x.ag.Trk.Validate()
	if v.OK != 1 || v.Warn != 1 || v.Fail != 1 || v.Compat != "warn" || len(v.Lines) != 1 {
		t.Fatalf("%+v", v)
	}
	x.codes["/usr/local/lib/omarchy/omarchy-compat preflight"] = 2
	if v := x.ag.Trk.Validate(); v.Compat != "blocked" {
		t.Fatal(v.Compat)
	}
	x.codes["/usr/local/lib/omarchy/omarchy-compat preflight"] = 3
	if v := x.ag.Trk.Validate(); v.Compat != "unknown" {
		t.Fatal(v.Compat)
	}
}

func TestAcceptedRisksFileKeepsOtherSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	must(t, SetAccepted("cpu-vuln-tsa", true))
	must(t, SetAccepted("secureboot", true))
	must(t, SetAccepted("cpu-vuln-tsa", true)) // twice: still once
	if got := strings.Join(AcceptedRisks(), ","); got != "cpu-vuln-tsa,secureboot" {
		t.Fatal(got)
	}
	must(t, SetAccepted("secureboot", false))
	if got := strings.Join(AcceptedRisks(), ","); got != "cpu-vuln-tsa" {
		t.Fatal(got)
	}
	for _, bad := range []string{"", "../x", "a b", "x;rm", strings.Repeat("a", 90)} {
		if SetAccepted(bad, true) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
