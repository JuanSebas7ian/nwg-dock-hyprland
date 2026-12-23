// omarchy-cloud: backend of the juansebas7ian.cloud bar widget. Prints JSON.
//
//	omarchy-cloud status                  Drive, iCloud, Google Photos and Dropbox in one object
//	omarchy-cloud gdrive status|mount|unmount|refresh|heal|reauth|reconnect
//	omarchy-cloud icloud status|ls [DIR]|keep PATH|mount|unmount|photos-mount|photos-unmount|refresh
//	omarchy-cloud models | model <name|default>   local models you can pick for the agent
//	omarchy-cloud ask <text> [--view v]            talk to the cloud agent (local model): reads at once, downloads and mounts wait for a click
//	omarchy-cloud inventory [--force]            what is stored by type of content, signs of trouble and of waste (read-only)
//	omarchy-cloud suggest [--view <screen>]  ready-made questions for a screen
//	omarchy-cloud ask-state | ask-apply <id|all> | ask-discard | ask-clear
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/cloud"
)

func newAgent() *cloud.Agent {
	cfg := agentkit.Load()
	return cloud.NewAgent(cfg.Widget("cloud"), cfg.Model, agentkit.StateDir("cloud"),
		strings.TrimSpace(agentkit.Brief("nube-archivos")+"\n\n"+agentkit.Brief("nube-inventario-seguridad")+"\n\n"+agentkit.Brief("nube-cuentas-diagnostico")+"\n\n"+agentkit.Brief("nube-busqueda-respuestas")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "cloud") })
}

// agentCmd handles the ask* and model commands; it returns false when cmd is not one of them.
func agentCmd(a []string) (int, bool) {
	if a[0] == "suggest" {
		// suggest [--view <hint>]: the ready-made questions for a screen (no model, no state, instant)
		if a[1] == "--view" {
			out(cloud.M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(cloud.Suggested, a[2])})
		} else {
			out(cloud.M{"ok": true, "all": cloud.Suggested})
		}
		return 0, true
	}
	limit := 30 * time.Second
	if a[0] == "inventory" {
		limit = 90 * time.Second
	}
	if a[0] == "doctor" {
		limit = 120 * time.Second
	}
	if a[0] == "ask" {
		limit = 170 * time.Second // up to three rounds with a local model that may have to load first
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "ask":
		if a[1] == "" {
			out(cloud.M{"ok": false, "error": "ask needs text"})
			return 2, true
		}
		view := ""
		if a[2] == "--view" {
			view = a[3]
		}
		out(newAgent().Ask(ctx, a[1], view))
	case "inventory":
		out(newAgent().Inventory(a[1] == "--force"))
	case "doctor":
		// doctor [--deep] [--fix] [--notify]: are all clouds signed in and working? --fix only restarts a stopped
		// service (never signs in), --notify tells the desktop once per problem.
		var deep, fix, notify bool
		for _, f := range a[1:] {
			deep, fix, notify = deep || f == "--deep", fix || f == "--fix", notify || f == "--notify"
		}
		out(newAgent().Doctor(deep, fix, notify))
	case "fix":
		// fix <drive|icloud|gphotos|dropbox> <restart|reconnect>: what the panel buttons run. Each one is checked again
		// against the current diagnosis before anything happens.
		if a[1] == "" || a[2] == "" {
			out(cloud.M{"ok": false, "error": "fix needs a service and restart|reconnect"})
			return 2, true
		}
		if err := newAgent().ApplyFix(a[1], a[2]); err != nil {
			out(cloud.M{"ok": false, "error": err.Error()})
			return 1, true
		}
		out(cloud.M{"ok": true})
	case "ask-state", "models":
		out(newAgent().State(ctx))
	case "model":
		if a[1] == "" {
			out(cloud.M{"ok": false, "error": "model needs a name or default"})
			return 2, true
		}
		if err := agentkit.SetWidgetModel(ctx, "cloud", a[1]); err != nil {
			out(cloud.M{"ok": false, "error": err.Error()})
			return 1, true
		}
		out(newAgent().State(ctx))
	case "ask-apply":
		if a[1] == "" {
			out(cloud.M{"ok": false, "error": "ask-apply needs an id or all"})
			return 2, true
		}
		done, err := newAgent().Apply(ctx, a[1])
		if err != nil {
			out(cloud.M{"ok": false, "error": err.Error(), "applied": done})
			return 1, true
		}
		out(cloud.M{"ok": true, "applied": done})
	case "ask-discard":
		newAgent().Discard()
		out(cloud.M{"ok": true})
	case "ask-clear":
		newAgent().Clear()
		out(cloud.M{"ok": true})
	default:
		return 0, false
	}
	return 0, true
}

func out(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func main() {
	a := append(os.Args[1:], "", "", "", "")
	if code, ok := agentCmd(a); ok {
		os.Exit(code)
	}
	switch a[0] {
	case "", "status":
		out(cloud.Status())
	case "gdrive":
		d := cloud.DefaultDrive()
		switch a[1] {
		case "", "status":
			out(d.Status())
		case "mount", "unmount":
			out(d.SetMounted(a[1] == "mount"))
		case "refresh":
			out(d.Refresh())
		case "heal":
			out(d.Heal())
		case "reauth":
			out(d.Reauth())
		case "reconnect":
			out(d.ReauthNow())
		default:
			out(cloud.M{"error": "usage: omarchy-cloud gdrive status|mount|unmount|refresh|heal|reauth|reconnect"})
			os.Exit(2)
		}
	case "icloud":
		c := cloud.DefaultICloud()
		var err error
		switch a[1] {
		case "", "status":
			out(c.Status())
		case "ls":
			out(c.Ls(a[2]))
		case "keep":
			if err = c.Keep(a[2]); err == nil {
				out(cloud.M{"ok": true})
			}
		case "mount", "unmount":
			out(cloud.Systemctl(map[bool]string{true: "start", false: "stop"}[a[1] == "mount"], c.Service))
		case "photos-mount", "photos-unmount":
			out(cloud.Systemctl(map[bool]string{true: "start", false: "stop"}[a[1] == "photos-mount"], c.PhotosService))
		case "refresh":
			if err = c.Refresh(); err == nil {
				out(cloud.M{"ok": true})
			}
		default:
			out(cloud.M{"error": "usage: omarchy-cloud icloud status|ls [DIR]|keep PATH|mount|unmount|photos-mount|photos-unmount|refresh"})
			os.Exit(2)
		}
		if err != nil {
			out(cloud.M{"ok": false, "error": err.Error()})
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-cloud status | gdrive ... | icloud ...")
		os.Exit(2)
	}
}
