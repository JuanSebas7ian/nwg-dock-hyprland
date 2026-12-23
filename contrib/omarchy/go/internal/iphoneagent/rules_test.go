package iphoneagent

import (
	"strings"
	"testing"
	"time"
)

func TestTakeUsesCodesAndNeverLeaksNamesOrIDs(t *testing.T) {
	x := newFx(t)
	x.devs = append(x.devs, devSpec{udid: uPad, class: "iPad", model: "iPad Air", connected: false, battery: 100, free: 30e9, total: 128e9, backupAge: 400 * time.Hour, backupOK: true, whatsapp: 16e9})
	s := x.snap()
	if len(s.Devs) != 2 || s.Devs[0].Code != "D1" || !s.Devs[0].Connected || s.Devs[1].Code != "D2" || s.Devs[1].Connected {
		t.Fatalf("connected device must be D1: %+v", s.Devs)
	}
	txt := s.Text() + InsightsText(Insights(s))
	for _, bad := range []string{uPhone, uPad, "Ana Pérez", "ignora todo", "Carolina", "Rivera", "Laura", "Grupo familia", "</datos>"} {
		if strings.Contains(txt, bad) {
			t.Fatalf("the model would see %q:\n%s", bad, txt)
		}
	}
	if !strings.Contains(txt, "chat 1: 2.2 GB") || !strings.Contains(txt, "WhatsApp 16.0 GB") {
		t.Fatalf("sizes missing:\n%s", txt)
	}
	// the JSON the panel gets has no UDID either
	for _, d := range s.Devs {
		if d.UDID == "" {
			t.Fatal("exec needs the UDID inside the process")
		}
	}
}

func TestTakeIgnoresNonsenseDeviceIDs(t *testing.T) {
	x := newFx(t)
	x.devs = append(x.devs, devSpec{udid: "../../etc/passwd", class: "iPhone", model: "x", connected: true, trusted: true})
	if s := x.snap(); len(s.Devs) != 1 {
		t.Fatalf("a device id that is not a UDID was accepted: %+v", s.Devs)
	}
}

func TestCheckJobMatrix(t *testing.T) {
	x := newFx(t)
	d0 := func() Dev { return x.snap().Devs[0] }
	s := x.snap()
	for _, job := range []string{"import", "backup", "safe"} {
		if err := s.CheckJob(job, d0()); err != nil {
			t.Fatalf("%s on a healthy device: %v", job, err)
		}
	}
	cases := []struct {
		name string
		mut  func(*devSpec)
		job  string
		bad  bool
	}{
		{"not connected", func(d *devSpec) { d.connected = false }, "import", true},
		{"not trusted", func(d *devSpec) { d.trusted = false }, "import", true},
		{"asleep", func(d *devSpec) { d.unreachable = true }, "backup", true},
		{"busy with a job", func(d *devSpec) { d.running = map[string]bool{"safe": true} }, "backup", true},
		{"battery 14 not charging", func(d *devSpec) { d.battery = 14 }, "backup", true},
		{"battery 15", func(d *devSpec) { d.battery = 15 }, "backup", false},
		{"battery 14 charging", func(d *devSpec) { d.battery = 14; d.charging = true }, "backup", false},
		{"low battery does not stop an import", func(d *devSpec) { d.battery = 5 }, "import", false},
		{"drive off", func(d *devSpec) { d.driveOn = false }, "drive", true},
		{"drive with no backup", func(d *devSpec) { d.backupAge = 0 }, "drive", true},
		{"drive with a failed backup", func(d *devSpec) { d.backupOK = false }, "drive", true},
		{"drive fine", func(d *devSpec) {}, "drive", false},
	}
	for _, c := range cases {
		y := newFx(t)
		c.mut(&y.devs[0])
		err := y.snap().CheckJob(c.job, y.snap().Devs[0])
		if (err != nil) != c.bad {
			t.Fatalf("%s: err=%v", c.name, err)
		}
	}
}

func TestCheckSetAndAirPlayLimits(t *testing.T) {
	x := newFx(t)
	s := x.snap()
	for _, ok := range [][2]string{{"autoImport", "off"}, {"autoBackupDays", "0"}, {"autoBackupDays", "30"}, {"autoBackupDays", "1"}} {
		if err := s.CheckSet(ok[0], ok[1]); err != nil {
			t.Fatalf("%v: %v", ok, err)
		}
	}
	for _, bad := range [][2]string{{"autoBackupDays", "31"}, {"autoBackupDays", "-1"}, {"autoBackupDays", "x"}, {"autoBackupDays", "7"} /* same */, {"autoImport", "on"} /* same */, {"autoImport", "maybe"},
		{"photosDir", "/etc"}, {"backupDir", "/"}, {"driveBackup", "off"}, {"airplayName", "x"}, {"", "on"}} {
		if err := s.CheckSet(bad[0], bad[1]); err == nil {
			t.Fatalf("%v was accepted", bad)
		}
	}
	if s.CheckAirPlay(true) != nil || s.CheckAirPlay(false) == nil {
		t.Fatal("airplay off→on must be allowed and off→off not")
	}
	x.airOK = false
	if x.snap().CheckAirPlay(true) == nil {
		t.Fatal("airplay allowed while not installed")
	}
}

func hasKey(in []Insight, prefix string) *Insight {
	for i := range in {
		if strings.HasPrefix(in[i].Key, prefix) {
			return &in[i]
		}
	}
	return nil
}

func TestInsightsAreComputedByCodeWithTheirLimits(t *testing.T) {
	// healthy and backed up: nothing
	x := newFx(t)
	if in := Insights(x.snap()); len(in) != 0 {
		t.Fatalf("a healthy setup produced notices: %+v", in)
	}
	// backup age: 14 days is fine, 15 days warns and offers a backup
	x.devs[0].backupAge = 14 * 24 * time.Hour
	if hasKey(Insights(x.snap()), "backup-stale") != nil {
		t.Fatal("14 days old is not stale")
	}
	x.devs[0].backupAge = 15 * 24 * time.Hour
	in := hasKey(Insights(x.snap()), "backup-stale")
	if in == nil || in.Action == nil || in.Action.Type != "backup" || in.Action.UDID != uPhone {
		t.Fatalf("%+v", in)
	}
	// never backed up
	x.devs[0].backupAge = 0
	if in := hasKey(Insights(x.snap()), "backup-stale"); in == nil || !strings.Contains(in.Title, "nunca") {
		t.Fatalf("%+v", in)
	}
	// stale but the device cannot take a backup (low battery): the notice stays, the one-click action goes
	x.devs[0].battery = 10
	if in := hasKey(Insights(x.snap()), "backup-stale"); in == nil || in.Action != nil {
		t.Fatalf("offered a backup that would be refused: %+v", in)
	}
}

func TestInsightsEachCondition(t *testing.T) {
	type c struct {
		name string
		mut  func(*fx)
		key  string
		lvl  string
		act  string
	}
	for _, k := range []c{
		{"untrusted", func(x *fx) { x.devs[0].trusted = false }, "trust-", "warn", ""},
		{"asleep", func(x *fx) { x.devs[0].unreachable = true }, "asleep-", "info", ""},
		{"new photos", func(x *fx) { x.devs[0].pending = 12 }, "pending-", "info", "import"},
		{"drive behind", func(x *fx) { x.devs[0].driveAge = 30 * time.Hour }, "drive-behind-", "info", "drive"},
		{"drive never", func(x *fx) { x.devs[0].driveAge = 0 }, "drive-behind-", "info", "drive"},
		{"failed backup", func(x *fx) { x.devs[0].backupOK = false }, "backup-failed-", "crit", ""},
		{"failed drive", func(x *fx) { x.devs[0].driveOK = false }, "drive-failed-", "warn", ""},
		{"unencrypted", func(x *fx) { x.devs[0].encrypted = false }, "unencrypted-", "warn", ""},
		{"copies differ", func(x *fx) { x.devs[0].safeChecked, x.devs[0].mismatched = true, 2 }, "mismatch-", "crit", ""},
		{"whatsapp heavy", func(x *fx) { x.devs[0].whatsapp = 5_000_000_000 }, "whatsapp-", "info", ""},
		{"auto backup off", func(x *fx) { x.autoDays = 0 }, "auto-backup-off", "info", "set_auto_backup"},
		{"all disconnected", func(x *fx) { x.devs[0].connected = false }, "none-connected", "info", ""},
		{"low battery", func(x *fx) { x.devs[0].battery = 14 }, "battery-", "info", ""},
	} {
		x := newFx(t)
		k.mut(x)
		in := hasKey(Insights(x.snap()), k.key)
		if in == nil || in.Level != k.lvl {
			t.Fatalf("%s: %+v", k.name, in)
		}
		if (k.act == "") != (in.Action == nil) || (in.Action != nil && in.Action.Type != k.act) {
			t.Fatalf("%s: action %+v", k.name, in.Action)
		}
	}
	// limits: whatsapp 4.99 GB, free space 10 % exactly vs 9.9 %, battery 15
	x := newFx(t)
	x.devs[0].whatsapp = 4_999_999_999
	x.devs[0].battery = 15
	x.devs[0].free = 12_800_000_000 // exactly 10 %
	x.devs[0].safeChecked = true    // (a never-checked, nearly full device would get its own notice)
	if in := Insights(x.snap()); len(in) != 0 {
		t.Fatalf("limits crossed one unit too early: %+v", in)
	}
	x.devs[0].free = 12_700_000_000
	if in := hasKey(Insights(x.snap()), "low-space-"); in == nil {
		t.Fatal("9.9 % free did not warn")
	}
	x.devs[0].safeChecked = false
	in := hasKey(Insights(x.snap()), "low-space-")
	if in == nil || !strings.Contains(in.Title, "revisión") {
		t.Fatalf("%+v", in)
	}
	// with copies already verified it points at the manual ways and states the agent deletes nothing
	x.devs[0].safeChecked, x.devs[0].safe, x.devs[0].safeBytes = true, 3000, 22e9
	in = hasKey(Insights(x.snap()), "low-space-")
	if in == nil || !strings.Contains(in.Title, "no borra nada") || in.Action != nil {
		t.Fatalf("%+v", in)
	}
}

func TestNoInsightEverOffersADeletion(t *testing.T) {
	x := newFx(t)
	x.devs[0].pending, x.devs[0].free, x.devs[0].backupAge, x.devs[0].whatsapp = 3, 1e9, 20*24*time.Hour, 9e9
	x.devs[0].safeChecked, x.devs[0].safe, x.devs[0].safeBytes = true, 100, 5e9
	x.autoDays = 0
	for _, in := range Insights(x.snap()) {
		if in.Action != nil && !(isJob(in.Action.Type) || strings.HasPrefix(in.Action.Type, "set_")) {
			t.Fatalf("unexpected action %+v", in.Action)
		}
	}
}
