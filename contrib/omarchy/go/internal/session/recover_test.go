package session

import "testing"

func TestAllowRestore(t *testing.T) {
	ok, h := AllowRestore("", 1000)
	ok2, h := AllowRestore(h, 1100)
	ok3, h := AllowRestore(h, 1200)
	ok4, _ := AllowRestore(h, 2000)
	if !ok || !ok2 || ok3 || !ok4 {
		t.Fatal(ok, ok2, ok3, ok4)
	}
	if ok, _ := AllowRestore("junk\n99999", 1000); !ok {
		t.Fatal("garbage must not block")
	}
}

func TestAvailableKB(t *testing.T) {
	if AvailableKB("MemTotal: 9 kB\nMemAvailable:  1234 kB\n") != 1234 || AvailableKB("") != -1 {
		t.Fatal("meminfo")
	}
}
