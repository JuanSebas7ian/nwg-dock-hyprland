// omarchy-crashai: the crash diagnosis agent.
//
//	check [--notify]  look for new events and warn about them
//	list              events of the last 30 days
//	show [id]         report of one event (default: the latest)
//	open [id]         report plus the repairs, applied only if you choose one
//	notify <id>       desktop notification with a "see report" button
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"omarchy/internal/agentkit"
	c "omarchy/internal/crashagent"
)

func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func env() c.Env {
	home, _ := os.UserHomeDir()
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return c.Env{Home: home, State: state, PacmanLog: "/var/log/pacman.log", Now: time.Now,
		Coredumps: func() ([]byte, error) {
			s, err := run("coredumpctl", "list", "--json=short", "--no-pager")
			return []byte(s), err
		}}
}

func system() c.System {
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		h, _ := os.UserHomeDir()
		cfg = filepath.Join(h, ".config")
	}
	return c.System{Config: cfg, Run: run}
}

func find(events []c.Event, id string) (c.Event, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		if id == "" || events[i].ID == id {
			return events[i], true
		}
	}
	return c.Event{}, false
}

// report builds the text once per event and keeps it.
func report(e c.Env, ev c.Event, all []c.Event) string {
	path := filepath.Join(agentkit.StateDir("crash"), ev.ID+".txt")
	if b, err := os.ReadFile(path); err == nil {
		return string(b)
	}
	facts := c.Facts(e, ev, all)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	text := facts
	if why := c.Explain(ctx, facts); why != "" {
		text += "\nExplicación (modelo local):\n" + why + "\n"
		agentkit.WriteFile(path, []byte(text))
	}
	return text
}

func safeMode() bool {
	paths, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		args := strings.Split(string(b), "\x00")
		if filepath.Base(args[0]) == "Hyprland" && strings.Contains(string(b), "\x00--safe-mode\x00") {
			return true
		}
	}
	return false
}

func notify(ev c.Event) {
	body := c.Title(ev) + " (" + ev.At.Local().Format("02/01 15:04") + ")"
	if safeMode() {
		// there is no shell to show notifications: Hyprland draws this itself
		_, _ = run("hyprctl", "notify", "1", "30000", "0", body+". Informe: omarchy-crashai open")
		return
	}
	out, err := exec.Command("notify-send", "-u", "critical", "-A", "open=Ver informe", "Diagnóstico de caídas", body).Output()
	if err == nil && strings.TrimSpace(string(out)) == "open" {
		self, _ := os.Executable()
		cmd := exec.Command("uwsm-app", "--", "xdg-terminal-exec", self, "open", ev.ID)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		_ = cmd.Run()
	}
}

// check marks what is new as seen and returns it. The first run only takes note.
func check(events []c.Event) []c.Event {
	path := filepath.Join(agentkit.StateDir("crash"), "seen.json")
	seen := map[string]bool{}
	b, err := os.ReadFile(path)
	first := err != nil
	_ = json.Unmarshal(b, &seen)
	var fresh []c.Event
	keep := map[string]bool{}
	for _, ev := range events {
		if !seen[ev.ID] && !first {
			fresh = append(fresh, ev)
		}
		keep[ev.ID] = true
	}
	out, _ := json.Marshal(keep)
	agentkit.WriteFile(path, out)
	return fresh
}

func open(e c.Env, ev c.Event, all []c.Event) {
	fmt.Println(report(e, ev, all))
	s := system()
	in := bufio.NewReader(os.Stdin)
	for {
		actions := c.Actions(s, ev)
		if len(actions) == 0 {
			fmt.Print("No hay ningún arreglo automático para esto. Enter para cerrar.")
			_, _ = in.ReadString('\n')
			return
		}
		fmt.Println("Arreglos posibles (no se aplica nada si no eliges):")
		for i, a := range actions {
			fmt.Printf("  %d) %s\n", i+1, a.Label)
		}
		fmt.Print("Número, o Enter para cerrar: ")
		line, _ := in.ReadString('\n')
		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || n < 1 || n > len(actions) {
			return
		}
		msg, err := c.Apply(s, ev, actions[n-1].ID)
		audit := agentkit.Audit{Path: filepath.Join(agentkit.StateDir("crash"), "actions.jsonl")}
		if err != nil {
			audit.Log("failed", actions[n-1].ID+": "+err.Error())
			fmt.Println("No se pudo:", err)
		} else {
			audit.Log("applied", actions[n-1].ID+" for "+ev.ID)
			fmt.Println(msg)
		}
	}
}

func main() {
	cmd, arg := "show", ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if len(os.Args) > 2 {
		arg = os.Args[2]
	}
	e := env()
	events := c.Collect(e)
	if cmd == "check" {
		for _, ev := range check(events) {
			fmt.Println("new:", ev.ID, c.Title(ev))
			report(e, ev, events)
			if arg == "--notify" {
				self, _ := os.Executable()
				// waiting for a click must not hold up the timer
				_, _ = run("systemd-run", "--user", "--collect", "--quiet", self, "notify", ev.ID)
			}
		}
		return
	}
	if cmd == "list" {
		for _, ev := range events {
			fmt.Printf("%-32s %s  %s\n", ev.ID, ev.At.Local().Format("2006-01-02 15:04"), c.Title(ev))
		}
		return
	}
	ev, ok := find(events, arg)
	if !ok {
		fmt.Println("No hay ninguna caída registrada en los últimos 30 días.")
		return
	}
	switch cmd {
	case "show":
		fmt.Print(report(e, ev, events))
	case "open":
		open(e, ev, events)
	case "notify":
		notify(ev)
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-crashai check [--notify]|list|show [id]|open [id]|notify <id>")
		os.Exit(2)
	}
}
