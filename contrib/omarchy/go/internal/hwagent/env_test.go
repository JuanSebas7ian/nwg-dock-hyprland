package hwagent

import (
	"strings"
	"testing"
)

// The agent can only run read-only commands. Everything that could change the system, escalate, or run something else
// is refused by code before any process starts.
func TestAllowlistAcceptsOnlyReadOnlyCommands(t *testing.T) {
	ok := [][]string{
		{"lspci", "-nn"}, {"lsusb"}, {"lscpu"}, {"ss", "-tulnH"}, {"ss", "-tulnpH"}, {"uname", "-r"}, {"sensors", "-j"},
		{"lsblk", "-J", "-o", "NAME,TYPE,MOUNTPOINTS"}, {"lsblk", "-J", "-b", "-d", "-o", "NAME,MODEL,SIZE,ROTA,TRAN,TYPE"},
		{"systemctl", "is-active", "ufw"}, {"systemctl", "is-enabled", "sshd"}, {"systemctl", "--failed", "--no-legend"}, {"systemctl", "--user", "--failed"},
		{"fwupdmgr", "get-devices", "--json"}, {"fwupdmgr", "get-updates", "--json"}, {"fwupdmgr", "security", "--json"},
		{"checkupdates"}, {"pacman", "-Qq", "amd-ucode"}, {"pacman", "-Qkq", "linux", "glibc"}, {"pacman", "-Qi", "linux"},
		{"dkms", "status"}, {"hyprctl", "monitors", "-j"}, {"omarchy-hwcheck", "--json"}, {"omarchy-hwcheck", "state"},
		{"omarchy-compat", "preflight"}, {"/usr/local/lib/omarchy/omarchy-compat", "preflight"}, {"omarchy-drivers"},
		{"nvidia-smi", "--query-gpu=name", "--format=csv,noheader"},
	}
	for _, c := range ok {
		if err := Allowed(c[0], c[1:]); err != nil {
			t.Errorf("should be allowed: %v", c)
		}
	}
	bad := [][]string{
		{"sudo", "true"}, {"pkexec", "true"}, {"doas", "ls"}, {"su", "-"}, {"sh", "-c", "id"}, {"bash", "-c", "id"}, {"env", "x"}, {"xargs", "rm"},
		{"rm", "-rf", "x"}, {"mv", "a", "b"}, {"dd", "if=/dev/zero"}, {"tee", "x"}, {"curl", "http://x"}, {"python3", "-c", "1"},
		{"pacman", "-S", "linux"}, {"pacman", "-Syu"}, {"pacman", "-R", "x"}, {"pacman", "-Qkq", "linux;rm"}, {"pacman", "-U", "x"},
		{"systemctl", "restart", "sshd"}, {"systemctl", "stop", "ufw"}, {"systemctl", "enable", "x"}, {"systemctl", "is-active", "a b;c"},
		{"fwupdmgr", "update"}, {"fwupdmgr", "install", "x"}, {"fwupdmgr", "refresh", "--force"}, {"fwupdmgr", "get-devices", "x y"},
		{"omarchy-hwcheck", "baseline"}, {"omarchy-hwcheck", "baseline", "--force"}, {"omarchy-hwcheck"},
		{"omarchy-drivers", "update"}, {"omarchy-drivers", "firmware"}, {"omarchy-compat", "post"},
		{"hyprctl", "dispatch", "exit"}, {"hyprctl", "monitors"}, {"dkms", "remove", "x"},
		{"lspci", "-nn; id"}, {"ss", "$(id)"}, {"lsblk", "-o", "NAME;rm"},
		{"/usr/bin/sudo", "true"}, {"../../bin/sudo", "true"}, {"/tmp/lspci"}, {"checkupdates", "--download"},
	}
	for _, c := range bad {
		if err := Allowed(c[0], c[1:]); err == nil {
			t.Errorf("must be refused: %v", c)
		}
	}
}

func TestSafeRunRefusesWithoutStartingAnything(t *testing.T) {
	if _, code := SafeRun(0, "sudo", "true"); code != -2 {
		t.Fatalf("code %d", code)
	}
	if _, code := SafeRun(0, "pacman", "-S", "x"); code != -2 {
		t.Fatalf("code %d", code)
	}
}

// Only the two official update commands can ever be launched in a terminal.
func TestTerminalLaunchesOnlyTheTwoFixedCommands(t *testing.T) {
	for _, c := range []string{"omarchy-drivers update; id", "sudo pacman -Syu", "omarchy update", "", "bash", CmdUpdateDrivers + " --yes"} {
		if err := openTerminal(c); err == nil {
			t.Errorf("%q must not launch", c)
		}
	}
	if CmdUpdateDrivers != "omarchy-drivers update" || CmdUpdateFirmware != "omarchy-drivers firmware" {
		t.Fatal("the fixed commands changed")
	}
	if strings.Contains(CmdUpdateDrivers+CmdUpdateFirmware, "--yes") {
		t.Fatal("the update must ask, never run with --yes")
	}
}
