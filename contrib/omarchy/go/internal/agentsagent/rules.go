package agentsagent

import (
	"fmt"
	"strings"
	"time"
)

const (
	warnAt  = 0.80 // a quota meter this full deserves a mention
	fullAt  = 0.95 // no room left: never propose it as the default
	paceGap = 0.15 // this far ahead of an even pace is worth saying
)

// Action is a validated step. Type: default | refresh.
type Action struct {
	Type  string `json:"type"`
	Name  string `json:"name,omitempty"` // for default: the omarchy-default-agent name
	Label string `json:"label"`
}

// CheckDefault says whether an agent may be proposed as the default right now, from the records alone.
func (s Snapshot) CheckDefault(name string) error {
	if !IsAgent(name) {
		return fmt.Errorf("«%s» is not an agent that can be the default", clean(name, 30))
	}
	if name == s.Default {
		return fmt.Errorf("%s is already the default agent", name)
	}
	p, ok := s.ByAgent(name)
	if !ok {
		return fmt.Errorf("%s has no usage record, so I cannot tell if it is ready", name)
	}
	if !p.Ready {
		return fmt.Errorf("%s is not ready: sign in or set it up first", p.Name)
	}
	if pk := p.Peak(); pk >= fullAt {
		return fmt.Errorf("%s has no room left (%.0f%% used)", p.Name, pk*100)
	}
	return nil
}

// CheckRefresh: the records are refreshed at most once every two minutes and 12 times a day (the budget is in the agent).
func CheckRefresh(last, now time.Time) error {
	if !last.IsZero() && now.Sub(last) < 2*time.Minute {
		return fmt.Errorf("the records were refreshed %s ago", dur(now.Sub(last)))
	}
	return nil
}

// candidate is the agent worth proposing as the default: ready, with room, and the one used most. «not» is excluded.
func (s Snapshot) candidate(not string) (Provider, bool) {
	var best Provider
	found := false
	for _, p := range s.Providers {
		n := AgentName(p.ID)
		if n == not || !IsAgent(n) || !p.Ready || p.Peak() >= warnAt || p.LimitsStale && !p.NoQuota {
			continue
		}
		if !found || p.TotalPrompts > best.TotalPrompts {
			best, found = p, true
		}
	}
	return best, found
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

// Insight is something the code noticed, with a one-click change when there is a safe one.
type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // info | warn | crit
	Title  string  `json:"title"`
	Action *Action `json:"action,omitempty"`
}

// Insights are computed from the records: the model explains them but cannot add or remove one.
func Insights(s Snapshot) []Insight {
	out := []Insight{}
	for _, p := range s.Providers {
		if p.NoQuota {
			continue
		}
		if !p.Ready {
			if p.TotalPrompts > 0 || p.ActiveDays > 0 {
				out = append(out, Insight{Key: "signin-" + p.ID, Level: "warn", Title: p.Name + " needs to sign in again" + hint(p.Help)})
			}
			continue
		}
		for i, l := range p.Limits {
			key := fmt.Sprintf("limit-%s-%d", p.ID, i)
			ahead, left, paced := Pace(l, s.Now)
			switch {
			case l.Percent >= fullAt:
				t := fmt.Sprintf("%s: %s is at %s", p.Name, l.Label, pct(l.Percent))
				if paced {
					t += ", back in " + dur(left)
				}
				out = append(out, Insight{Key: key, Level: "crit", Title: t})
			case l.Percent >= warnAt:
				out = append(out, Insight{Key: key, Level: "warn", Title: fmt.Sprintf("%s: %s is at %s", p.Name, l.Label, pct(l.Percent))})
			case paced && ahead >= paceGap && l.Percent >= 0.3:
				out = append(out, Insight{Key: key, Level: "info", Title: fmt.Sprintf("%s: %s is %s used with %s still to go", p.Name, l.Label, pct(l.Percent), dur(left))})
			}
		}
		if p.LimitsStale && len(p.Limits) > 0 {
			out = append(out, Insight{Key: "stale-" + p.ID, Level: "info", Title: p.Name + ": the limits shown are not current"})
		}
	}
	if s.Default == "" {
		if c, ok := s.candidate(""); ok {
			n := AgentName(c.ID)
			out = append(out, Insight{Key: "no-default", Level: "info", Title: "No default agent is set",
				Action: &Action{Type: "default", Name: n, Label: "Make " + c.Name + " the default"}})
		}
	} else if d, ok := s.ByAgent(s.Default); ok && d.Peak() >= fullAt {
		in := Insight{Key: "default-full", Level: "warn", Title: "The default agent (" + d.Name + ") has no room left"}
		if c, ok := s.candidate(s.Default); ok {
			in.Action = &Action{Type: "default", Name: AgentName(c.ID), Label: "Make " + c.Name + " the default"}
		}
		out = append(out, in)
	}
	var oldest time.Duration
	for _, p := range s.Providers {
		if !p.Updated.IsZero() && s.Now.Sub(p.Updated) > oldest {
			oldest = s.Now.Sub(p.Updated)
		}
	}
	if oldest > 3*time.Hour {
		out = append(out, Insight{Key: "old-data", Level: "info", Title: "The usage records are " + dur(oldest) + " old",
			Action: &Action{Type: "refresh", Label: "Refresh now"}})
	}
	return out
}

func hint(h string) string {
	if h == "" {
		return ""
	}
	return " (" + h + ")"
}

// InsightsText is the code's observations as the model sees them.
func InsightsText(in []Insight) string {
	if len(in) == 0 {
		return "\nOBSERVACIONES CALCULADAS POR CÓDIGO: ninguna.\n"
	}
	var b strings.Builder
	b.WriteString("\nOBSERVACIONES CALCULADAS POR CÓDIGO (son hechos):\n")
	for _, i := range in {
		b.WriteString("- " + i.Title + "\n")
	}
	return b.String()
}
