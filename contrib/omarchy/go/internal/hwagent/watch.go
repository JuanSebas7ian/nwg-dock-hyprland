package hwagent

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

// Notifier tells the desktop; replaceable in tests.
type Notifier func(level, title, body string)

func RealNotify(level, title, body string) {
	u := "normal"
	if level == "critical" {
		u = "critical"
	}
	_ = exec.Command("notify-send", "-a", "Omarchy hardware", "-u", u, "-i", "security-medium", title, body).Run()
}

type WatchResult struct {
	OK       bool     `json:"ok"`
	Verdict  string   `json:"verdict"`
	Findings int      `json:"findings"`
	Pending  int      `json:"pending"`
	Notified []string `json:"notified"`
	Changes  []Change `json:"changes"`
}

const renotify = 3 * 24 * time.Hour // a problem that stays is mentioned again after three days

// Watch is what the timer runs: one security scan, one tracking pass (a driver, kernel, firmware or microcode that
// changed is validated on the spot), and a desktop notice for what is NEW since the last one: high or critical
// findings, a security update that has waited a week, a validation that failed after a change. It changes nothing.
func (g *Agent) Watch(notify Notifier) WatchResult {
	rep := g.Security(false)
	tr := g.Trk.Run(false)
	res := WatchResult{OK: true, Verdict: rep.Verdict, Findings: len(rep.Findings), Pending: len(tr.Pending), Notified: []string{}, Changes: tr.Changes}
	if res.Changes == nil {
		res.Changes = []Change{}
	}
	seen := map[string]int64{}
	p := filepath.Join(g.Dir, "notified.json")
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &seen)
	}
	now := g.now()
	tell := func(key, level, title, body string) {
		if last, ok := seen[key]; ok && now.Sub(time.Unix(last, 0)) < renotify {
			return
		}
		seen[key] = now.Unix()
		res.Notified = append(res.Notified, title)
		if notify != nil {
			notify(level, title, body)
		}
	}
	for _, f := range rep.Findings {
		if f.Accepted || (f.Level != "critical" && f.Level != "high") {
			continue
		}
		tell("sec:"+f.Key, map[bool]string{true: "critical", false: "normal"}[f.Level == "critical"], "Security: "+f.Title, agentkit.Clean(f.Evidence+" — "+f.Fix, 200))
	}
	for _, f := range rep.Findings {
		if !f.Accepted && strings.HasPrefix(f.Key, "usb-new:") && f.Level == "medium" {
			tell("sec:"+f.Key, "normal", "New input device on USB", agentkit.Clean(f.Evidence, 120))
		}
	}
	for _, x := range tr.Pending {
		if x.Risky || !sensitiveRe.MatchString(x.Name) {
			if !sensitiveRe.MatchString(x.Name) {
				continue
			}
		}
		if days := int(now.Sub(time.Unix(x.Since, 0)).Hours() / 24); days >= 7 {
			tell("upd:"+x.Name+" "+x.To, "normal", fmt.Sprintf("%s has been waiting %d days", x.Name, days), x.From+" → "+x.To+". Ask the Hardware agent to open the update.")
		}
	}
	if v := tr.Validation; v != nil && len(tr.Changes) > 0 && (v.Fail > 0 || v.Warn > 0) {
		tell(fmt.Sprintf("val:%d", v.At), map[bool]string{true: "critical", false: "normal"}[v.Fail > 0], "Drivers changed and validation found problems", strings.Join(first(v.Items, 3), "; "))
	}
	for k, at := range seen { // forget old keys
		if now.Sub(time.Unix(at, 0)) > 30*24*time.Hour {
			delete(seen, k)
		}
	}
	b, _ := json.Marshal(seen)
	agentkit.WriteFile(p, b)
	return res
}
