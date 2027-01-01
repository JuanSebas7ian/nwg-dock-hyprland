// omarchy-drivers: driver status for the Hardware widget, and the update
// actions it offers.
//
//	omarchy-drivers status [--force]  JSON for the Drivers tab
//	omarchy-drivers update [--yes]    (in a terminal) compatibility check, then omarchy update
//	omarchy-drivers check [--notify] [--quiet]  check now: updates, risk, reboot; remember and (once) notify
//	omarchy-drivers auto              JSON: automatic-check settings, last result and next check
//	omarchy-drivers auto set <key> <value>      autoCheck | notify | intervalHours | remindDays
//	omarchy-drivers firmware          (in a terminal) fwupdmgr update
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"omarchy/internal/compat"
	"omarchy/internal/updates"
	"os"
	"os/exec"
	"strings"
	"time"

	"omarchy/internal/drivers"
	"omarchy/internal/jsonout"
	"omarchy/internal/news"
)

func run(name string, args ...string) int {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	return 0
}

func ask(q string) bool {
	fmt.Print(q + " [s/N] ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "s" || line == "si" || line == "sí" || line == "y" || line == "yes"
}

// update: Arch does not support updating only some packages (a partial
// upgrade can leave the NVIDIA module built for the wrong kernel), so
// drivers are updated with the whole system, after the compatibility check.
func update(yes bool) int {
	fmt.Println("== 1/3 Compatibility check (omarchy-compat preflight): what this update would change for the drivers")
	{
		code := compat.Preflight(nil, false, func(s string) { fmt.Println(s) }, func(s string) { fmt.Println(s) })
		switch code {
		case 0:
			fmt.Println("   OK: nothing in this update breaks the drivers.")
		case 2:
			fmt.Println("   WARNING: the check says this update would break something (see above).")
			if yes {
				fmt.Println("   --yes never overrides a blocked check: nothing was changed.")
				return 2
			}
			if !ask("Update anyway?") {
				return 2
			}
		default:
			fmt.Println("   Warnings above (exit", code, ").")
		}
	}
	if !yes && !ask("== 2/3 Run `omarchy update` now (whole system, asks for your password)?") {
		return 1
	}
	args := []string{}
	if yes {
		fmt.Println("== 2/3 omarchy update -y (asks only for your password)")
		args = append(args, "-y")
	}
	if code := run("omarchy-update", args...); code != 0 {
		fmt.Println("omarchy update ended with", code)
		return code
	}
	fmt.Println("== 3/3 Checking drivers after the update (omarchy-hwcheck)")
	run("omarchy-hwcheck")
	_ = exec.Command("omarchy-drivers", "check", "--quiet").Run()
	fmt.Println("\nDone. If the kernel or NVIDIA changed, reboot to load them.")
	return 0
}

func main() {
	cmd := "status"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "status":
		force := len(os.Args) > 2 && os.Args[2] == "--force"
		jsonout.Print(drivers.Build(drivers.ReadEnv(force)))
	case "news":
		jsonout.Print(news.Get(has("--force")))
	case "update":
		code := update(len(os.Args) > 2 && os.Args[2] == "--yes")
		fmt.Print("\nEnter to close.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(code)
	case "firmware":
		code := run("fwupdmgr", "update")
		fmt.Print("\nEnter to close.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(code)
	case "check":
		os.Exit(check(has("--notify"), has("--quiet")))
	case "auto":
		os.Exit(auto(os.Args[2:]))
	default:
		fmt.Fprintln(os.Stderr, "usage: omarchy-drivers status [--force] | news [--force] | update [--yes] | firmware | check [--notify] [--quiet] | auto [set <key> <value> | mode <ask|safe>]")
		os.Exit(2)
	}
}

func has(flag string) bool {
	for _, a := range os.Args[2:] {
		if a == flag {
			return true
		}
	}
	return false
}

func bootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

// check: read the system, judge the pending update with the compatibility
// rules, remember the result and, if there is something new to say, say it once.
func check(notify, quiet bool) int {
	home, _ := os.UserHomeDir()
	cfgPath, statePath := updates.ConfigPath(home), updates.StatePath(home)
	cfg := updates.LoadConfig(cfgPath)
	prev := updates.LoadState(statePath)
	now := time.Now()

	e := drivers.ReadEnv(true)
	st := drivers.Build(e)
	cur := updates.FromEnv(st, e, now)
	cur.BootID = bootID()
	cur.Auto = updates.LoadAuto(updates.AutoStatusPath)
	if cur.Error == "" {
		cur.LastOKCheck = now.Unix()
		var lines []string
		var text strings.Builder
		for _, u := range e.Updates {
			fmt.Fprintf(&text, "%s %s -> %s\n", u.Name, u.Installed, u.Available)
		}
		t := text.String()
		code := compat.Preflight(&t, false, func(l string) {
			if strings.HasPrefix(l, "FAIL ") {
				lines = append(lines, l)
			}
		}, func(string) {})
		cur.Risk, cur.RiskLines = updates.RiskFromCode(code), lines
	} else {
		cur.LastOKCheck = prev.LastOKCheck
	}
	n, next := updates.Decide(prev, cur, cfg, now)
	if notify && cfg.Notify && n != nil {
		sendNotice(*n)
	} else if n != nil {
		next.NotifiedSig, next.NotifiedAt, next.NotifiedBoot = prev.NotifiedSig, prev.NotifiedAt, prev.NotifiedBoot
		next.AutoNotified = prev.AutoNotified
	}
	if err := updates.SaveState(statePath, next); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !quiet {
		jsonout.Print(next)
	}
	if cur.Error != "" {
		return 3
	}
	return 0
}

// sendNotice shows the notification. With an action it waits in a detached
// shell for the click so this process can finish.
func sendNotice(n updates.Notice) {
	urg := "normal"
	if n.Critical {
		urg = "critical"
	}
	if !n.Action {
		_ = exec.Command("notify-send", "-a", "Omarchy drivers", "-u", urg, "-i", "software-update-available", n.Title, n.Body).Run()
		return
	}
	script := `a=$(notify-send -a "Omarchy drivers" -u "$1" -i software-update-available -A update="Update now" -w "$2" "$3"); [ "$a" = update ] && exec omarchy-launch-floating-terminal-with-presentation "omarchy-drivers update"`
	cmd := exec.Command("setsid", "-f", "sh", "-c", script, "sh", urg, n.Title, n.Body)
	_ = cmd.Run()
}

// auto prints or changes the automatic-check settings.
func auto(args []string) int {
	home, _ := os.UserHomeDir()
	cfgPath, statePath := updates.ConfigPath(home), updates.StatePath(home)
	cfg := updates.LoadConfig(cfgPath)
	if len(args) > 0 && args[0] == "set" {
		if len(args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: omarchy-drivers auto set <autoCheck|notify|intervalHours|remindDays> <value>")
			return 2
		}
		c, err := updates.Set(cfg, args[1], args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := updates.SaveConfig(cfgPath, c); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		cfg = c
	}
	if len(args) > 0 && args[0] == "mode" {
		// ask (default): the update waits for your approval. safe: the root helper installs low-risk
		// packages by itself. Changing it needs root, so it goes through pkexec (Omarchy's polkit agent).
		if len(args) != 2 || (args[1] != "safe" && args[1] != "ask") {
			fmt.Fprintln(os.Stderr, "usage: omarchy-drivers auto mode <ask|safe>")
			return 2
		}
		if !updates.AutoInstalled() {
			fmt.Fprintln(os.Stderr, "automatic updates are not installed: sudo contrib/omarchy/autoupdate/install.sh")
			return 1
		}
		verb := "disable"
		if args[1] == "safe" {
			verb = "enable"
		}
		if out, err := exec.Command("pkexec", updates.AutoHelperPath, verb).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "could not change the mode: %v %s\n", err, strings.TrimSpace(string(out)))
			return 1
		}
	}
	st := updates.LoadState(statePath)
	next := int64(0)
	if cfg.AutoCheck {
		next = st.CheckedAt + int64(cfg.IntervalHours)*3600
	}
	autoUpdate := map[string]any{"installed": updates.AutoInstalled(), "status": updates.LoadAuto(updates.AutoStatusPath)}
	out, _ := json.Marshal(map[string]any{"config": cfg, "state": st, "nextCheckAt": next, "autoUpdate": autoUpdate})
	fmt.Println(string(out))
	return 0
}
