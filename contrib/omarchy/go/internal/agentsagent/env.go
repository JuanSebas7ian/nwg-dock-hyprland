// Package agentsagent is the agent of the Agents widget (usage, limits and pace of every coding agent on this machine).
// It reads the usage records that Omarchy's collectors write, explains them, recommends which agent to use while the
// limits last, and proposes two things only: which agent is the default and refreshing the records. The model proposes,
// code decides: a change waits for a click, is checked again against the live records, and goes through the closed list
// of commands below. It never signs in, switches accounts, installs, edits files or runs anything else.
package agentsagent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Env is everything the agent touches outside itself, so tests replace it.
type Env struct {
	// UsageDir holds one <agent>.json per agent (Omarchy's collectors write them).
	UsageDir string
	// DefaultFile holds the id of the default agent (written by omarchy-default-agent).
	DefaultFile string
	// Run executes an allowed READ-ONLY command (see Allowed); refused ones return -2 without starting anything.
	Run func(timeout time.Duration, name string, args ...string) (string, int)
	// Act runs one change (see AllowedAct); only called from a click or a budgeted refresh.
	Act func(timeout time.Duration, name string, args ...string) (string, int)
	Now func() time.Time
}

var errNotAllowed = errors.New("command not allowed")

// KnownAgents are the agents omarchy-default-agent accepts. The default can only be one of these.
var KnownAgents = []string{"local", "pi", "omp", "opencode", "ori", "claude", "codex", "grok", "openclaw", "agy", "hermes",
	"copilot", "crush", "cursor-agent", "muse", "kimi", "qwen", "dsh", "mcode", "freebuff", "kilo", "devin", "amp"}

var agentRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,19}$`)

// IsAgent says whether name is one omarchy-default-agent knows.
func IsAgent(name string) bool {
	for _, a := range KnownAgents {
		if a == name {
			return true
		}
	}
	return false
}

// Allowed is the whole list of commands the agent may run to LOOK: only «is this agent installed?».
func Allowed(name string, args []string) error {
	if name == "omarchy-default-agent" && len(args) == 2 && args[0] == "--installed" && agentRe.MatchString(args[1]) && IsAgent(args[1]) {
		return nil
	}
	return errNotAllowed
}

// AllowedAct is the only way the agent changes anything: set the default agent, or refresh the usage records.
func AllowedAct(name string, args []string) error {
	switch {
	case name == "omarchy-default-agent" && len(args) == 2 && args[0] == "--select" && agentRe.MatchString(args[1]) && IsAgent(args[1]):
		return nil
	case name == "omarchy-agent-usage-update" && len(args) == 0:
		return nil
	}
	return errNotAllowed
}

func runCmd(timeout time.Duration, name string, args []string) (string, int) {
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

// SafeRun is the real read-only runner.
func SafeRun(timeout time.Duration, name string, args ...string) (string, int) {
	if Allowed(name, args) != nil {
		return "", -2
	}
	return runCmd(timeout, name, args)
}

// SafeAct is the real change runner.
func SafeAct(timeout time.Duration, name string, args ...string) (string, int) {
	if AllowedAct(name, args) != nil {
		return "", -2
	}
	return runCmd(timeout, name, args)
}

func RealEnv() Env {
	home, _ := os.UserHomeDir()
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	conf := os.Getenv("XDG_CONFIG_HOME")
	if conf == "" {
		conf = filepath.Join(home, ".config")
	}
	return Env{
		UsageDir:    filepath.Join(state, "omarchy", "agents", "usage"),
		DefaultFile: filepath.Join(conf, "omarchy", "defaults", "agent"),
		Run:         SafeRun, Act: SafeAct, Now: time.Now,
	}
}
