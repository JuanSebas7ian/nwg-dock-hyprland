// Package hwagent is the agent of the Hardware widget: it answers questions about this machine's specifications,
// scans its security posture, tracks drivers and firmware, validates them, and proposes (never silently performs)
// updates. The model only turns text into text; everything it may do is decided by this code:
//
//   - Reading is limited to an allowlist of read-only commands and to /sys, /proc and a few config files. There is no
//     way to run sudo, pkexec, a shell, or any command that writes (see Allowed).
//   - Findings, update lists and verdicts are computed by code, never by the model; the model can only explain them.
//   - The only things that change are three click-confirmed actions: open the OFFICIAL driver update or firmware update
//     in a terminal (the user types the password there), accept a known risk, or trust a new USB device. The BIOS is
//     never flashed from here. Every proposal is checked again right before it runs.
package hwagent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"omarchy/internal/hw"
)

// Env is everything the agent touches in the system, replaceable in tests.
type Env struct {
	Run    func(timeout time.Duration, name string, args ...string) (string, int)
	Read   func(p string) string   // a small file, trimmed ("" if missing)
	Raw    func(p string) []byte   // the bytes of a small file (EFI variables)
	List   func(p string) []string // names in a directory
	Exists func(p string) bool
	Stat   func(p string) (os.FileInfo, error)
	Now    func() time.Time
	Home   string
	// The only two ways the autopilot can change anything by itself (see AllowedFix): lower a credentials file's mode,
	// and restart one failed user service. Neither needs root.
	Lstat func(p string) (os.FileInfo, error)
	Chmod func(p string, m os.FileMode) error
	Fix   func(name string, args ...string) (string, int)
	// Terminal opens one of the two fixed official update commands in a floating terminal.
	Terminal func(cmd string) error
}

func RealEnv() Env {
	return Env{Run: SafeRun, Read: hw.Read, Raw: rawRead, List: hw.ListDir, Exists: pathExists,
		Stat: os.Stat, Lstat: os.Lstat, Chmod: os.Chmod, Fix: SafeFix, Now: time.Now, Home: hw.Home(), Terminal: openTerminal}
}

func pathExists(p string) bool { _, err := os.Stat(realPath(p)); return err == nil }

func realPath(p string) string {
	if hw.SysRoot != "" && (strings.HasPrefix(p, "/sys/") || strings.HasPrefix(p, "/proc/")) {
		return hw.SysRoot + p
	}
	return p
}

func rawRead(p string) []byte {
	f, err := os.Open(realPath(p))
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, 4096)
	n, _ := f.Read(b)
	return b[:n]
}

var errNotAllowed = errors.New("command not allowed")

var flagsOnly = regexp.MustCompile(`^-[-A-Za-z0-9=,._:]*$`)

// Allowed says whether a command is one of the read-only ones the agent may run. Everything else (sudo, pkexec, doas, a
// shell, rm, pacman -S, systemctl restart, fwupdmgr update, hwcheck baseline…) is refused here, in code.
func Allowed(name string, args []string) error {
	base := filepath.Base(name)
	if base != name && name != "/usr/local/lib/omarchy/omarchy-compat" {
		return errNotAllowed
	}
	allFlags := func() bool {
		for _, a := range args {
			if !flagsOnly.MatchString(a) {
				return false
			}
		}
		return true
	}
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	ok := false
	switch base {
	case "lspci", "lsusb", "lscpu", "ss", "nvidia-smi", "sensors", "uname":
		ok = allFlags()
	case "lsblk":
		// flags, and the column list that follows -o
		ok = true
		for i, a := range args {
			if flagsOnly.MatchString(a) || (i > 0 && args[i-1] == "-o" && regexp.MustCompile(`^[A-Z,\-]+$`).MatchString(a)) {
				continue
			}
			ok = false
		}
	case "systemctl":
		switch first {
		case "is-active", "is-enabled":
			ok = len(args) == 2 && regexp.MustCompile(`^[A-Za-z0-9@._-]+$`).MatchString(args[1])
		case "--failed":
			ok = allFlags()
		case "--user":
			ok = len(args) >= 2 && args[1] == "--failed" && allFlags()
		}
	case "fwupdmgr":
		ok = (first == "get-devices" || first == "get-updates" || first == "security") && allFlags2(args[1:])
	case "checkupdates":
		ok = len(args) == 0
	case "pacman":
		ok = len(args) >= 1 && regexp.MustCompile(`^-Q[ikq]*$`).MatchString(first) && namesOnly(args[1:])
	case "dkms":
		ok = len(args) == 1 && first == "status"
	case "hyprctl":
		ok = len(args) == 2 && first == "monitors" && args[1] == "-j"
	case "omarchy-hwcheck":
		ok = len(args) == 1 && (first == "--json" || first == "state")
	case "omarchy-compat":
		ok = len(args) == 1 && first == "preflight"
	case "omarchy-drivers":
		ok = len(args) == 0
	}
	if !ok {
		return errNotAllowed
	}
	return nil
}

func allFlags2(args []string) bool {
	for _, a := range args {
		if !flagsOnly.MatchString(a) {
			return false
		}
	}
	return true
}

func namesOnly(args []string) bool {
	for _, a := range args {
		if !regexp.MustCompile(`^[a-z0-9@._+-]+$`).MatchString(a) {
			return false
		}
	}
	return true
}

// SafeRun runs an allowed command with a time limit and a minimal environment; refused commands return code -2.
func SafeRun(timeout time.Duration, name string, args ...string) (string, int) {
	if err := Allowed(name, args); err != nil {
		return "", -2
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	var o strings.Builder
	cmd.Stdout = &o
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err := cmd.Run()
	out := o.String()
	if len(out) > 1<<20 {
		out = out[:1<<20]
	}
	if ctx.Err() != nil {
		return "", -1
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return out, ee.ExitCode()
	}
	if err != nil {
		return "", -1
	}
	return out, 0
}

// The only commands the agent can ever launch are these two and the guided fixes of fixes.go, all interactive (they
// ask in the terminal): the driver update (compatibility check, then `omarchy update`, then validation) and the firmware update.
const (
	CmdUpdateDrivers  = "omarchy-drivers update"
	CmdUpdateFirmware = "omarchy-drivers firmware"
)

func openTerminal(cmd string) error {
	if cmd != CmdUpdateDrivers && cmd != CmdUpdateFirmware && cmd != CmdFixServices && cmd != CmdFixPacnew {
		return errors.New("that command cannot be launched from here")
	}
	c := exec.Command("omarchy-launch-floating-terminal-with-presentation", cmd)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// allowedInFix is everything the guided fixes may run: read the failed units and their log, compare two files, and,
// after a "y", restart one user service or delete one .pacnew/.pacsave copy.
func allowedInFix(name string, args []string) bool {
	switch {
	case name == "systemctl" && strings.Join(args, " ") == "--user --failed --plain --no-legend --no-pager":
		return true
	case name == "systemctl" && len(args) == 3 && args[0] == "--user" && (args[1] == "restart" || args[1] == "reset-failed"):
		return unitRe.MatchString(args[2])
	case name == "journalctl":
		return len(args) == 6 && args[0] == "--user" && args[1] == "-u" && unitRe.MatchString(args[2]) && strings.Join(args[3:], " ") == "-n 15 --no-pager"
	case name == "diff":
		return len(args) == 3 && args[0] == "-u" && args[2] != args[1] && strings.HasPrefix(args[2], args[1]+".pac")
	case name == "sudo":
		return len(args) == 3 && args[0] == "rm" && args[1] == "--" && filepath.Clean(args[2]) == args[2] && strings.HasPrefix(args[2], "/etc/") &&
			(strings.HasSuffix(args[2], ".pacnew") || strings.HasSuffix(args[2], ".pacsave"))
	}
	return false
}

// TerminalIO runs the guided fixes for real, inside the terminal opened for them.
func TerminalIO() FixIO {
	return FixIO{
		In: os.Stdin, Out: os.Stdout,
		Show: func(name string, args ...string) (string, int) {
			if !allowedInFix(name, args) {
				return "", -2
			}
			b, err := exec.Command(name, args...).CombinedOutput()
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				return string(b), ee.ExitCode()
			}
			if err != nil {
				return string(b), -1
			}
			return string(b), 0
		},
		Do: func(name string, args ...string) error {
			if !allowedInFix(name, args) {
				return errNotAllowed
			}
			c := exec.Command(name, args...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			return c.Run()
		},
	}
}

var unitRe = regexp.MustCompile(`^[A-Za-z0-9@._-]+\.service$`)

// AllowedFix is the whole list of commands the autopilot may run that change something: restart ONE failed user
// service. Nothing else (no --system, no stop/disable, no other verb).
func AllowedFix(name string, args []string) error {
	if name == "systemctl" && len(args) == 3 && args[0] == "--user" && args[1] == "restart" && unitRe.MatchString(args[2]) {
		return nil
	}
	return errNotAllowed
}

// SafeFix runs an allowed fix command; refused ones return -2 without starting anything.
func SafeFix(name string, args ...string) (string, int) {
	if AllowedFix(name, args) != nil {
		return "", -2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var o strings.Builder
	cmd.Stdout = &o
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		return o.String(), ee.ExitCode()
	}
	if err != nil {
		return "", -1
	}
	return o.String(), 0
}
