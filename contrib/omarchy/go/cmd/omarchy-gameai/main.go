// omarchy-gameai: backend of the Game mode widget's agent. It measures game mode while it is on (sessions: time, load,
// temperatures), explains whether it works, keeps the statistics of the games played and proposes three changes only
// (game on, game off, resume frozen jobs) that a click applies.
//
//	omarchy-gameai watch                      measure the sessions while game mode is on (started by omarchy-game; exits by itself)
//	omarchy-gameai ui                         state, statistics and what the code notices (for the panel)
//	omarchy-gameai insights                   only what the code notices
//	omarchy-gameai suggest [--view <screen>]  ready-made questions for a screen
//	omarchy-gameai insight-apply <key>        the click on an insight's suggested change (validated again)
//	omarchy-gameai ask "<text>" [--view <screen>]
//	omarchy-gameai ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/gameagent"
)

type M = map[string]any

func newAgent() *gameagent.Agent {
	cfg := agentkit.Load()
	return gameagent.NewAgent(cfg.Widget("game"), cfg.Model, agentkit.StateDir("game"),
		strings.TrimSpace(agentkit.Brief("modo-juego")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "game") })
}

func out(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func fail(msg string, code int) {
	out(M{"ok": false, "error": msg})
	os.Exit(code)
}

// watch runs once at a time (a lock file) and stops when game mode is off.
func watch() {
	dir := agentkit.StateDir("game")
	lock, err := os.OpenFile(filepath.Join(dir, "watch.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return // another watcher is already measuring
	}
	defer lock.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	var cpu gameagent.CPUSampler
	cpu.Busy()
	gameagent.Watch(ctx, gameagent.RealEnv(), gameagent.Store{Dir: dir}, 10*time.Second, cpu.Busy, func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	})
}

func main() {
	a := append(os.Args[1:], "", "", "", "")
	limit := 30 * time.Second
	switch a[0] {
	case "ask":
		limit = 200 * time.Second
	case "ask-apply", "insight-apply":
		limit = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "watch":
		watch()
	case "suggest":
		if a[1] == "--view" {
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(gameagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": gameagent.Suggested})
		}
	case "ui":
		ag := newAgent()
		s := ag.Take()
		out(M{"ok": true, "state": s.State, "playing": nz(s.Clients), "pressure": s.Pressure, "uploadKBps": s.UpKBps,
			"games": nz(s.Games), "sessions": nz(lastSessions(s.Sessions, 12)), "current": s.Current, "fps": nz(s.FPS),
			"insights": gameagent.Insights(s), "now": s.Now.Unix()})
	case "insights":
		out(M{"ok": true, "insights": gameagent.Insights(newAgent().Take())})
	case "insight-apply":
		if a[1] == "" {
			fail("insight-apply needs a key", 2)
		}
		l, err := newAgent().ApplyInsight(a[1])
		if err != nil {
			fail(err.Error(), 1)
		}
		out(M{"ok": true, "applied": []string{l}})
	case "ask":
		if a[1] == "" {
			fail("ask needs text", 2)
		}
		view := ""
		for i := 2; i+1 < len(a); i += 2 {
			if a[i] == "--view" {
				view = a[i+1]
			}
		}
		out(newAgent().Ask(ctx, a[1], view))
	case "ask-state", "models":
		out(newAgent().State(ctx))
	case "model":
		if a[1] == "" {
			fail("model needs a name or default", 2)
		}
		if err := agentkit.SetWidgetModel(ctx, "game", a[1]); err != nil {
			fail(err.Error(), 1)
		}
		out(newAgent().State(ctx))
	case "ask-apply":
		if a[1] == "" {
			fail("ask-apply needs an id or all", 2)
		}
		done, err := newAgent().Apply(ctx, a[1])
		if err != nil {
			out(M{"ok": false, "error": err.Error(), "applied": done})
			os.Exit(1)
		}
		out(M{"ok": true, "applied": done})
	case "ask-discard":
		newAgent().Discard()
		out(M{"ok": true})
	case "ask-clear":
		newAgent().Clear()
		out(M{"ok": true})
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-gameai watch|ui|suggest|insights|insight-apply|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}

// nz makes a nil slice print as [] (never null).
func nz[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// lastSessions are the newest n, newest first.
func lastSessions(s []gameagent.Session, n int) []gameagent.Session {
	var o []gameagent.Session
	for i := len(s) - 1; i >= 0 && len(o) < n; i-- {
		o = append(o, s[i])
	}
	return o
}
