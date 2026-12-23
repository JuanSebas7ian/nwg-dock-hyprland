package cloud

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func healthy() M {
	return M{
		"gdrive":  M{"mounted": true, "service": "active", "needsAuth": false, "quota": M{"used": 280e9, "total": 5497e9}, "cache": M{}},
		"icloud":  M{"configured": true, "mounted": true, "service": "active", "auth": M{"daysLeft": 20.0}, "authError": "", "cache": M{}},
		"gphotos": M{"state": "idle", "running": false, "error": ""},
		"dropbox": M{"installed": true, "authenticated": true, "running": true, "statusText": "Up to date", "quotaKnown": true, "usedBytes": 955.0, "quotaBytes": 2e9},
	}
}

func inputOf(st M) Input {
	return Input{Status: st, Net: map[string]bool{"drive": true, "icloud": true, "gphotos": true, "dropbox": true}, Rclone: true, Remotes: []string{"rclone:", "icloud:"}}
}

func byID(cs []Check, id string) Check {
	for _, c := range cs {
		if c.ID == id {
			return c
		}
	}
	panic("no check " + id)
}

func TestEverythingFineSaysSo(t *testing.T) {
	cs := Diagnose(inputOf(healthy()), "rclone:", "icloud:")
	for _, c := range cs {
		if c.State != "ok" || c.Fix != nil || len(c.Next) != 0 {
			t.Errorf("%+v", c)
		}
	}
	if overall(cs) != "ok" {
		t.Fatal(overall(cs))
	}
}

func TestDriveProblemsAreToldApart(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(M, *Input)
		state string
		cause string
		fix   string
	}{
		{"permission withdrawn", func(s M, in *Input) { s["gdrive"].(M)["needsAuth"] = true }, "bad", "auth", "reconnect"},
		{"invalid_grant in the last error", func(s M, in *Input) { s["gdrive"].(M)["lastError"] = "oauth2: invalid_grant" }, "bad", "auth", "reconnect"},
		{"deep probe says 401", func(s M, in *Input) { in.DriveProbe = &probeResult{false, true, "got 401"} }, "bad", "auth", "reconnect"},
		{"mount stopped on its own", func(s M, in *Input) { s["gdrive"].(M)["mounted"] = false; s["gdrive"].(M)["service"] = "failed" }, "bad", "service", "restart"},
		{"no internet", func(s M, in *Input) { in.Net["drive"] = false }, "warn", "network", ""},
		{"no internet and the mount is down: restarting would not help", func(s M, in *Input) {
			in.Net["drive"] = false
			s["gdrive"].(M)["mounted"] = false
			s["gdrive"].(M)["service"] = "failed"
		}, "warn", "network", ""},
		{"deep probe fails without an auth message", func(s M, in *Input) { in.DriveProbe = &probeResult{false, false, "i/o timeout"} }, "warn", "network", ""},
		{"rate limited", func(s M, in *Input) { s["gdrive"].(M)["lastError"] = "googleapi: Error 429: rateLimitExceeded" }, "warn", "quota", ""},
		{"almost full", func(s M, in *Input) { s["gdrive"].(M)["quota"] = M{"used": 99e9, "total": 100e9} }, "warn", "quota", ""},
		{"files that failed to upload", func(s M, in *Input) { s["gdrive"].(M)["cache"] = M{"erroredFiles": 3.0} }, "warn", "service", ""},
		{"rclone missing", func(s M, in *Input) { in.Rclone = false }, "bad", "config", ""},
		{"remote not configured", func(s M, in *Input) { in.Remotes = nil }, "off", "config", ""},
	}
	for _, c := range cases {
		st := healthy()
		in := inputOf(st)
		c.edit(st, &in)
		got := byID(Diagnose(in, "rclone:", "icloud:"), "drive")
		fix := ""
		if got.Fix != nil {
			fix = got.Fix.Type
		}
		if got.State != c.state || got.Cause != c.cause || fix != c.fix {
			t.Errorf("%s: %+v", c.name, got)
		}
		if got.State != "ok" && got.State != "off" && (got.Evidence == "" || len(got.Next) == 0) {
			t.Errorf("%s: a problem must say what and what next: %+v", c.name, got)
		}
	}
}

func TestAuthWinsOverNetworkAndMentionsTheSevenDayCause(t *testing.T) {
	st := healthy()
	st["gdrive"].(M)["needsAuth"] = true
	in := inputOf(st)
	in.Net["drive"] = false
	c := byID(Diagnose(in, "rclone:", "icloud:"), "drive")
	if c.Cause != "auth" || !strings.Contains(strings.Join(c.Next, " "), "Publicar aplicación") {
		t.Fatalf("%+v", c)
	}
}

func TestICloudProblems(t *testing.T) {
	cases := []struct {
		name, state, cause, fix string
		edit                    func(M, *Input)
	}{
		{"expired", "bad", "auth", "reconnect", func(s M, in *Input) { s["icloud"].(M)["auth"] = M{"daysLeft": -1.0} }},
		{"expires in 2 days", "warn", "auth", "reconnect", func(s M, in *Input) { s["icloud"].(M)["auth"] = M{"daysLeft": 2.0} }},
		{"expires in 10 days is fine", "ok", "none", "", func(s M, in *Input) { s["icloud"].(M)["auth"] = M{"daysLeft": 10.0} }},
		{"apple refuses the cookie (advanced data protection)", "bad", "auth", "reconnect", func(s M, in *Input) {
			s["icloud"].(M)["authError"] = "requestPCS: Missing X-APPLE-WEBAUTH-TOKEN cookie"
		}},
		{"never connected", "off", "config", "reconnect", func(s M, in *Input) { s["icloud"].(M)["configured"] = false; in.Remotes = []string{"rclone:"} }},
		{"mount down", "bad", "service", "restart", func(s M, in *Input) { s["icloud"].(M)["mounted"] = false; s["icloud"].(M)["service"] = "failed" }},
		{"no internet", "warn", "network", "", func(s M, in *Input) { in.Net["icloud"] = false }},
	}
	for _, c := range cases {
		st := healthy()
		in := inputOf(st)
		c.edit(st, &in)
		got := byID(Diagnose(in, "rclone:", "icloud:"), "icloud")
		fix := ""
		if got.Fix != nil {
			fix = got.Fix.Type
		}
		if got.State != c.state || got.Cause != c.cause || fix != c.fix {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	st := healthy()
	st["icloud"].(M)["authError"] = "requestPCS failed"
	adp := byID(Diagnose(inputOf(st), "rclone:", "icloud:"), "icloud")
	if !strings.Contains(strings.Join(adp.Next, " "), "Protección avanzada") {
		t.Fatalf("the Apple cause must be named: %+v", adp)
	}
}

func TestPhotosAndDropboxProblems(t *testing.T) {
	cases := []struct {
		id, name, state, cause, fix string
		edit                        func(M)
	}{
		{"gphotos", "permission withdrawn", "bad", "auth", "reconnect", func(s M) { s["gphotos"].(M)["state"] = "auth" }},
		{"gphotos", "not set up", "off", "config", "reconnect", func(s M) { s["gphotos"].(M)["state"] = "setup" }},
		{"gphotos", "not installed", "off", "config", "", func(s M) { s["gphotos"].(M)["state"] = "missing" }},
		{"gphotos", "daily quota", "warn", "quota", "", func(s M) { s["gphotos"].(M)["error"] = "RESOURCE_EXHAUSTED: quota" }},
		{"gphotos", "last pass failed", "warn", "service", "", func(s M) { s["gphotos"].(M)["error"] = "timeout talking to the API" }},
		{"gphotos", "one file Google refuses, every pass", "warn", "service", "", func(s M) {
			s["gphotos"].(M)["error"] = "failed to commit batch: There was an error while trying to create this media item. (3)"
		}},
		{"dropbox", "account not linked", "bad", "auth", "reconnect", func(s M) { s["dropbox"].(M)["authenticated"] = false }},
		{"dropbox", "asks to sign in", "bad", "auth", "reconnect", func(s M) { s["dropbox"].(M)["statusText"] = "Waiting to be linked to a Dropbox account" }},
		{"dropbox", "client stopped", "warn", "service", "restart", func(s M) { s["dropbox"].(M)["running"] = false }},
		{"dropbox", "almost full", "warn", "quota", "", func(s M) { s["dropbox"].(M)["usedBytes"] = 1.99e9 }},
		{"dropbox", "not installed", "off", "config", "", func(s M) { s["dropbox"].(M)["installed"] = false }},
	}
	for _, c := range cases {
		st := healthy()
		c.edit(st)
		got := byID(Diagnose(inputOf(st), "rclone:", "icloud:"), c.id)
		fix := ""
		if got.Fix != nil {
			fix = got.Fix.Type
		}
		if got.State != c.state || got.Cause != c.cause || fix != c.fix {
			t.Errorf("%s/%s: %+v", c.id, c.name, got)
		}
	}
}

func TestLooseSecretFilesAreReportedByModeOnly(t *testing.T) {
	in := inputOf(healthy())
	in.Secrets = []secretFile{{"/home/u/.config/rclone/rclone.conf", 0o644}, {"/home/u/.config/omarchy-google/client.json", 0o600}}
	c := byID(Diagnose(in, "rclone:", "icloud:"), "credenciales")
	if c.State != "warn" || !strings.Contains(c.Evidence, "rclone.conf (0644)") || strings.Contains(c.Evidence, "client.json") {
		t.Fatalf("%+v", c)
	}
	in.Secrets = []secretFile{{"/x", 0o600}, {"/y", 0o400}}
	if c := byID(Diagnose(in, "rclone:", "icloud:"), "credenciales"); c.State != "ok" {
		t.Fatalf("%+v", c)
	}
	// a group-writable file is also too open
	in.Secrets = []secretFile{{"/z", 0o660}}
	if c := byID(Diagnose(in, "rclone:", "icloud:"), "credenciales"); c.State != "warn" {
		t.Fatalf("%+v", c)
	}
}

func TestNothingThatLooksLikeASecretIsShown(t *testing.T) {
	st := healthy()
	st["gdrive"].(M)["lastError"] = `oauth2: invalid_grant {"access_token":"ya29.SECRETSECRET123","refresh_token":"1//0gREFRESHREFRESH"} Authorization: Bearer ya29.OTHERSECRET456`
	c := byID(Diagnose(inputOf(st), "rclone:", "icloud:"), "drive")
	for _, leak := range []string{"SECRETSECRET", "REFRESHREFRESH", "OTHERSECRET"} {
		if strings.Contains(c.Evidence, leak) {
			t.Fatalf("leaked %s: %s", leak, c.Evidence)
		}
	}
	if !strings.Contains(c.Evidence, "oculto") {
		t.Fatalf("%s", c.Evidence)
	}
}

func newDoctorFx(t *testing.T, script ...string) *fx { return newFx(t, script...) }

func TestNoInternetAtAllIsTheNetworkNotTheAccounts(t *testing.T) {
	x := newDoctorFx(t)
	for _, id := range []string{"drive", "icloud", "gphotos", "dropbox"} {
		x.down[id] = true
	}
	x.status["gdrive"].(M)["mounted"] = false
	x.status["gdrive"].(M)["service"] = "failed"
	x.status["dropbox"].(M)["running"] = false
	r := x.ag.RunDoctor(false)
	if r.Online {
		t.Fatal("online")
	}
	for _, c := range r.Checks {
		if c.ID == "credenciales" {
			continue
		}
		if c.Cause != "network" || c.Fix != nil {
			t.Errorf("without internet the cause is the network and nothing is restarted: %+v", c)
		}
	}
	// a real sign-in problem is still a sign-in problem
	x.status = healthy()
	x.status["gdrive"].(M)["needsAuth"] = true
	if c := byID(x.ag.RunDoctor(false).Checks, "drive"); c.Cause != "auth" {
		t.Fatalf("%+v", c)
	}
}

func TestOnlyAStoppedServiceIsRestartedBySelfAndAtMostTwiceADay(t *testing.T) {
	x := newDoctorFx(t)
	x.ag.Cfg.AutoLibraryWrites = false
	down := func() {
		x.status["gdrive"] = M{"mounted": false, "service": "failed", "needsAuth": false, "cache": M{}}
		x.units = nil
	}
	x.ag.Unit = func(action, unit string) M {
		x.units = append(x.units, action+" "+unit)
		if action == "restart" {
			x.status["gdrive"] = healthy()["gdrive"]
		}
		return M{"ok": true}
	}
	down()
	r := x.ag.Doctor(false, true, false)
	if got := strings.Join(x.units, ","); got != "reset-failed rclone-gdrive.service,restart rclone-gdrive.service" {
		t.Fatalf("%s", got)
	}
	if c := byID(r.Checks, "drive"); c.State != "ok" || !strings.Contains(c.Evidence, "se arregló solo") {
		t.Fatalf("%+v", c)
	}
	down()
	x.ag.Doctor(false, true, false) // second attempt of the day
	down()
	r = x.ag.Doctor(false, true, false) // third: refused
	if len(x.units) != 0 {
		t.Fatalf("a third restart in one day: %v", x.units)
	}
	if c := byID(r.Checks, "drive"); c.State != "bad" || !strings.Contains(strings.Join(c.Next, " "), "2 veces hoy") {
		t.Fatalf("%+v", c)
	}
	x.now = x.now.Add(24 * time.Hour)
	down()
	x.ag.Doctor(false, true, false)
	if len(x.units) == 0 {
		t.Fatal("the allowance resets the next day")
	}
}

func TestTheTimerNeverOpensASignInAndNeverRestartsForAnAuthOrNetworkProblem(t *testing.T) {
	x := newDoctorFx(t)
	x.status["gdrive"].(M)["needsAuth"] = true
	x.status["icloud"].(M)["authError"] = "requestPCS"
	x.status["gphotos"].(M)["state"] = "auth"
	x.status["dropbox"].(M)["authenticated"] = false
	x.down["drive"] = true
	r := x.ag.Doctor(true, true, true)
	if len(x.signins) != 0 || len(x.units) != 0 || x.dropbox != 0 {
		t.Fatalf("signins %v units %v dropbox %d", x.signins, x.units, x.dropbox)
	}
	if r.Overall != "bad" {
		t.Fatal(r.Overall)
	}
	for _, c := range r.Checks {
		if c.ID != "credenciales" && c.Fix == nil {
			t.Errorf("each sign-in problem offers its button: %+v", c)
		}
	}
}

func TestApplyFixRefusesWhatWouldNotHelp(t *testing.T) {
	x := newDoctorFx(t)
	if err := x.ag.ApplyFix("drive", "restart"); err == nil {
		t.Fatal("restarting a healthy mount")
	}
	if err := x.ag.ApplyFix("drive", "reconnect"); err == nil || len(x.signins) != 0 {
		t.Fatal("signing in when nothing asks for it")
	}
	x.status["gdrive"].(M)["needsAuth"] = true
	if err := x.ag.ApplyFix("drive", "restart"); err == nil || len(x.units) != 0 {
		t.Fatalf("restart does not fix a withdrawn permission: %v", err)
	}
	if err := x.ag.ApplyFix("drive", "reconnect"); err != nil || len(x.signins) != 1 || x.signins[0] != "drive" {
		t.Fatalf("%v %v", err, x.signins)
	}
	for _, bad := range [][2]string{{"drive", "delete"}, {"../etc", "restart"}, {"credenciales", "reconnect"}, {"gphotos", "restart"}} {
		if err := x.ag.ApplyFix(bad[0], bad[1]); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	x.status["dropbox"].(M)["running"] = false
	if err := x.ag.ApplyFix("dropbox", "restart"); err != nil || x.dropbox != 1 {
		t.Fatalf("%v %d", err, x.dropbox)
	}
}

func TestNotificationsOncePerProblemRepeatLaterAndSayWhenFixed(t *testing.T) {
	x := newDoctorFx(t)
	x.status = healthy()
	x.status["gdrive"].(M)["needsAuth"] = true
	x.ag.Doctor(false, false, true)
	if len(x.notes) != 1 || !strings.HasPrefix(x.notes[0], "critical|Google Drive: hay que iniciar sesión|") {
		t.Fatalf("%v", x.notes)
	}
	x.now = x.now.Add(time.Hour)
	x.ag.Doctor(false, false, true)
	if len(x.notes) != 1 {
		t.Fatalf("the same problem must not nag every check: %v", x.notes)
	}
	x.now = x.now.Add(13 * time.Hour)
	x.ag.Doctor(false, false, true)
	if len(x.notes) != 2 {
		t.Fatalf("a problem that lasts is repeated after 12 h: %v", x.notes)
	}
	x.status = healthy()
	x.ag.Doctor(false, false, true)
	if len(x.notes) != 3 || !strings.HasPrefix(x.notes[2], "low|Nube|Ya funciona: drive") {
		t.Fatalf("%v", x.notes)
	}
	x.ag.Doctor(false, false, true)
	if len(x.notes) != 3 {
		t.Fatalf("%v", x.notes)
	}
	// a healthy first run says nothing at all
	y := newDoctorFx(t)
	y.status = healthy()
	y.ag.Doctor(false, false, true)
	if len(y.notes) != 0 {
		t.Fatalf("%v", y.notes)
	}
}

func TestNotificationsNeverCarryCredentials(t *testing.T) {
	x := newDoctorFx(t)
	x.status["gdrive"].(M)["needsAuth"] = true
	x.status["gdrive"].(M)["lastError"] = `invalid_grant refresh_token=1//0gTOPSECRETTOKEN`
	x.ag.Doctor(false, false, true)
	if len(x.notes) == 0 || strings.Contains(strings.Join(x.notes, "|"), "TOPSECRET") {
		t.Fatalf("%v", x.notes)
	}
}

func TestDoctorReportIsStoredAndReadable(t *testing.T) {
	x := newDoctorFx(t)
	if _, ok := x.ag.LoadDoctor(); ok {
		t.Fatal("nothing yet")
	}
	x.status["dropbox"].(M)["running"] = false
	x.ag.Doctor(false, false, false)
	r, ok := x.ag.LoadDoctor()
	if !ok || r.Overall != "warn" || byID(r.Checks, "dropbox").Cause != "service" {
		t.Fatalf("%+v", r)
	}
}

func TestSecretFileFactsReadModesNotContents(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "rclone.conf")
	_ = os.WriteFile(p, []byte("token = SHOULD-NEVER-BE-READ"), 0o644)
	st, _ := os.Stat(p)
	sf := secretFile{p, st.Mode()}
	in := inputOf(healthy())
	in.Secrets = []secretFile{sf}
	c := byID(Diagnose(in, "rclone:", "icloud:"), "credenciales")
	if strings.Contains(c.Evidence, "SHOULD-NEVER") || !strings.Contains(c.Evidence, "0644") {
		t.Fatalf("%+v", c)
	}
}

// ---- the agent

func TestAgentSeesTheDiagnosisAndFixesNeedAClick(t *testing.T) {
	x := newDoctorFx(t, `{"reply":"Drive perdió el permiso; pulsa Aplicar para reconectar.","actions":[{"type":"reconnect","ref":"D1"}]}`)
	x.ag.Cfg.AutoLibraryWrites = true // even when library writes are automatic, a sign-in is never automatic
	x.status["gdrive"].(M)["needsAuth"] = true
	a := ask(x, "¿por qué no sincroniza Drive?")
	p := x.prompts[0]
	for _, want := range []string{"DIAGNÓSTICO DE CUENTAS", "Google Drive: bad (causa: auth)", "ARREGLO D1 = reconnect «Reconnect Google Drive»", "Publicar aplicación"} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q:\n%s", want, p)
		}
	}
	if len(a.Proposals) != 1 || len(a.Applied) != 0 || len(x.signins) != 0 {
		t.Fatalf("a sign-in must wait for the click: %+v %v", a, x.signins)
	}
	done, err := x.ag.Apply(context.Background(), a.Proposals[0].ID)
	if err != nil || len(done) != 1 || len(x.signins) != 1 || x.signins[0] != "drive" {
		t.Fatalf("%v %v %v", done, err, x.signins)
	}
}

func TestAgentCannotProposeAFixThatDoesNotMatchTheProblem(t *testing.T) {
	x := newDoctorFx(t, `{"reply":"","actions":[{"type":"restart","ref":"D1"},{"type":"reconnect","ref":"D9"},{"type":"reconnect","ref":"S1"},{"type":"restart","ref":"F1"}]}`)
	x.status["gdrive"].(M)["needsAuth"] = true // D1 = reconnect
	a := ask(x, "arréglalo")
	if len(a.Proposals)+len(a.Applied) != 0 || len(a.Dropped) != 4 || len(x.units)+len(x.signins) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestForgedPendingFixesAreRefusedWhenApplied(t *testing.T) {
	x := newDoctorFx(t)
	x.status = healthy()
	forged := []Proposal{
		{ID: "a1", Action: Action{Type: "restart", Root: "drive", Label: "Restart Drive mount"}},
		{ID: "a2", Action: Action{Type: "reconnect", Root: "icloud", Label: "Renew Apple sign-in"}},
		{ID: "a3", Action: Action{Type: "reconnect", Root: "../../etc", Label: "x"}},
	}
	x.ag.savePending(forged)
	for _, id := range []string{"a1", "a2", "a3"} {
		if _, err := x.ag.Apply(context.Background(), id); err == nil {
			t.Errorf("%s: a fix for a healthy service must be refused", id)
		}
	}
	if len(x.units)+len(x.signins) != 0 {
		t.Fatalf("%v %v", x.units, x.signins)
	}
}

func TestEverythingFineAndAgentSaysSoWithoutOfferingFixes(t *testing.T) {
	x := newDoctorFx(t, `{"reply":"Todo bien.","actions":[]}`)
	x.status = healthy()
	ask(x, "¿están bien todas mis nubes?")
	p := x.prompts[0]
	if strings.Contains(p, "ARREGLO") || !strings.Contains(p, "Google Drive: ok") {
		t.Fatalf("%s", p)
	}
}

func TestAgentContextTellsItWhenThereIsNoInternet(t *testing.T) {
	x := newDoctorFx(t, `{"reply":"","actions":[]}`)
	for id := range providerHosts {
		x.down[id] = true
	}
	ask(x, "¿qué pasa?")
	if !strings.Contains(x.prompts[0], "SIN CONEXIÓN") {
		t.Fatalf("%s", x.prompts[0])
	}
}

func TestDeepCheckAsksGoogleAndTheQuickOneDoesNot(t *testing.T) {
	x := newDoctorFx(t)
	probes := 0
	x.ag.Probe = func() (bool, bool, string) { probes++; return false, true, "invalid_grant" }
	x.ag.RunDoctor(false)
	if probes != 0 {
		t.Fatal("a quick check must not call Google")
	}
	r := x.ag.RunDoctor(true)
	if probes != 1 || byID(r.Checks, "drive").Cause != "auth" {
		t.Fatalf("%d %+v", probes, byID(r.Checks, "drive"))
	}
}

func TestEachKindOfCredentialIsRedactedOnItsOwn(t *testing.T) {
	for name, in := range map[string]string{
		"bearer header":   "request failed with Bearer abcdefghij1234",
		"google token":    "response ya29.a0AfH6SMBxxxxxxxx rejected",
		"refresh token":   "stored 1//0gabcdefghijkLMNOP failed",
		"json field":      `{"client_secret":"s3cr3t-value-here"}`,
		"assignment":      "password=hunter2hunter2",
		"google secret":   "GOCSPX-abcdefghij_klmnop was refused",
		"colon and space": "token: abcdefghijkl",
	} {
		out := redact(in)
		for _, leak := range []string{"abcdefghij1234", "a0AfH6SMB", "0gabcdefghijk", "s3cr3t-value", "hunter2", "GOCSPX-abc", "abcdefghijkl"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaked %q: %s", name, leak, out)
			}
		}
	}
	if got := redact("el montaje no está activo (servicio: failed)"); got != "el montaje no está activo (servicio: failed)" {
		t.Fatalf("ordinary text must stay as it is: %s", got)
	}
}

func TestAFileGoogleRefusesIsNotBlamedOnTheLogin(t *testing.T) {
	st := healthy()
	st["gphotos"].(M)["error"] = "failed to commit batch: There was an error while trying to create this media item. (3)"
	c := byID(Diagnose(inputOf(st), "rclone:", "icloud:"), "gphotos")
	if c.Cause != "service" || c.Fix != nil || !strings.Contains(strings.Join(c.Next, " "), "no borro ni muevo") || strings.Contains(strings.Join(c.Next, " "), "gphotos-setup") {
		t.Fatalf("%+v", c)
	}
}
