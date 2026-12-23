package calagent

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

func clean(s string, n int) string { return agentkit.Clean(s, n) }

const (
	horizonDays = 14
	maxEvents   = 60
	dayStartH   = 9
	dayEndH     = 18
	minGapMin   = 30
)

type Cal struct {
	Code    string
	ID      string `json:"-"` // never shown to the model
	Primary bool
	CanEdit bool
	Shown   bool
}

type Ev struct {
	Code     string
	Cal      string // calendar code
	Title    string
	AllDay   bool
	Start    time.Time
	End      time.Time
	Recurr   bool
	Meet     bool
	Reminder int // number of reminders
}

type Snapshot struct {
	Configured bool
	Synced     time.Time // zero = never
	Cals       []Cal
	Evs        []Ev // from yesterday to horizonDays ahead, only calendars that are shown
	Now        time.Time
	Loc        *time.Location
}

func (s Snapshot) day(t time.Time) string { return t.In(s.Loc).Format("2006-01-02") }

func (s Snapshot) CalByCode(c string) (Cal, bool) {
	c = strings.ToUpper(strings.TrimSpace(c))
	for _, x := range s.Cals {
		if x.Code == c {
			return x, true
		}
	}
	return Cal{}, false
}

func (s Snapshot) Primary() (Cal, bool) {
	for _, c := range s.Cals {
		if c.Primary && c.CanEdit {
			return c, true
		}
	}
	for _, c := range s.Cals {
		if c.CanEdit {
			return c, true
		}
	}
	return Cal{}, false
}

func parseTime(v string, allDay bool, loc *time.Location) (time.Time, bool) {
	var t time.Time
	var err error
	if allDay {
		t, err = time.ParseInLocation("2006-01-02", v, loc)
	} else {
		t, err = time.Parse(time.RFC3339, v)
	}
	return t.In(loc), err == nil
}

// Take reads the calendar and shapes what the model may see.
func (e Env) Take() (Snapshot, error) {
	if e.Load == nil || e.Now == nil {
		return Snapshot{}, fmt.Errorf("no calendar backend")
	}
	loc := e.Loc
	if loc == nil {
		loc = time.Local
	}
	d, configured := e.Load()
	s := Snapshot{Configured: configured, Now: e.Now().In(loc), Loc: loc}
	if d.TS > 0 {
		s.Synced = time.Unix(d.TS, 0)
	}
	codes := map[string]string{}
	shown := map[string]bool{}
	for _, m := range d.Calendars {
		id, _ := m["id"].(string)
		if id == "" || len(s.Cals) >= 12 {
			continue
		}
		c := Cal{Code: fmt.Sprintf("C%d", len(s.Cals)+1), ID: id}
		c.Primary, _ = m["primary"].(bool)
		c.CanEdit, _ = m["canEdit"].(bool)
		c.Shown, _ = m["shown"].(bool)
		s.Cals = append(s.Cals, c)
		codes[id], shown[id] = c.Code, c.Shown
	}
	lo := time.Date(s.Now.Year(), s.Now.Month(), s.Now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -1)
	hi := lo.AddDate(0, 0, horizonDays+1)
	for _, ev := range d.Events {
		code, ok := codes[ev.CalendarID]
		if !ok || !shown[ev.CalendarID] || ev.Status == "cancelled" {
			continue
		}
		st, ok1 := parseTime(ev.Start, ev.AllDay, loc)
		en, ok2 := parseTime(ev.End, ev.AllDay, loc)
		if !ok1 || !ok2 || en.Before(lo) || !st.Before(hi) {
			continue
		}
		s.Evs = append(s.Evs, Ev{Cal: code, Title: clean(ev.Summary, 80), AllDay: ev.AllDay, Start: st, End: en, Recurr: ev.Recurring,
			Meet: ev.Meet != "", Reminder: len(ev.Reminders)})
	}
	sort.SliceStable(s.Evs, func(i, j int) bool { return s.Evs[i].Start.Before(s.Evs[j].Start) })
	if len(s.Evs) > maxEvents {
		// keep the ones nearest to today
		sort.SliceStable(s.Evs, func(i, j int) bool {
			return abs(s.Evs[i].Start.Sub(s.Now)) < abs(s.Evs[j].Start.Sub(s.Now))
		})
		s.Evs = s.Evs[:maxEvents]
		sort.SliceStable(s.Evs, func(i, j int) bool { return s.Evs[i].Start.Before(s.Evs[j].Start) })
	}
	for i := range s.Evs {
		s.Evs[i].Code = fmt.Sprintf("E%d", i+1)
	}
	return s, nil
}

func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func (s Snapshot) EvByCode(c string) (Ev, bool) {
	c = strings.ToUpper(strings.TrimSpace(c))
	for _, e := range s.Evs {
		if e.Code == c {
			return e, true
		}
	}
	return Ev{}, false
}

// Gap is a free stretch inside working hours.
type Gap struct{ From, To time.Time }

// FreeGaps lists, per day for the next `days` days (today included), the free stretches of at least minGapMin minutes
// between dayStartH and dayEndH. All-day events do not block time. Today starts at the current time.
func (s Snapshot) FreeGaps(days int) map[string][]Gap {
	out := map[string][]Gap{}
	for i := 0; i < days; i++ {
		d := time.Date(s.Now.Year(), s.Now.Month(), s.Now.Day(), 0, 0, 0, 0, s.Loc).AddDate(0, 0, i)
		from := time.Date(d.Year(), d.Month(), d.Day(), dayStartH, 0, 0, 0, s.Loc)
		to := time.Date(d.Year(), d.Month(), d.Day(), dayEndH, 0, 0, 0, s.Loc)
		if i == 0 && s.Now.After(from) {
			from = s.Now.Truncate(time.Minute).Add(time.Minute)
		}
		cur := from
		for _, e := range s.Evs {
			if e.AllDay || !e.End.After(cur) || !e.Start.Before(to) {
				continue
			}
			if e.Start.After(cur) && e.Start.Sub(cur) >= minGapMin*time.Minute {
				out[d.Format("2006-01-02")] = append(out[d.Format("2006-01-02")], Gap{cur, e.Start})
			}
			if e.End.After(cur) {
				cur = e.End
			}
		}
		if cur.Before(to) && to.Sub(cur) >= minGapMin*time.Minute {
			out[d.Format("2006-01-02")] = append(out[d.Format("2006-01-02")], Gap{cur, to})
		}
	}
	return out
}

var wd = []string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}

func (e Ev) when(loc *time.Location) string {
	if e.AllDay {
		last := e.End.AddDate(0, 0, -1)
		if last.After(e.Start) {
			return e.Start.Format("2006-01-02") + " a " + last.Format("2006-01-02") + ", todo el día"
		}
		return e.Start.Format("2006-01-02") + " todo el día"
	}
	return fmt.Sprintf("%s %s %s-%s", wd[e.Start.Weekday()], e.Start.In(loc).Format("2006-01-02"), e.Start.In(loc).Format("15:04"), e.End.In(loc).Format("15:04"))
}

// Text is the context the model gets. Titles are fenced by the caller as data and cleaned here.
func (s Snapshot) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "AHORA: %s %s (%s)\n", wd[s.Now.Weekday()], s.Now.Format("2006-01-02 15:04"), s.Loc)
	if !s.Configured {
		b.WriteString("GOOGLE CALENDAR: NO CONECTADO (no hay nada que leer ni crear; el usuario debe conectarlo desde el panel)\n")
		return b.String()
	}
	if s.Synced.IsZero() {
		b.WriteString("ÚLTIMA SINCRONIZACIÓN: nunca\n")
	} else {
		fmt.Fprintf(&b, "ÚLTIMA SINCRONIZACIÓN: hace %s\n", dur(s.Now.Sub(s.Synced)))
	}
	b.WriteString("CALENDARIOS (códigos; no conoces sus nombres):")
	for _, c := range s.Cals {
		role := "editable"
		if !c.CanEdit {
			role = "solo lectura"
		}
		if c.Primary {
			role += ", principal"
		}
		if !c.Shown {
			role += ", oculto"
		}
		fmt.Fprintf(&b, " %s(%s);", c.Code, role)
	}
	b.WriteString("\nEVENTOS (ayer a +14 días; solo título y hora):\n")
	if len(s.Evs) == 0 {
		b.WriteString("- ninguno\n")
	}
	for _, e := range s.Evs {
		extra := ""
		if e.Recurr {
			extra += " repetido"
		}
		if e.Meet {
			extra += " con videollamada"
		}
		fmt.Fprintf(&b, "- %s %s: «%s» [%s]%s\n", e.Code, e.when(s.Loc), e.Title, e.Cal, extra)
	}
	b.WriteString("HORAS LIBRES (calculadas por código, 09:00-18:00, tramos de 30 min o más):\n")
	gaps := s.FreeGaps(7)
	keys := make([]string, 0, len(gaps))
	for k := range gaps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		b.WriteString("- ninguna en los próximos 7 días\n")
	}
	for _, k := range keys {
		t, _ := time.ParseInLocation("2006-01-02", k, s.Loc)
		fmt.Fprintf(&b, "- %s %s:", wd[t.Weekday()], k)
		for _, g := range gaps[k] {
			fmt.Fprintf(&b, " %s-%s", g.From.Format("15:04"), g.To.Format("15:04"))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func dur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "menos de un minuto"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d días", int(d.Hours()/24))
}
