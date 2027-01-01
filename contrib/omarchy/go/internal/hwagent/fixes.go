package hwagent

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Guided fixes for the alerts of the Summary screen. A closed list: each one runs in a terminal, shows what is wrong
// and changes nothing until the user answers "y".
const (
	CmdFixServices = "omarchy-hw fix services"
	CmdFixPacnew   = "omarchy-hw fix pacnew"
)

var alertFixes = map[string]struct{ cmd, label string }{
	"hwcheck-UP06": {CmdFixServices, "Fix the failed service in a terminal (shows the log, asks before restarting)"},
	"hwcheck-CF02": {CmdFixPacnew, "Resolve the .pacnew file in a terminal (shows the differences, asks before removing it)"},
}

// LaunchFix opens the guided fix of one alert.
func (g *Agent) LaunchFix(alertID string) error {
	f, ok := alertFixes[alertID]
	if !ok {
		return errors.New("that alert has no guided fix")
	}
	if err := g.Env.Terminal(f.cmd); err != nil {
		return err
	}
	g.audit().Log("launched", f.cmd)
	return nil
}

// FixIO is what the guided fixes need from the terminal and the system.
type FixIO struct {
	In   io.Reader
	Out  io.Writer
	Show func(name string, args ...string) (string, int) // read-only: output and exit code
	Do   func(name string, args ...string) error         // changes something, attached to the terminal
}

func yes(r *bufio.Reader, w io.Writer, q string) bool {
	fmt.Fprintf(w, "%s [y/N] ", q)
	s, _ := r.ReadString('\n')
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "y" || s == "s"
}

// FixServices walks the failed user services: last log lines, then restart on "y".
func FixServices(x FixIO) {
	in := bufio.NewReader(x.In)
	out, code := x.Show("systemctl", "--user", "--failed", "--plain", "--no-legend", "--no-pager")
	if code != 0 {
		fmt.Fprintln(x.Out, "Could not list the failed services:", strings.TrimSpace(out))
		return
	}
	n := 0
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || !unitRe.MatchString(f[0]) {
			continue
		}
		u := f[0]
		n++
		log, _ := x.Show("journalctl", "--user", "-u", u, "-n", "15", "--no-pager")
		fmt.Fprintf(x.Out, "\n== %s failed. Last lines of its log:\n%s\n", u, log)
		if !yes(in, x.Out, "Try to start "+u+" again?") {
			continue
		}
		x.Do("systemctl", "--user", "reset-failed", u)
		if err := x.Do("systemctl", "--user", "restart", u); err != nil {
			fmt.Fprintln(x.Out, "It failed again: the cause is still there (see the log above).")
		} else {
			fmt.Fprintln(x.Out, "Started.")
		}
	}
	if n == 0 {
		fmt.Fprintln(x.Out, "No user service is failing now. A system service would need: systemctl --failed")
	}
}

// FindPacnew lists the *.pacnew / *.pacsave files under root (unreadable folders are skipped).
func FindPacnew(root string) []string {
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && (strings.HasSuffix(p, ".pacnew") || strings.HasSuffix(p, ".pacsave")) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// FixPacnew shows each difference and removes only the new copy, on "y". The file in use is never written.
func FixPacnew(x FixIO, files []string) {
	in := bufio.NewReader(x.In)
	if len(files) == 0 {
		fmt.Fprintln(x.Out, "There is no .pacnew or .pacsave file left in /etc.")
		return
	}
	for _, p := range files {
		cur := strings.TrimSuffix(strings.TrimSuffix(p, ".pacnew"), ".pacsave")
		diff, code := x.Show("diff", "-u", cur, p)
		fmt.Fprintf(x.Out, "\n== %s (in use)  vs  %s\n", cur, p)
		switch code {
		case 0:
			fmt.Fprintln(x.Out, "They are identical.")
		case 1:
			fmt.Fprintln(x.Out, "Lines with - are yours, lines with + are from the new package:\n"+diff)
		default:
			fmt.Fprintln(x.Out, "Could not compare them:", strings.TrimSpace(diff))
			continue
		}
		if !yes(in, x.Out, "Keep your file as it is and delete "+p+"? (asks for your password)") {
			fmt.Fprintln(x.Out, "Left as it was.")
			continue
		}
		if err := x.Do("sudo", "rm", "--", p); err != nil {
			fmt.Fprintln(x.Out, "Could not delete it:", err)
		} else {
			fmt.Fprintln(x.Out, "Deleted.")
		}
	}
}
