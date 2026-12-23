// Package aiagent is the agent of the Local AI widget (llama.cpp router, Ollama, Hugging Face downloads). It explains what
// models are installed, what fits the 12 GB GPU, why something is slow, and proposes changes (load, unload, default model,
// a few settings, a download, a deletion). The model proposes, code decides: every change waits for a click, is checked
// again against the live state, and goes only through omarchy-llm's own validated commands.
package aiagent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Env is everything the agent touches in the outside world, so tests replace it.
type Env struct {
	// Run executes an allowed READ-ONLY command (see Allowed); refused ones return code -2 without starting anything.
	Run func(timeout time.Duration, name string, args ...string) (string, int)
	// Act runs one change through omarchy-llm (see AllowedAct); only called from a click.
	Act func(args ...string) (string, int)
	Now func() time.Time
	// Mem reads the memory state (nil = unknown, the memory check is skipped).
	Mem func() Mem
}

var errNotAllowed = errors.New("command not allowed")

var (
	queryRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:/+-]{0,59}$`)
	repoRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,59}/[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	quantRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{1,24}$`)
	idRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	tagRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,60}(/[a-z0-9._-]{1,60})?:[a-z0-9][a-z0-9._-]{0,40}$`)
	numRe   = regexp.MustCompile(`^[0-9]{1,7}$`)
)

// Allowed is the whole list of commands the agent may run to LOOK. Nothing here changes anything or needs root; the
// searches only read public catalogues (Hugging Face, ollama.com) and only with a plain-text query.
func Allowed(name string, args []string) error {
	j := strings.Join(args, " ")
	switch name {
	case "omarchy-llm":
		if j == "status" || j == "config" {
			return nil
		}
		if len(args) == 2 {
			switch {
			case (args[0] == "hf-search" || args[0] == "ollama-search") && (args[1] == "" || queryRe.MatchString(args[1])):
				return nil
			case args[0] == "hf-files" && repoRe.MatchString(args[1]):
				return nil
			}
		}
	case "systemctl":
		if j == "--user list-units omarchy-llm-pull-* --no-legend --plain" {
			return nil
		}
	}
	return errNotAllowed
}

// AllowedAct is the only way the agent changes anything. Each shape is closed: a fixed verb and arguments that match a
// strict pattern. Settings keys are a short list with their numeric ranges; everything else is refused here.
func AllowedAct(args []string) error {
	if len(args) == 0 {
		return errNotAllowed
	}
	n := len(args)
	switch args[0] {
	case "load", "unload", "hf-rm":
		if n == 2 && idRe.MatchString(args[1]) {
			return nil
		}
	case "ollama-rm":
		if n == 2 && (tagRe.MatchString(args[1]) || idRe.MatchString(args[1])) {
			return nil
		}
	case "restart":
		if n == 1 {
			return nil
		}
	case "backend":
		if n == 2 && (args[1] == "llama" || args[1] == "ollama") {
			return nil
		}
	case "pull-hf": // omarchy-llm hf-pull <repo> <quant> [--mmproj], detached
		if (n == 3 || n == 4 && args[3] == "--mmproj") && repoRe.MatchString(args[1]) && quantRe.MatchString(args[2]) {
			return nil
		}
	case "pull-ollama":
		if n == 2 && tagRe.MatchString(args[1]) {
			return nil
		}
	case "set": // set [--model <id>] <key> <value>
		a := args[1:]
		if len(a) >= 2 && a[0] == "--model" {
			if !idRe.MatchString(a[1]) {
				return errNotAllowed
			}
			a = a[2:]
			if len(a) == 2 && a[0] == "ctx" && numRe.MatchString(a[1]) {
				return nil
			}
			return errNotAllowed
		}
		if len(a) == 2 {
			switch a[0] {
			case "defaultModel":
				if idRe.MatchString(a[1]) {
					return nil
				}
			case "idleSeconds", "maxLoaded":
				if numRe.MatchString(a[1]) {
					return nil
				}
			case "autoTune":
				if a[1] == "on" || a[1] == "off" {
					return nil
				}
			}
		}
	}
	return errNotAllowed
}

// SafeRun is the real read-only runner.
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

// SafeAct runs a change. Downloads are handed to a transient user unit so they outlive the click and show up as
// `omarchy-llm-pull-*` (the agent reads that list to say what is downloading); everything else runs to completion.
func SafeAct(args ...string) (string, int) {
	if AllowedAct(args) != nil {
		return "", -2
	}
	timeout := 60 * time.Second
	name, cargs := "omarchy-llm", args
	switch args[0] {
	case "load":
		timeout = 5 * time.Minute
	case "pull-hf", "pull-ollama":
		unit := fmt.Sprintf("omarchy-llm-pull-%d", time.Now().Unix())
		verb := map[string]string{"pull-hf": "hf-pull", "pull-ollama": "ollama-pull"}[args[0]]
		name = "systemd-run"
		cargs = append([]string{"--user", "--collect", "--quiet", "--unit=" + unit, "omarchy-llm", verb}, args[1:]...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, cargs...).Output()
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out) + string(ee.Stderr), ee.ExitCode()
	}
	if err != nil {
		return "", -1
	}
	return string(out), 0
}

func RealEnv() Env { return Env{Run: SafeRun, Act: SafeAct, Now: time.Now, Mem: ReadMem} }
