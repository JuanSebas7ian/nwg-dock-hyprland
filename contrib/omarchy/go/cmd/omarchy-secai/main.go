// omarchy-secai: the local security agent.
//
//	scan                 check the PC and print the report
//	open                 report, questions and the one repair, in a terminal
//	ask "question"       ask the local model about the report
//	accounts [done|undo <id>]  what to check in each online account
//	accept|unaccept <key>      stop or resume showing a risk
//	watch                check and notify only new serious findings (omarchy-secwatch calls it)
//	refresh              download the threat lists now and check again
//	json [--refresh]     everything as JSON: the contract for the panel and other programs
//	ask --json "question"      the answer as JSON
//	fix <key>            run the action a finding offers (the panel's click)
//	undo <key>           revert it
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"omarchy/internal/agentkit"
	s "omarchy/internal/secagent"
)

func env() s.Env {
	home, _ := os.UserHomeDir()
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return s.Env{Home: home, State: state, Cmdline: "/proc/cmdline", PINMark: "/var/lib/omarchy/tpm2-pin", Now: time.Now, Run: func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		out, err := exec.CommandContext(ctx, name, args...).Output()
		return string(out), err
	}}
}

func scan(e s.Env) s.Report {
	r := s.Scan(e, s.Accepted())
	b, _ := json.MarshalIndent(r, "", " ")
	agentkit.WriteFile(filepath.Join(agentkit.StateDir("security"), "report.json"), b)
	return r
}

func ask(r s.Report, q string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := s.Ask(ctx, r, q)
	if err != nil {
		fmt.Println("El modelo local no respondió:", err)
		return
	}
	fmt.Println(out)
}

func accounts(e s.Env, args []string) {
	done := e.Reviews()
	found := e.Detected()
	if len(args) == 2 && (args[0] == "done" || args[0] == "undo") {
		for _, a := range found {
			if a.ID != args[1] {
				continue
			}
			if args[0] == "done" {
				done[a.ID] = e.Now().Unix()
			} else {
				delete(done, a.ID)
			}
			b, _ := json.Marshal(done)
			agentkit.WriteFile(filepath.Join(agentkit.StateDir("security"), "accounts.json"), b)
			fmt.Println("Anotado:", a.Name)
			return
		}
		fmt.Println("No conozco esa cuenta:", args[1])
		return
	}
	for _, a := range found {
		when := "nunca revisada"
		if at := done[a.ID]; at > 0 {
			when = "revisada el " + time.Unix(at, 0).Format("2006-01-02")
		}
		fmt.Printf("%-10s %s (%s)\n           mirar: %s\n           %s\n", a.ID, a.Name, when, a.Check, a.URL)
	}
	fmt.Println("\nCuando revises una: omarchy-secai accounts done <nombre>")
}

func open(e s.Env) {
	r := scan(e)
	fmt.Println(s.Text(r))
	in := bufio.NewReader(os.Stdin)
	for _, f := range r.Findings {
		if f.Path == "" || f.Accepted {
			continue
		}
		fmt.Printf("¿Cerrar permisos de %s? [s/N] ", f.Path)
		if line, _ := in.ReadString('\n'); strings.TrimSpace(strings.ToLower(line)) == "s" {
			msg, err := s.Tighten(r, f.Key)
			if err != nil {
				msg = err.Error()
			}
			fmt.Println(msg)
		}
	}
	for {
		fmt.Print("\nPregunta al agente (Enter para cerrar): ")
		q, err := in.ReadString('\n')
		if q = strings.TrimSpace(q); q == "" || err != nil {
			return
		}
		ask(r, q)
	}
}

func watch(e s.Env) {
	fresh := s.Fresh(scan(e))
	if len(fresh) == 0 {
		return
	}
	body := fmt.Sprintf("%d avisos nuevos. El primero: %s", len(fresh), fresh[0].Title)
	self, _ := os.Executable()
	// waiting for the click runs apart so the timer's service can finish
	_, _ = e.Run("systemd-run", "--user", "--collect", "--quiet", self, "notify", body)
}

func notify(body string) {
	out, err := exec.Command("notify-send", "-u", "normal", "-A", "open=Ver informe", "Ciberseguridad", body).Output()
	if err == nil && strings.TrimSpace(string(out)) == "open" {
		if exec.Command("omarchy-shell", "juansebas7ian.security", "open").Run() == nil {
			return
		}
		// no panel: the terminal view
		self, _ := os.Executable()
		cmd := exec.Command("uwsm-app", "--", "xdg-terminal-exec", self, "open")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		_ = cmd.Run()
	}
}

type account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Check    string `json:"check"`
	Reviewed int64  `json:"reviewed"`
	Due      bool   `json:"due"`
}

func emit(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

// window runs a command in Omarchy's floating terminal, detached.
func window(command string) error {
	cmd := exec.Command("uwsm-app", "--", "omarchy-launch-floating-terminal-with-presentation", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func fix(e s.Env, key string) (string, error) {
	r := scan(e)
	for _, f := range r.Findings {
		if f.Key != key || f.Action == nil {
			continue
		}
		switch f.Action.Kind {
		case "update":
			return "Se abrió la actualización en una terminal.", window("omarchy update")
		case "group":
			self, _ := os.Executable()
			return "Se abrió una terminal: escribe tu clave ahí.", window(quoted(self) + " run-root remove " + quoted(key))
		case "chrome":
			return "Copiado: pégalo en la barra de direcciones de Chrome.", exec.Command("wl-copy", "chrome://extensions").Run()
		}
	}
	return s.Fix(e, r, key)
}

func undo(e s.Env, key string) (string, error) {
	if s.Groups[key] != "" {
		self, _ := os.Executable()
		return "Se abrió una terminal: escribe tu clave ahí.", window(quoted(self) + " run-root add " + quoted(key))
	}
	return s.Undo(e, key)
}

// runRoot is what the terminal runs: the two fixed group commands, with sudo asking there.
func runRoot(e s.Env, op, key string) error {
	group := s.Groups[key]
	me, err := user.Current()
	if group == "" || err != nil || (op != "remove" && op != "add") {
		return errors.New("orden no válida")
	}
	flag, past := "-d", "quitado de"
	if op == "add" {
		flag, past = "-a", "devuelto a"
	}
	cmd := exec.Command("sudo", "gpasswd", flag, me.Username, group)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if op == "remove" {
		s.Record(s.Done{Key: key, Kind: "group", Label: "Removed from group " + group, At: e.Now().Unix()})
	} else {
		s.Forget(key)
	}
	fmt.Printf("\nUsuario %s el grupo %s. Cierra sesión para que surta efecto.\n", past, group)
	return nil
}

func report(msg string, err error) {
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println(msg)
}

// document is schema 1 of the interface (see contrib/omarchy/secai/INTERFACE.md).
func document(e s.Env, r s.Report) {
	done := e.Reviews()
	var list []account
	for _, a := range e.Detected() {
		at := done[a.ID]
		list = append(list, account{a.ID, a.Name, a.URL, a.Check, at, at == 0 || e.Now().Sub(time.Unix(at, 0)) > s.ReviewEvery})
	}
	t := e.Threats()
	choice := agentkit.Pick(context.Background(), agentkit.Load(), "security")
	emit(map[string]any{"schema": 1, "ok": true, "report": r, "accounts": list, "sources": t.Sources, "intelAt": t.At,
		"model": choice.Model.Name, "suggestions": s.Suggestions, "done": s.History()})
}

func refresh(e s.Env) {
	_, _ = e.Run(filepath.Join(e.Home, ".local/bin/omarchy-secwatch"), "update")
	_, _ = e.Run(filepath.Join(e.Home, ".local/bin/omarchy-secwatch"), "match")
}

func askJSON(r s.Report, q string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := s.Ask(ctx, r, q)
	if err != nil {
		emit(map[string]any{"ok": false, "error": "The local model did not answer: " + err.Error()})
		return
	}
	emit(map[string]any{"ok": true, "reply": out})
}

func main() {
	cmd := "scan"
	args := os.Args[1:]
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	e := env()
	switch {
	case cmd == "scan":
		fmt.Print(s.Text(scan(e)))
	case cmd == "open":
		open(e)
	case cmd == "json":
		if len(args) == 1 && args[0] == "--refresh" {
			refresh(e)
		}
		document(e, scan(e))
	case cmd == "refresh":
		refresh(e)
		fmt.Print(s.Text(scan(e)))
	case cmd == "ask" && len(args) == 2 && args[0] == "--json":
		askJSON(scan(e), args[1])
	case (cmd == "fix" || cmd == "tighten") && len(args) == 1:
		report(fix(e, args[0]))
	case cmd == "undo" && len(args) == 1:
		report(undo(e, args[0]))
	case cmd == "run-root" && len(args) == 2:
		if err := runRoot(e, args[0], args[1]); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
	case cmd == "ask" && len(args) > 0:
		ask(scan(e), strings.Join(args, " "))
	case cmd == "accounts":
		accounts(e, args)
	case (cmd == "accept" || cmd == "unaccept") && len(args) == 1:
		s.Accept(args[0], cmd == "accept")
		fmt.Println("Anotado.")
	case cmd == "watch":
		watch(e)
	case cmd == "notify" && len(args) == 1:
		notify(args[0])
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-secai scan|open|json|refresh|ask <q>|accounts [done|undo <id>]|accept|unaccept <key>|fix <key>|undo <key>|watch")
		os.Exit(2)
	}
}
