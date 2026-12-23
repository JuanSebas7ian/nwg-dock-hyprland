// Package memagent is the agent of the Memory guard widget. The guard itself (omarchy-memguard, Rust) decides when to
// act on RAM and VRAM spikes; this agent explains what it sees and does, answers questions about memory, and proposes
// changes to the guard's settings. The model proposes, code decides: every change is validated against the guard's own
// schema, waits for a click, and is applied only through the guard's validated `set|add|remove|reset` commands.
package memagent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Env struct {
	// Run executes an allowed READ-ONLY command (see Allowed); refused ones return code -2 without starting anything.
	Run func(timeout time.Duration, name string, args ...string) (string, int)
	// Edit applies one settings change through the guard (see AllowedEdit); only called from a click.
	Edit func(op, key, value string) (string, int)
	Now  func() time.Time
}

var errNotAllowed = errors.New("command not allowed")

// Allowed is the whole list of commands the agent may run to LOOK. Nothing here changes anything, nothing takes root,
// nothing shows a command line (ps prints only the process name: command lines can carry tokens).
func Allowed(name string, args []string) error {
	j := strings.Join(args, " ")
	switch name {
	case "omarchy-memguard":
		switch j {
		case "status", "status --json", "explain", "ui", "ui --brief", "smoke":
			return nil
		}
	case "ps":
		if j == "-eo pid,rss,comm --sort=-rss" {
			return nil
		}
	case "nvidia-smi":
		if j == "--query-compute-apps=pid,used_memory,name --format=csv,noheader,nounits" {
			return nil
		}
	case "free":
		if j == "-b" {
			return nil
		}
	}
	return errNotAllowed
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9_.@:+-]{1,64}$`)
	keyRe  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,40}$`)
	numRe  = regexp.MustCompile(`^-?[0-9]{1,7}(\.[0-9]{1,3})?$`)
)

// AllowedEdit is the only way the agent changes anything: the guard's own settings command, with a closed set of
// operations and arguments that pass the same format checks the guard applies again.
func AllowedEdit(op, key, value string) error {
	switch op {
	case "set":
		if keyRe.MatchString(key) && numRe.MatchString(value) {
			return nil
		}
	case "add", "remove":
		if (key == "protect" || key == "ordinary" || key == "freezable") && nameRe.MatchString(value) {
			return nil
		}
	case "reset":
		if value == "" && (key == "" || keyRe.MatchString(key)) {
			return nil
		}
	}
	return errNotAllowed
}

func SafeRun(timeout time.Duration, name string, args ...string) (string, int) {
	if Allowed(name, args) != nil {
		return "", -2
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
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

func SafeEdit(op, key, value string) (string, int) {
	if AllowedEdit(op, key, value) != nil {
		return "", -2
	}
	args := []string{op}
	if key != "" {
		args = append(args, key)
	}
	if value != "" {
		args = append(args, value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "omarchy-memguard", args...).Output()
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out), ee.ExitCode()
	}
	if err != nil {
		return "", -1
	}
	return string(out), 0
}

func RealEnv() Env { return Env{Run: SafeRun, Edit: SafeEdit, Now: time.Now} }

var _ = os.Getenv

// RealNotify uses notify-send.
func RealNotify(level, title, body string) {
	u := "normal"
	if level == "warn" {
		u = "critical"
	}
	_ = exec.Command("notify-send", "-a", "Omarchy memory", "-u", u, "-i", "dialog-warning", title, body).Run()
}
