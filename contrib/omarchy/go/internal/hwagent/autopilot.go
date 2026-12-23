package hwagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/hw"
)

// The autopilot is the proactive part of the Hardware agent. On a timer it scans, tracks and validates; it FIXES by
// itself only what is small, reversible and needs no root; and for everything else it prepares a one-click suggestion
// and tells you once. Nothing here uses the model: what is fixed and what is suggested is decided by code.
//
// What it may fix on its own (both logged, budgeted, and switched off together with `autopilot set fix off`):
//   - a credentials file or ~/.ssh that others can read: remove group/other permission bits (the old mode is recorded;
//     `autopilot undo` puts it back). Never follows links, never touches contents.
//   - a failed USER service: restart it (not mounts, sign-in or sync helpers, which have their own logic), once per unit
//     per 6 hours and a few times a day.
//
// What it only suggests (click to apply, same re-checks as the agent): the driver update, the firmware update, trusting
// a new USB device. What it never does: anything with root, the BIOS, packages, kernel parameters, firewall, services
// other than restarting one failed user service.
const (
	fixesPerDay     = 20
	restartsPerDay  = 4
	restartGap      = 6 * time.Hour
	suggestionTTL   = 24 * time.Hour
	dismissFor      = 7 * 24 * time.Hour
	updateNagAfter  = 7 * 24 * time.Hour  // a security update waiting this long becomes a suggestion
	anyUpdateNagAge = 14 * 24 * time.Hour // so does any update
)

// restartDeny: services the autopilot never restarts (mounts, sign-ins, syncs and guards have their own logic, and
// bouncing them can lose a login or a transfer).
var restartDeny = regexp.MustCompile(`(?i)mount|rclone|reauth|heal|gphotos|backup|restic|spotify|pad-keepalive|freeze-guard|memguard|session|iphone|llama|ollama|decider|asistente`)

type FixRecord struct {
	Kind   string `json:"kind"` // perms | restart
	Target string `json:"target"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	At     int64  `json:"at"`
	Undone bool   `json:"undone,omitempty"`
}

type Suggestion struct {
	ID     string `json:"id"`
	Action Action `json:"action"`
	Reason string `json:"reason"`
	Until  int64  `json:"until"`
}

type AutopilotState struct {
	At        int64        `json:"at"`
	FixOn     bool         `json:"fixOn"`
	Verdict   string       `json:"verdict"`
	Fixed     []FixRecord  `json:"fixed"` // this run
	Recent    []FixRecord  `json:"recent"`
	Suggested []Suggestion `json:"suggested"`
	Notified  []string     `json:"notified"`
}

// ---- switch (config the user can read: ~/.config/omarchy-hardware/config.json)

func AutopilotFixOn() bool {
	var c struct {
		Fix *bool `json:"autopilotFix"`
	}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c.Fix == nil || *c.Fix
}

func SetAutopilotFix(on bool) error {
	m := map[string]any{}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	m["autopilotFix"] = on
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = os.MkdirAll(filepath.Dir(configPath()), 0o755)
	agentkit.WriteFile(configPath(), b)
	return nil
}

// ---- state files

func (g *Agent) apPath(n string) string { return filepath.Join(g.Dir, n) }

func (g *Agent) readJSON(n string, v any) bool {
	b, err := os.ReadFile(g.apPath(n))
	return err == nil && json.Unmarshal(b, v) == nil
}

func (g *Agent) writeJSON(n string, v any) {
	b, _ := json.Marshal(v)
	agentkit.WriteFile(g.apPath(n), b)
}

func (g *Agent) logFix(r FixRecord) {
	f, err := os.OpenFile(g.apPath("fixes.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(r)
	f.Write(append(b, '\n'))
	g.audit().Log("autopilot-fix", r.Kind+" "+r.Target)
}

func (g *Agent) recentFixes(n int) []FixRecord {
	b, err := os.ReadFile(g.apPath("fixes.jsonl"))
	out := []FixRecord{}
	if err != nil {
		return out
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r FixRecord
		if json.Unmarshal([]byte(l), &r) == nil && r.Kind != "" {
			out = append(out, r)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

func (g *Agent) rewriteFixes(all []FixRecord) {
	var b strings.Builder
	for _, r := range all {
		x, _ := json.Marshal(r)
		b.Write(x)
		b.WriteByte('\n')
	}
	agentkit.WriteFile(g.apPath("fixes.jsonl"), []byte(b.String()))
}

// ---- fixes

func (g *Agent) fixPerms() []FixRecord {
	e := g.Env
	var done []FixRecord
	targets := []string{filepath.Join(e.Home, ".ssh")}
	for _, rel := range credFiles {
		m, _ := filepath.Glob(filepath.Join(e.Home, rel))
		targets = append(targets, m...)
	}
	for _, p := range targets {
		if g.budget("fixes", fixesPerDay).Left() <= 0 {
			break
		}
		st, err := e.Lstat(p) // Lstat: a link is never followed or changed
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !st.Mode().IsRegular() && !st.IsDir() {
			continue
		}
		if !st.IsDir() && !strings.HasPrefix(p, e.Home+"/") || st.IsDir() && p != filepath.Join(e.Home, ".ssh") {
			continue
		}
		mode := st.Mode().Perm()
		if mode&0o077 == 0 {
			continue
		}
		to := mode &^ 0o077
		if err := e.Chmod(p, to); err != nil {
			continue
		}
		g.budget("fixes", fixesPerDay).Charge(1)
		r := FixRecord{Kind: "perms", Target: "~/" + strings.TrimPrefix(p, e.Home+"/"), From: fmt.Sprintf("%o", mode), To: fmt.Sprintf("%o", to), At: g.now().Unix()}
		g.logFix(r)
		done = append(done, r)
	}
	return done
}

func (g *Agent) restartFailed(rep SecReport) []FixRecord {
	var done []FixRecord
	last := map[string]int64{}
	g.readJSON("restarts.json", &last)
	for _, f := range rep.Findings {
		if !strings.HasPrefix(f.Key, "failed-user-") || f.Accepted {
			continue
		}
		unit := strings.TrimPrefix(f.Key, "failed-user-")
		if !unitRe.MatchString(unit) || restartDeny.MatchString(unit) {
			continue
		}
		if t, ok := last[unit]; ok && g.now().Sub(time.Unix(t, 0)) < restartGap {
			continue
		}
		if g.budget("restarts", restartsPerDay).Left() <= 0 {
			break
		}
		g.budget("restarts", restartsPerDay).Charge(1)
		last[unit] = g.now().Unix()
		if _, code := g.Env.Fix("systemctl", "--user", "restart", unit); code != 0 {
			continue
		}
		r := FixRecord{Kind: "restart", Target: unit, At: g.now().Unix()}
		g.logFix(r)
		done = append(done, r)
	}
	g.writeJSON("restarts.json", last)
	return done
}

// ---- suggestions

func (g *Agent) dismissed() map[string]int64 {
	m := map[string]int64{}
	g.readJSON("dismissed.json", &m)
	return m
}

func (g *Agent) suggest(rep SecReport, tr Tracking) []Suggestion {
	now := g.now()
	dis := g.dismissed()
	var out []Suggestion
	add := func(key string, a Action, reason string) {
		if t, ok := dis[key]; ok && now.Sub(time.Unix(t, 0)) < dismissFor {
			return
		}
		out = append(out, Suggestion{ID: fmt.Sprintf("p%d", len(out)+1), Action: a, Reason: agentkit.Clean(reason, 200), Until: now.Add(suggestionTTL).Unix()})
	}
	if len(tr.Pending) > 0 {
		oldSec, oldAny := 0, 0
		for _, p := range tr.Pending {
			age := now.Sub(time.Unix(p.Since, 0))
			if sensitiveRe.MatchString(p.Name) && age >= updateNagAfter {
				oldSec++
			}
			if age >= anyUpdateNagAge {
				oldAny++
			}
		}
		if oldSec+oldAny > 0 {
			v := g.Trk.Validate()
			if (v.Compat == "ok" || v.Compat == "warn") && v.Fail == 0 {
				a, why := g.resolve(modelAction{Type: "update_drivers"})
				if why == "" {
					add("update_drivers", a, fmt.Sprintf("%d updates waiting, %d of them security-related for a week or more; compatibility check: %s", len(tr.Pending), oldSec, v.Compat))
				}
			}
		}
	}
	for _, u := range tr.Firmware {
		if u.Verified && !u.System {
			a, why := g.resolve(modelAction{Type: "update_firmware"})
			if why == "" {
				add("update_firmware", a, "firmware for "+u.Device+" "+u.From+" → "+u.Version+" (LVFS verified)")
			}
			break
		}
	}
	for _, f := range rep.Findings {
		if strings.HasPrefix(f.Key, "usb-new:") && !f.Accepted {
			add(f.Key, Action{Type: "trust_usb", Key: f.Key, Label: "Trust this USB device: " + f.Evidence}, "a USB device that was not there before: "+f.Evidence)
		}
	}
	for i := range out {
		out[i].ID = fmt.Sprintf("p%d", i+1)
	}
	return out
}

func (g *Agent) loadSuggested() []Suggestion {
	var all []Suggestion
	g.readJSON("suggested.json", &all)
	var live []Suggestion
	for _, s := range all {
		if s.Until > g.now().Unix() {
			live = append(live, s)
		}
	}
	return live
}

// ---- the run

type APResult struct {
	OK        bool         `json:"ok"`
	Verdict   string       `json:"verdict"`
	Fixed     []FixRecord  `json:"fixed"`
	Suggested []Suggestion `json:"suggested"`
	Notified  []string     `json:"notified"`
}

// Autopilot runs one pass. notify may be nil (then it only records).
func (g *Agent) Autopilot(notify Notifier) APResult {
	w := g.Watch(notify) // scan + tracking + notices for serious findings (does not change anything)
	res := APResult{OK: true, Verdict: w.Verdict, Fixed: []FixRecord{}, Suggested: []Suggestion{}, Notified: w.Notified}
	rep, _ := g.loadReport()
	if AutopilotFixOn() {
		res.Fixed = append(res.Fixed, g.fixPerms()...)
		res.Fixed = append(res.Fixed, g.restartFailed(rep)...)
		if len(res.Fixed) > 0 { // show the new state, and let the notices below describe what is left
			rep = g.Security(false)
			res.Verdict = rep.Verdict
		}
	}
	tr, _ := g.Trk.Load()
	sug := g.suggest(rep, tr)
	if sug == nil {
		sug = []Suggestion{}
	}
	g.writeJSON("suggested.json", sug)
	res.Suggested = sug

	seen := map[string]int64{}
	g.readJSON("notified-ap.json", &seen)
	tell := func(key, level, title, body string) {
		if last, ok := seen[key]; ok && g.now().Sub(time.Unix(last, 0)) < renotify {
			return
		}
		seen[key] = g.now().Unix()
		res.Notified = append(res.Notified, title)
		if notify != nil {
			notify(level, title, body)
		}
	}
	if len(res.Fixed) > 0 {
		var parts []string
		for _, f := range res.Fixed {
			parts = append(parts, map[string]string{"perms": "tightened ", "restart": "restarted "}[f.Kind]+f.Target)
		}
		tell(fmt.Sprintf("fixed:%d", g.now().Unix()/3600), "normal", "Hardware autopilot fixed "+fmt.Sprint(len(res.Fixed))+" thing(s)", strings.Join(first(parts, 4), "; ")+". Undo: omarchy-hw autopilot undo")
	}
	for _, s := range sug {
		tell("sug:"+s.Action.Type+":"+s.Action.Key, "normal", "Suggestion: "+s.Action.Label, s.Reason+". Open Hardware › Security to apply it with one click.")
	}
	for k, at := range seen {
		if g.now().Sub(time.Unix(at, 0)) > 30*24*time.Hour {
			delete(seen, k)
		}
	}
	g.writeJSON("notified-ap.json", seen)
	g.writeJSON("autopilot.json", AutopilotState{At: g.now().Unix(), FixOn: AutopilotFixOn(), Verdict: res.Verdict, Fixed: res.Fixed, Suggested: sug, Notified: res.Notified})
	return res
}

func (g *Agent) AutopilotState() AutopilotState {
	var st AutopilotState
	g.readJSON("autopilot.json", &st)
	st.FixOn = AutopilotFixOn()
	st.Suggested = g.loadSuggested()
	if st.Suggested == nil {
		st.Suggested = []Suggestion{}
	}
	st.Recent = g.recentFixes(10)
	if st.Fixed == nil {
		st.Fixed = []FixRecord{}
	}
	if st.Notified == nil {
		st.Notified = []string{}
	}
	return st
}

// Undo puts back the permission modes the autopilot lowered (restarts cannot be undone).
func (g *Agent) Undo() ([]string, error) {
	all := g.recentFixes(1000)
	var back []string
	for i := range all {
		r := &all[i]
		if r.Kind != "perms" || r.Undone || !strings.HasPrefix(r.Target, "~/") {
			continue
		}
		p := filepath.Join(g.Env.Home, strings.TrimPrefix(r.Target, "~/"))
		var m uint32
		if _, err := fmt.Sscanf(r.From, "%o", &m); err != nil {
			continue
		}
		if st, err := g.Env.Lstat(p); err != nil || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if g.Env.Chmod(p, os.FileMode(m)) == nil {
			r.Undone = true
			back = append(back, r.Target)
			g.audit().Log("autopilot-undo", r.Target)
		}
	}
	if len(back) == 0 {
		return nil, errors.New("there is nothing to undo (restarts cannot be undone)")
	}
	g.rewriteFixes(all)
	return back, nil
}

// ApplySuggested is the click on one suggestion: the same checks as applying an agent proposal run again right now.
func (g *Agent) ApplySuggested(ctx context.Context, id string) (string, error) {
	live := g.loadSuggested()
	var left []Suggestion
	var hit *Suggestion
	for i := range live {
		if live[i].ID == id {
			hit = &live[i]
		} else {
			left = append(left, live[i])
		}
	}
	if hit == nil {
		return "", fmt.Errorf("no suggestion %q (they expire after 24 hours)", agentkit.Clean(id, 20))
	}
	if err := g.Exec(ctx, hit.Action); err != nil {
		g.audit().Log("failed", hit.Action.Label+": "+err.Error())
		return "", err
	}
	g.audit().Log("applied-by-click", hit.Action.Label)
	g.writeJSON("suggested.json", left)
	return hit.Action.Label, nil
}

// Dismiss hides a suggestion for a week.
func (g *Agent) Dismiss(id string) error {
	live := g.loadSuggested()
	var left []Suggestion
	found := false
	d := g.dismissed()
	for _, s := range live {
		if s.ID == id {
			found = true
			key := s.Action.Type
			if s.Action.Key != "" {
				key = s.Action.Key
			}
			d[key] = g.now().Unix()
			continue
		}
		left = append(left, s)
	}
	if !found {
		return fmt.Errorf("no suggestion %q", agentkit.Clean(id, 20))
	}
	g.writeJSON("dismissed.json", d)
	g.writeJSON("suggested.json", left)
	return nil
}

var _ = hw.M{}

// Text is what the model is told about the autopilot (so it can answer "what did you fix?").
func (s AutopilotState) Text(now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PILOTO AUTOMÁTICO (arreglos automáticos %s):\n", map[bool]string{true: "activados", false: "apagados"}[s.FixOn])
	if len(s.Recent) == 0 {
		b.WriteString("  Aún no ha arreglado nada.\n")
	}
	for _, f := range s.Recent {
		fmt.Fprintf(&b, "  %s: %s %s%s%s\n", time.Unix(f.At, 0).Format("2006-01-02 15:04"), map[string]string{"perms": "bajó permisos de", "restart": "reinició"}[f.Kind], f.Target,
			map[bool]string{true: fmt.Sprintf(" (%s → %s)", f.From, f.To), false: ""}[f.From != ""], map[bool]string{true: " [deshecho]", false: ""}[f.Undone])
	}
	for _, x := range s.Suggested {
		fmt.Fprintf(&b, "  Sugerencia pendiente de clic: %s — %s\n", x.Action.Label, x.Reason)
	}
	return b.String()
}

// AutoFixable says whether the autopilot is able to fix a finding by itself: only a credentials file that others can
// read, and a failed user service that is not on the deny list. Everything else needs root, the BIOS or a decision.
func AutoFixable(key string) bool {
	if strings.HasPrefix(key, "perm-") {
		return true
	}
	if u := strings.TrimPrefix(key, "failed-user-"); u != key {
		return unitRe.MatchString(u) && !restartDeny.MatchString(u)
	}
	return false
}
