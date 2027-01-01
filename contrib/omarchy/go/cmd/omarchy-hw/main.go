// omarchy-hw: backend of the Hardware widget's agent. Specs, security scan, driver and firmware tracking and
// validation, and an agent that answers questions and proposes (never silently performs) updates.
//
//	omarchy-hw suggest [--view <screen>]    ready-made questions for a screen
//	omarchy-hw specs                        the spec sheet (no serials, no MACs)
//	omarchy-hw security [--deep]            scan (read-only); findings are computed by code
//	omarchy-hw track [--force]              pending updates, firmware, BIOS, version changes, validation
//	omarchy-hw validate                     omarchy-hwcheck + compatibility preflight
//	omarchy-hw history                      recorded driver/firmware version changes
//	omarchy-hw watch [--notify]             scan + track + desktop notice for what is new (what the timer runs)
//	omarchy-hw autopilot [--notify]         scan + track, FIX small reversible things, prepare one-click suggestions (what the timer runs)
//	omarchy-hw autopilot-state | autopilot undo | autopilot set fix on|off | autopilot-dismiss <id> | ask-apply <pN>
//	omarchy-hw accept|unaccept <key>        accept a known risk / stop accepting it
//	omarchy-hw trust <vid:pid>              recognise a USB device that is connected now
//	omarchy-hw launch drivers|firmware      what the update buttons run: re-checks everything, then opens the OFFICIAL
//	                                        update in a terminal (the password is typed there, never here)
//	omarchy-hw ask "<text>" [--view <screen>]
//	omarchy-hw ask-state | ask-apply <id|all> | ask-discard | ask-clear | models | model <name|default>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/hwagent"
)

type M = map[string]any

func newAgent() *hwagent.Agent {
	cfg := agentkit.Load()
	return hwagent.NewAgent(cfg.Widget("hardware"), cfg.Model, agentkit.StateDir("hardware"),
		strings.TrimSpace(agentkit.Brief("hardware-firmware-seguridad")),
		func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "hardware") })
}

func out(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func main() {
	a := append(os.Args[1:], "", "", "", "")
	limit := 40 * time.Second
	switch a[0] {
	case "ask":
		limit = 170 * time.Second
	case "track", "validate", "watch", "security", "autopilot":
		limit = 240 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	switch a[0] {
	case "suggest":
		if a[1] == "--view" {
			out(M{"ok": true, "view": a[2], "suggestions": agentkit.Suggestions(hwagent.Suggested, a[2])})
		} else {
			out(M{"ok": true, "all": hwagent.Suggested})
		}
	case "specs":
		out(hwagent.ReadSpecs(hwagent.RealEnv()))
	case "security":
		out(newAgent().Security(a[1] == "--deep"))
	case "track":
		out(newAgent().Trk.Run(a[1] == "--force"))
	case "validate":
		out(newAgent().Trk.Validate())
	case "history":
		out(M{"ok": true, "history": newAgent().Trk.History(30)})
	case "watch":
		var n hwagent.Notifier
		if a[1] == "--notify" {
			n = hwagent.RealNotify
		}
		out(newAgent().Watch(n))
	case "accept", "unaccept":
		if a[1] == "" {
			out(M{"ok": false, "error": a[0] + " needs a finding key"})
			os.Exit(2)
		}
		if err := hwagent.SetAccepted(a[1], a[0] == "accept"); err != nil {
			out(M{"ok": false, "error": err.Error()})
			os.Exit(1)
		}
		out(M{"ok": true})
	case "autopilot":
		ag := newAgent()
		switch a[1] {
		case "undo":
			back, err := ag.Undo()
			if err != nil {
				out(M{"ok": false, "error": err.Error()})
				os.Exit(1)
			}
			out(M{"ok": true, "restored": back})
		case "set":
			if a[2] != "fix" || (a[3] != "on" && a[3] != "off") {
				out(M{"ok": false, "error": "usage: autopilot set fix on|off"})
				os.Exit(2)
			}
			if err := hwagent.SetAutopilotFix(a[3] == "on"); err != nil {
				out(M{"ok": false, "error": err.Error()})
				os.Exit(1)
			}
			out(ag.AutopilotState())
		default:
			var n hwagent.Notifier
			if a[1] == "--notify" {
				n = hwagent.RealNotify
			}
			out(ag.Autopilot(n))
		}
	case "autopilot-state":
		out(newAgent().AutopilotState())
	case "autopilot-dismiss":
		if err := newAgent().Dismiss(a[1]); err != nil {
			out(M{"ok": false, "error": err.Error()})
			os.Exit(1)
		}
		out(M{"ok": true})
	case "trust":
		if err := newAgent().Sec.TrustUSB(a[1]); err != nil {
			out(M{"ok": false, "error": err.Error()})
			os.Exit(1)
		}
		out(M{"ok": true})
	case "fix":
		switch a[1] {
		case "services":
			hwagent.FixServices(hwagent.TerminalIO())
		case "pacnew":
			hwagent.FixPacnew(hwagent.TerminalIO(), hwagent.FindPacnew("/etc"))
		default:
			out(M{"ok": false, "error": "fix needs services or pacnew"})
			os.Exit(2)
		}
	case "launch":
		var err error
		switch a[1] {
		case "drivers":
			err = newAgent().LaunchDrivers()
		case "firmware":
			err = newAgent().LaunchFirmware()
		default:
			err = newAgent().LaunchFix(a[1])
		}
		if err != nil {
			out(M{"ok": false, "error": err.Error()})
			os.Exit(1)
		}
		out(M{"ok": true})
	case "ask":
		if a[1] == "" {
			out(M{"ok": false, "error": "ask needs text"})
			os.Exit(2)
		}
		view, alerts := "", ""
		for i := 2; i+1 < len(a); i += 2 {
			switch a[i] {
			case "--view":
				view = a[i+1]
			case "--alerts":
				alerts = a[i+1]
			}
		}
		ag := newAgent()
		ag.Alerts = hwagent.ParseAlerts(alerts)
		out(ag.Ask(ctx, a[1], view))
	case "ask-state", "models":
		out(newAgent().State(ctx))
	case "model":
		if a[1] == "" {
			out(M{"ok": false, "error": "model needs a name or default"})
			os.Exit(2)
		}
		if err := agentkit.SetWidgetModel(ctx, "hardware", a[1]); err != nil {
			out(M{"ok": false, "error": err.Error()})
			os.Exit(1)
		}
		out(newAgent().State(ctx))
	case "ask-apply":
		if a[1] == "" {
			out(M{"ok": false, "error": "ask-apply needs an id or all"})
			os.Exit(2)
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
		fmt.Fprintln(os.Stderr, "usage: omarchy-hw autopilot|autopilot-state|autopilot-dismiss|suggest|specs|security|track|validate|history|watch|accept|unaccept|trust|launch|fix|ask|ask-state|ask-apply|ask-discard|ask-clear|models|model")
		os.Exit(2)
	}
}
