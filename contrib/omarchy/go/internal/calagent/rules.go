package calagent

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Action is one of the two things the agent can propose. Both wait for a click.
type Action struct {
	Type     string `json:"type"` // add_event | sync
	CalID    string `json:"calId,omitempty"`
	Title    string `json:"title,omitempty"`
	Date     string `json:"date,omitempty"`
	Start    string `json:"start,omitempty"`
	End      string `json:"end,omitempty"`
	AllDay   bool   `json:"allDay,omitempty"`
	Reminder string `json:"reminder,omitempty"` // minutes before, "" = the calendar's default
	Label    string `json:"label"`
}

const (
	maxTitle     = 120
	maxHours     = 12
	minMinutes   = 5
	maxAheadDays = 365
	maxReminder  = 1440
	staleAfter   = time.Hour
)

var errNotConnected = errors.New("Google Calendar is not connected: connect it from the panel first")

func hhmm(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("«%s» is not a time (HH:MM)", clean(s, 12))
	}
	return t.Hour()*60 + t.Minute(), nil
}

// CheckAdd says why the event cannot be created now (nil = fine). Run again at click time on a fresh snapshot.
func (s Snapshot) CheckAdd(a Action) error {
	if !s.Configured {
		return errNotConnected
	}
	title := strings.TrimSpace(clean(a.Title, maxTitle+1))
	if title == "" || len([]rune(title)) > maxTitle {
		return fmt.Errorf("the title must be 1 to %d characters", maxTitle)
	}
	found := false
	for _, c := range s.Cals {
		if c.ID == a.CalID && a.CalID != "" {
			if !c.CanEdit {
				return errors.New("that calendar is read-only")
			}
			found = true
		}
	}
	if !found {
		return errors.New("that calendar is not in the list of editable calendars")
	}
	day, err := time.ParseInLocation("2006-01-02", a.Date, s.Loc)
	if err != nil {
		return fmt.Errorf("«%s» is not a date (YYYY-MM-DD)", clean(a.Date, 14))
	}
	today := time.Date(s.Now.Year(), s.Now.Month(), s.Now.Day(), 0, 0, 0, 0, s.Loc)
	if day.Before(today) {
		return errors.New("that date is in the past")
	}
	if day.After(today.AddDate(0, 0, maxAheadDays)) {
		return fmt.Errorf("events more than %d days ahead are not created by the agent", maxAheadDays)
	}
	if a.Reminder != "" {
		n, err := strconv.Atoi(a.Reminder)
		if err != nil || n < 0 || n > maxReminder {
			return fmt.Errorf("the reminder must be 0 to %d minutes before", maxReminder)
		}
	}
	if a.AllDay {
		if a.Start != "" || a.End != "" {
			return errors.New("an all-day event has no start or end time")
		}
		for _, e := range s.Evs {
			if e.AllDay && strings.EqualFold(e.Title, title) && e.Start.Format("2006-01-02") == a.Date {
				return errors.New("an event with that title already exists that day")
			}
		}
		return nil
	}
	st, err := hhmm(a.Start)
	if err != nil {
		return err
	}
	en, err := hhmm(a.End)
	if err != nil {
		return err
	}
	switch {
	case en-st < minMinutes:
		return fmt.Errorf("an event lasts at least %d minutes and ends the same day", minMinutes)
	case en-st > maxHours*60:
		return fmt.Errorf("an event lasts at most %d hours", maxHours)
	}
	startAt := day.Add(time.Duration(st) * time.Minute)
	if startAt.Before(s.Now.Add(-5 * time.Minute)) {
		return errors.New("that start time has already passed")
	}
	for _, e := range s.Evs {
		if !e.AllDay && strings.EqualFold(e.Title, title) && e.Start.Equal(startAt) {
			return errors.New("an event with that title already exists at that time")
		}
	}
	return nil
}

// Overlaps lists the timed events a new event would clash with (information for the label; not a blocker).
func (s Snapshot) Overlaps(a Action) []Ev {
	if a.AllDay {
		return nil
	}
	day, err := time.ParseInLocation("2006-01-02", a.Date, s.Loc)
	st, e1 := hhmm(a.Start)
	en, e2 := hhmm(a.End)
	if err != nil || e1 != nil || e2 != nil {
		return nil
	}
	from, to := day.Add(time.Duration(st)*time.Minute), day.Add(time.Duration(en)*time.Minute)
	var out []Ev
	for _, e := range s.Evs {
		if !e.AllDay && e.Start.Before(to) && e.End.After(from) {
			out = append(out, e)
		}
	}
	return out
}

type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // info | warn | crit
	Title  string  `json:"title"`
	Action *Action `json:"action,omitempty"`
}

// Clashes returns the pairs of timed events that overlap, from today on.
func (s Snapshot) Clashes() [][2]Ev {
	var out [][2]Ev
	today := time.Date(s.Now.Year(), s.Now.Month(), s.Now.Day(), 0, 0, 0, 0, s.Loc)
	var timed []Ev
	for _, e := range s.Evs {
		if !e.AllDay && !e.End.Before(today) {
			timed = append(timed, e)
		}
	}
	for i := range timed {
		for j := i + 1; j < len(timed); j++ {
			if timed[j].Start.Before(timed[i].End) && timed[j].End.After(timed[i].Start) {
				out = append(out, [2]Ev{timed[i], timed[j]})
			}
		}
	}
	return out
}

const (
	heavyEvents = 6
	heavyHours  = 8
)

// Insights are computed from the live calendar: the model explains them but cannot add or remove one.
func Insights(s Snapshot) []Insight {
	out := []Insight{}
	if !s.Configured {
		return append(out, Insight{Key: "not-connected", Level: "warn", Title: "Google Calendar no está conectado: conéctalo desde el panel para ver y crear eventos."})
	}
	if s.Synced.IsZero() || s.Now.Sub(s.Synced) > staleAfter {
		t := "El calendario no se ha sincronizado nunca."
		if !s.Synced.IsZero() {
			t = "El calendario se sincronizó hace " + dur(s.Now.Sub(s.Synced)) + " (lo normal es cada 5 minutos): puede faltar algo."
		}
		out = append(out, Insight{Key: "stale", Level: "warn", Title: t, Action: &Action{Type: "sync", Label: "Refresh the calendar"}})
	}
	for _, p := range s.Clashes() {
		out = append(out, Insight{Key: "clash-" + p[0].Code + "-" + p[1].Code, Level: "warn",
			Title: fmt.Sprintf("«%s» (%s) y «%s» (%s) se solapan el %s.", p[0].Title, p[0].Start.Format("15:04"), p[1].Title, p[1].Start.Format("15:04"), p[0].Start.Format("2006-01-02"))})
	}
	var next *Ev
	for i := range s.Evs {
		e := &s.Evs[i]
		if !e.AllDay && e.Start.After(s.Now) && (next == nil || e.Start.Before(next.Start)) {
			next = e
		}
	}
	if next != nil && next.Start.Sub(s.Now) <= time.Hour {
		out = append(out, Insight{Key: "soon-" + next.Code, Level: "info", Title: fmt.Sprintf("«%s» empieza en %s (%s).", next.Title, dur(next.Start.Sub(s.Now)), next.Start.Format("15:04"))})
	}
	for i := 0; i < 2; i++ {
		d := time.Date(s.Now.Year(), s.Now.Month(), s.Now.Day(), 0, 0, 0, 0, s.Loc).AddDate(0, 0, i)
		n, mins := 0, 0
		for _, e := range s.Evs {
			if !e.AllDay && s.day(e.Start) == d.Format("2006-01-02") {
				n++
				mins += int(e.End.Sub(e.Start).Minutes())
			}
		}
		if n >= heavyEvents || mins > heavyHours*60 {
			when := map[int]string{0: "Hoy", 1: "Mañana"}[i]
			out = append(out, Insight{Key: fmt.Sprintf("heavy-%d", i), Level: "info", Title: fmt.Sprintf("%s tienes %d eventos con horario (%.1f h).", when, n, float64(mins)/60)})
		}
	}
	if _, ok := s.Primary(); !ok {
		out = append(out, Insight{Key: "no-writable", Level: "info", Title: "Ningún calendario permite crear eventos desde aquí (todos son de solo lectura)."})
	}
	return out
}

func InsightsText(in []Insight) string {
	if len(in) == 0 {
		return "OBSERVACIONES CALCULADAS POR CÓDIGO: ninguna (todo en orden).\n"
	}
	var b strings.Builder
	b.WriteString("OBSERVACIONES CALCULADAS POR CÓDIGO (son hechos):\n")
	for _, i := range in {
		fmt.Fprintf(&b, "- [%s] %s\n", i.Level, i.Title)
	}
	return b.String()
}
