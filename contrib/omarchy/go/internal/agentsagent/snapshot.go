package agentsagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

func clean(s string, n int) string { return agentkit.Clean(s, n) }

// Limit is one meter of an agent: a quota window (Session, Weekly…) or, for local agents, a resource meter (VRAM, prompt size).
type Limit struct {
	Label    string  `json:"label"`
	Percent  float64 `json:"percent"` // 0..1 (can pass 1)
	ResetsAt string  `json:"resetsAt,omitempty"`
}

type ModelUse struct {
	Name   string `json:"name"`
	Tokens int64  `json:"tokens"` // input + output (cache excluded)
}

// Provider is one agent or provider record.
type Provider struct {
	Code          string     `json:"code"` // A1…
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Tier          string     `json:"tier"`
	Ready         bool       `json:"ready"`
	Status        string     `json:"status"`
	Help          string     `json:"help"`
	NoQuota       bool       `json:"noQuota"` // local agents: their meters are resources, not a subscription
	Limits        []Limit    `json:"limits"`
	LimitsStale   bool       `json:"limitsStale"`
	TodayTokens   int64      `json:"todayTokens"`
	TodayPrompts  int        `json:"todayPrompts"`
	TotalPrompts  int        `json:"totalPrompts"`
	TotalSessions int        `json:"totalSessions"`
	ActiveDays    int        `json:"activeDays"`
	TotalTokens   int64      `json:"totalTokens"`
	Models        []ModelUse `json:"models"`
	Updated       time.Time  `json:"updated"`
	// computed by code for the panel
	Agent      string `json:"agent"`      // omarchy-default-agent name, empty if it cannot be a default
	CanDefault bool   `json:"canDefault"` // may be proposed as the default right now
	WhyNot     string `json:"whyNot,omitempty"`
	Idle       bool   `json:"dormant"` // never set up nor used
}

// Snapshot is what the agent sees: the records on disk and the default agent.
type Snapshot struct {
	Providers []Provider `json:"providers"`
	Default   string     `json:"default"`
	Now       time.Time  `json:"now"`
}

// AgentName is the omarchy-default-agent name of a usage record ("cursor" is "cursor-agent" there).
func AgentName(id string) string {
	if id == "cursor" {
		return "cursor-agent"
	}
	return id
}

type rawRecord struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	TierLabel     string  `json:"tierLabel"`
	Ready         bool    `json:"ready"`
	UsageStatus   string  `json:"usageStatusText"`
	AuthHelp      string  `json:"authHelpText"`
	Limits        []Limit `json:"limits"`
	LimitsStale   bool    `json:"limitsStale"`
	TodayTokens   int64   `json:"todayTotalTokens"`
	TodayPrompts  int     `json:"todayPrompts"`
	TotalPrompts  int     `json:"totalPrompts"`
	TotalSessions int     `json:"totalSessions"`
	ActiveDays    int     `json:"activeDays"`
	UpdatedAt     string  `json:"updatedAt"`
	ModelUsage    map[string]struct {
		In  int64 `json:"inputTokens"`
		Out int64 `json:"outputTokens"`
	} `json:"modelUsage"`
}

const maxRecords = 40

// Take reads the records. A broken or oversized file is skipped, never fatal: this must work with whatever Omarchy writes.
func (e Env) Take() (Snapshot, error) {
	s := Snapshot{Now: e.Now()}
	names, err := filepath.Glob(filepath.Join(e.UsageDir, "*.json"))
	if err != nil {
		return s, err
	}
	if len(names) == 0 {
		return s, fmt.Errorf("there are no usage records yet (Omarchy writes them to the agents usage folder)")
	}
	sort.Strings(names)
	for _, n := range names {
		if len(s.Providers) >= maxRecords {
			break
		}
		if fi, err := os.Lstat(n); err != nil || fi.Size() > 2<<20 || !fi.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			continue
		}
		var r rawRecord
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		id := strings.ToLower(strings.TrimSuffix(filepath.Base(n), ".json"))
		if r.ID != "" {
			id = strings.ToLower(r.ID)
		}
		if !agentRe.MatchString(id) {
			continue
		}
		p := Provider{ID: id, Name: clean(r.Name, 40), Tier: clean(r.TierLabel, 60), Ready: r.Ready,
			Status: clean(r.UsageStatus, 80), Help: clean(r.AuthHelp, 120), LimitsStale: r.LimitsStale,
			TodayTokens: r.TodayTokens, TodayPrompts: r.TodayPrompts, TotalPrompts: r.TotalPrompts,
			TotalSessions: r.TotalSessions, ActiveDays: r.ActiveDays, Limits: []Limit{}, Models: []ModelUse{}}
		if p.Name == "" {
			p.Name = id
		}
		p.NoQuota = strings.Contains(strings.ToLower(r.AuthHelp), "no quota") || id == "local" || id == "pi" || id == "opencode"
		for i, l := range r.Limits {
			if i >= 8 {
				break
			}
			if l.Percent > 1.5 { // some collectors write 0..100
				l.Percent /= 100
			}
			if l.Percent < 0 {
				l.Percent = 0
			}
			p.Limits = append(p.Limits, Limit{Label: clean(l.Label, 70), Percent: l.Percent, ResetsAt: clean(l.ResetsAt, 40)})
		}
		for name, u := range r.ModelUsage {
			t := u.In + u.Out
			p.TotalTokens += t
			p.Models = append(p.Models, ModelUse{Name: clean(name, 60), Tokens: t})
		}
		sort.Slice(p.Models, func(i, j int) bool {
			if p.Models[i].Tokens != p.Models[j].Tokens {
				return p.Models[i].Tokens > p.Models[j].Tokens
			}
			return p.Models[i].Name < p.Models[j].Name
		})
		if len(p.Models) > 3 {
			p.Models = p.Models[:3]
		}
		if t, err := time.Parse(time.RFC3339Nano, r.UpdatedAt); err == nil {
			p.Updated = t
		}
		s.Providers = append(s.Providers, p)
	}
	// the ones that matter first: with a quota that has data, then by use
	sort.SliceStable(s.Providers, func(i, j int) bool {
		a, b := s.Providers[i], s.Providers[j]
		if (a.Ready && len(a.Limits) > 0) != (b.Ready && len(b.Limits) > 0) {
			return a.Ready && len(a.Limits) > 0
		}
		if a.TotalPrompts != b.TotalPrompts {
			return a.TotalPrompts > b.TotalPrompts
		}
		return a.ID < b.ID
	})
	for i := range s.Providers {
		s.Providers[i].Code = fmt.Sprintf("A%d", i+1)
	}
	if b, err := os.ReadFile(e.DefaultFile); err == nil {
		if d := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]); IsAgent(d) {
			s.Default = d
		}
	}
	for i := range s.Providers {
		p := &s.Providers[i]
		p.Idle = p.Dormant()
		if n := AgentName(p.ID); IsAgent(n) {
			p.Agent = n
			if err := s.CheckDefault(n); err != nil {
				p.WhyNot = err.Error()
			} else {
				p.CanDefault = true
			}
		}
	}
	return s, nil
}

// ByCode finds a provider by its A# code.
func (s Snapshot) ByCode(code string) (Provider, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, p := range s.Providers {
		if p.Code == code {
			return p, true
		}
	}
	return Provider{}, false
}

// ByAgent finds the record of a default-agent name.
func (s Snapshot) ByAgent(name string) (Provider, bool) {
	for _, p := range s.Providers {
		if AgentName(p.ID) == name {
			return p, true
		}
	}
	return Provider{}, false
}

// Dormant is a record of an agent that was never set up nor used: it only adds noise.
func (p Provider) Dormant() bool {
	return !p.Ready && p.TotalPrompts == 0 && p.ActiveDays == 0 && p.TodayPrompts == 0 && len(p.Limits) == 0
}

// Peak is the highest quota meter of an agent (0 for local agents, whose meters are not quotas).
func (p Provider) Peak() float64 {
	if p.NoQuota {
		return 0
	}
	m := 0.0
	for _, l := range p.Limits {
		if l.Percent > m {
			m = l.Percent
		}
	}
	return m
}

// windowLen is how long a quota window lasts, read from its label (0 = unknown).
func windowLen(label string) time.Duration {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "5-hour"), strings.Contains(l, "5 hour"), strings.Contains(l, "session"):
		return 5 * time.Hour
	case strings.Contains(l, "7-day"), strings.Contains(l, "weekly"), strings.Contains(l, "week"):
		return 7 * 24 * time.Hour
	case strings.Contains(l, "30-day"), strings.Contains(l, "monthly"), strings.Contains(l, "month"):
		return 30 * 24 * time.Hour
	}
	return 0
}

// Pace compares how much of a window is used with how much of its time has passed: >0 = ahead of an even pace.
// ok=false when the window length or reset time is unknown.
func Pace(l Limit, now time.Time) (ahead float64, left time.Duration, ok bool) {
	w := windowLen(l.Label)
	t, err := time.Parse(time.RFC3339, l.ResetsAt)
	if w == 0 || err != nil {
		return 0, 0, false
	}
	left = t.Sub(now)
	if left < 0 || left > w {
		return 0, left, false
	}
	elapsed := 1 - float64(left)/float64(w)
	return l.Percent - elapsed, left, true
}

func tok(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fG", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprintf("%d", n)
}

func dur(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}

// Text is the state as the model sees it (sanitised: names come from files on disk).
func (s Snapshot) Text() string {
	var b strings.Builder
	d := s.Default
	if d == "" {
		d = "ninguno fijado"
	}
	fmt.Fprintf(&b, "Agente por defecto: %s\nAhora: %s\n", d, s.Now.Format("2006-01-02 15:04 MST"))
	var idle []string
	for _, p := range s.Providers {
		if p.Dormant() {
			idle = append(idle, p.Code+" "+p.Name)
			continue
		}
		fmt.Fprintf(&b, "%s %s", p.Code, p.Name)
		if p.Tier != "" {
			fmt.Fprintf(&b, " (%s)", p.Tier)
		}
		fmt.Fprintf(&b, " id=%s", AgentName(p.ID))
		switch {
		case !p.Ready:
			b.WriteString(" | NO LISTO")
			if p.Status != "" {
				b.WriteString(": " + p.Status)
			}
		case p.NoQuota:
			b.WriteString(" | local, sin cuota (sus medidores son recursos, no una suscripción)")
		}
		for _, l := range p.Limits {
			fmt.Fprintf(&b, " | %s %.0f%%", l.Label, l.Percent*100)
			if _, left, ok := Pace(l, s.Now); ok {
				fmt.Fprintf(&b, " (se restablece en %s)", dur(left))
			}
		}
		if p.LimitsStale {
			b.WriteString(" | límites desactualizados")
		}
		if p.TodayPrompts > 0 || p.TodayTokens > 0 {
			fmt.Fprintf(&b, " | hoy %d prompts, %s tokens (con caché)", p.TodayPrompts, tok(p.TodayTokens))
		}
		fmt.Fprintf(&b, " | total %d prompts en %d sesiones, %d días activos", p.TotalPrompts, p.TotalSessions, p.ActiveDays)
		for i, m := range p.Models {
			if i == 0 {
				b.WriteString(" | modelos: ")
			} else {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s %s", m.Name, tok(m.Tokens))
		}
		if !p.Updated.IsZero() {
			fmt.Fprintf(&b, " | datos de hace %s", dur(s.Now.Sub(p.Updated)))
		}
		b.WriteString("\n")
	}
	if len(idle) > 0 {
		b.WriteString("Sin configurar ni usar nunca (no pueden ser el predeterminado hasta iniciar sesión): " + strings.Join(idle, ", ") + "\n")
	}
	return b.String()
}
