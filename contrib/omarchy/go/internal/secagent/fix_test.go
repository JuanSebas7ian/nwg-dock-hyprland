package secagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mode(path string) os.FileMode {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	return info.Mode().Perm()
}

func TestMoveToVaultAndUndo(t *testing.T) {
	e := fake(t)
	from := e.p("Downloads/example-recovery-codes.txt")
	put(t, from, "secret", 0o644)
	key := "stray-~/Downloads/example-recovery-codes.txt"
	r := Scan(e, nil)
	if f := find(r, key); f == nil || f.Action == nil || f.Action.Kind != "move" {
		t.Fatal("no move offered")
	}
	msg, err := Fix(e, r, key)
	to := filepath.Join(e.Vault(), "example-recovery-codes.txt")
	if err != nil || exists(from) || mode(to) != 0o600 || mode(e.Vault()) != 0o700 || strings.Contains(msg, "secret") {
		t.Fatal(msg, err)
	}
	if len(History()) != 1 {
		t.Fatal("not recorded")
	}
	put(t, from, "new", 0o644)
	if _, err := Undo(e, key); err == nil {
		t.Fatal("overwrote a file")
	}
	os.Remove(from)
	if _, err := Undo(e, key); err != nil || mode(from) != 0o644 || exists(to) || len(History()) != 0 {
		t.Fatal(err)
	}
}

func TestFixRefusesWhatIsNotReported(t *testing.T) {
	e := fake(t)
	outside := filepath.Join(t.TempDir(), "outside")
	put(t, outside, "x", 0o600)
	put(t, e.p("Downloads/keep"), "x", 0o600)
	link := e.p("Downloads/example-recovery-codes.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	r := Scan(e, nil)
	for _, key := range []string{"stray-~/Downloads/keep", "stray-" + outside, "stray-~/Downloads/example-recovery-codes.txt", "group-docker", "nothing"} {
		if _, err := Fix(e, r, key); err == nil {
			t.Error("ran", key)
		}
	}
	if _, err := e.move("x", link); err == nil || !exists(outside) {
		t.Error("followed a link")
	}
}

func TestPermissionsUndoAndGroupGuide(t *testing.T) {
	e := fake(t)
	path := e.p(".config/gh/hosts.yml")
	put(t, path, "x", 0o644)
	key := "perm-.config/gh/hosts.yml"
	if _, err := Fix(e, Scan(e, nil), key); err != nil || mode(path) != 0o600 {
		t.Fatal(err)
	}
	if _, err := Undo(e, key); err != nil || mode(path) != 0o644 {
		t.Fatal(err)
	}
	if a, _ := e.plan(Finding{Key: "group-docker"}); a == nil || a.Kind != "group" {
		t.Fatal("no group action")
	}
	Record(Done{Key: "group-docker", Kind: "group"})
	if a, guide := e.plan(Finding{Key: "group-docker"}); a != nil || len(guide) == 0 {
		t.Fatal("should only say to log out")
	}
}
