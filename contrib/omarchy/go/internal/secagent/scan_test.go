package secagent

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(path, mode)
}

func key(cipher string) string {
	raw := "openssh-key-v1\x00\x00\x00\x00\x04" + cipher + strings.Repeat("\x00", 40)
	return "-----BEGIN OPENSSH PRIVATE KEY-----\n" + base64.StdEncoding.EncodeToString([]byte(raw)) + "\n-----END OPENSSH PRIVATE KEY-----\n"
}

func fake(t *testing.T) Env {
	home := t.TempDir()
	_ = os.Chmod(home, 0o700)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local/state")) // never the real state
	return Env{Home: home, State: filepath.Join(home, ".local/state"), Now: func() time.Time { return time.Unix(1_800_000_000, 0) },
		Run: func(name string, args ...string) (string, error) {
			switch name {
			case "id":
				return "me wheel docker input", nil
			case "sudo":
				return "(root) NOPASSWD: /usr/bin/omarchy-dns Google\n", nil
			case "omarchy-hw":
				return `{"findings":[{"key":"secureboot","level":"medium","title":"off"},{"key":"x","level":"info","title":"no"}]}`, nil
			case "git":
				return "main.go\n.env\n.env.example\ncerts/server.pem\n", nil
			}
			return "", errors.New("missing")
		}}
}

func find(r Report, key string) *Finding {
	for i := range r.Findings {
		if r.Findings[i].Key == key {
			return &r.Findings[i]
		}
	}
	return nil
}

func TestScanFindsAndNeverQuotesSecrets(t *testing.T) {
	e := fake(t)
	const secret = "SUPERSECRET123"
	put(t, e.p(".config/rclone/rclone.conf"), "[r]\ntype = drive\ntoken = "+secret+"\n", 0o644)
	put(t, e.p("Documents/client_secret_1.json"), secret, 0o644)
	put(t, e.p("Documents/Obsidian/Privado/passwords.md"), secret, 0o600)
	put(t, e.p(".ssh/id_open"), key("none"), 0o600)
	put(t, e.p(".ssh/id_locked"), key("aes2"), 0o600)
	put(t, e.p("src/app/.git/HEAD"), "x", 0o600)
	e.Cmdline = e.p("cmdline")
	put(t, e.Cmdline, "rw rd.luks.options=tpm2-device=auto", 0o600)
	r := Scan(e, nil)
	for _, want := range []string{"sys-secureboot", "group-docker", "group-input", "perm-.config/rclone/rclone.conf",
		"stray-~/Documents/client_secret_1.json", "ssh-nopass-id_open", "git-~/src/app", "backup-none", "intel-stale", "tpm-unlock-alone", "accounts-due"} {
		if find(r, want) == nil {
			t.Errorf("missing %s", want)
		}
	}
	for _, bad := range []string{"sys-x", "sudo-nopasswd", "ssh-nopass-id_locked"} {
		if find(r, bad) != nil {
			t.Errorf("unexpected %s", bad)
		}
	}
	text := Text(r)
	if strings.Contains(text, secret) || strings.Contains(text, "passwords.md") || strings.Contains(text, ".env.example") {
		t.Error("report leaks content or private names:\n" + text)
	}
	if r.Verdict != "risk" {
		t.Error("docker group must be a risk, got", r.Verdict)
	}
}

func TestAcceptedReviewsAndSudo(t *testing.T) {
	e := fake(t)
	put(t, e.p(".config/gh/hosts.yml"), "x", 0o600)
	put(t, e.reviewsPath(), `{"github":1799999000}`, 0o600)
	r := Scan(e, map[string]bool{"group-docker": true})
	if find(r, "accounts-due") != nil || !find(r, "group-docker").Accepted || r.Verdict != "attention" {
		t.Error("review or acceptance not honoured:", r.Verdict)
	}
	for line, bad := range map[string]bool{"(ALL) NOPASSWD: ALL": true, "(root) NOPASSWD: /usr/bin/bash": true,
		"(root) NOPASSWD: /usr/bin/omarchy-dns DHCP": false} {
		if anyCommandRe.MatchString(line) != bad {
			t.Error("sudo rule", line)
		}
	}
}

func TestTightenOnlyReportedFiles(t *testing.T) {
	e := fake(t)
	t.Setenv("XDG_STATE_HOME", e.State)
	put(t, e.p(".netrc"), "x", 0o644)
	r := Scan(e, nil)
	for _, k := range []string{"plain-.netrc", "group-docker", "perm-/etc/shadow"} {
		if _, err := Tighten(r, k); err == nil {
			t.Error("changed something it must not:", k)
		}
	}
	if _, err := Tighten(r, "perm-.netrc"); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(e.p(".netrc")); info.Mode().Perm() != 0o600 {
		t.Error("mode", info.Mode().Perm())
	}
	if len(Fresh(r)) == 0 || len(Fresh(r)) != 0 {
		t.Error("a finding must be announced once")
	}
}

func TestRecoveryCodesAreHighAndForeignReposQuiet(t *testing.T) {
	e := fake(t)
	base := e.Run
	e.Run = func(name string, args ...string) (string, error) {
		if name == "git" && args[len(args)-1] == "remote.origin.url" {
			return "https://github.com/someone/else.git\n", nil
		}
		return base(name, args...)
	}
	put(t, e.p(".config/gh/hosts.yml"), "github.com:\n    user: me\n", 0o600)
	put(t, e.p("Downloads/example-recovery-codes.txt"), "x", 0o600)
	put(t, e.p("src/app/.git/HEAD"), "x", 0o600)
	r := Scan(e, nil)
	if f := find(r, "stray-~/Downloads/example-recovery-codes.txt"); f == nil || f.Level != "high" {
		t.Error("recovery codes must be high")
	}
	if f := find(r, "git-~/src/app"); f == nil || f.Level != "info" {
		t.Error("a cloned repository of someone else is only a note")
	}
}

func TestThreatsFromTheWatcher(t *testing.T) {
	e := fake(t)
	put(t, filepath.Join(e.State, "omarchy-agents/security/threats.json"),
		`{"at":1800000000,"items":[{"key":"pkg-openssl","level":"critical","title":"t","url":"https://x"},{"key":"odd","level":"whatever"}]}`, 0o600)
	r := Scan(e, nil)
	if f := find(r, "pkg-openssl"); f == nil || f.Level != "critical" || f.Area != "amenazas" {
		t.Error("threat not imported")
	}
	if find(r, "odd") != nil || find(r, "intel-stale") != nil || find(r, "tpm-unlock-alone") != nil {
		t.Error("unexpected finding")
	}
}

func TestPlainKeepsLinesDropsMarkdown(t *testing.T) {
	if got := plain("## Disco\n\n* **uno** <x>\n`dos`", 100); got != "Disco\n• uno ‹x›\ndos" {
		t.Errorf("%q", got)
	}
}

func TestPINSilencesTheTPMWarning(t *testing.T) {
	e := fake(t)
	e.Cmdline, e.PINMark = e.p("cmdline"), e.p("tpm2-pin")
	put(t, e.Cmdline, "rd.luks.options=tpm2-device=auto", 0o600)
	user := filepath.Join(e.State, "omarchy-agents/security/tpm-pin")
	put(t, user, "yes\n", 0o600)
	if find(Scan(e, nil), "tpm-unlock-alone") != nil {
		t.Error("warned with a PIN")
	}
	put(t, e.PINMark, "no\n", 0o644) // the PIN was removed: root's mark wins
	if find(Scan(e, nil), "tpm-unlock-alone") == nil {
		t.Error("silent without a PIN")
	}
}
