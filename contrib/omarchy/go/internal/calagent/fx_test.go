package calagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/gcal"
)

var loc = time.FixedZone("T", -5*3600)

// Wednesday 2026-12-23 10:00 local.
var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, loc)

type fx struct {
	t       *testing.T
	ag      *Agent
	now     time.Time
	conn    bool
	synced  time.Time
	cals    []map[string]any
	evs     []gcal.Event
	added   []string
	syncs   int
	addErr  error
	replies []string
	prompts []string
}

func ev(id, cal, title, start, end string) gcal.Event {
	return gcal.Event{ID: id, CalendarID: cal, Summary: title, Start: start, End: end, Status: "confirmed",
		Description: "SECRETO descripción", Location: "SECRETO lugar", Link: "https://secreto.example/x", Meet: ""}
}

func rfc(day string, hm string) string {
	t, _ := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, loc)
	return t.Format(time.RFC3339)
}

func newFx(t *testing.T, replies ...string) *fx {
	x := &fx{t: t, now: t0, conn: true, replies: replies}
	x.synced = t0.Add(-3 * time.Minute)
	x.cals = []map[string]any{
		{"id": "cal-primary@example.com", "summary": "Ana Pérez personal", "primary": true, "canEdit": true, "shown": true},
		{"id": "familia@group.example.com", "summary": "Familia Rivera", "primary": false, "canEdit": false, "shown": true},
		{"id": "oculto@example.com", "summary": "Oculto", "primary": false, "canEdit": true, "shown": false},
	}
	x.evs = []gcal.Event{
		ev("1", "cal-primary@example.com", "Reunión equipo", rfc("2026-12-23", "11:00"), rfc("2026-12-23", "12:00")),
		ev("2", "cal-primary@example.com", "Almuerzo", rfc("2026-12-23", "13:00"), rfc("2026-12-23", "14:00")),
		ev("3", "familia@group.example.com", "Cumpleaños", "2026-12-24", "2026-12-25"),
		ev("4", "oculto@example.com", "No debe verse", rfc("2026-12-23", "15:00"), rfc("2026-12-23", "16:00")),
	}
	x.evs[2].AllDay = true
	env := Env{
		Load: func() (gcal.Data, bool) {
			d := gcal.Data{Calendars: x.cals, Events: x.evs}
			if !x.synced.IsZero() {
				d.TS = x.synced.Unix()
			}
			return d, x.conn
		},
		Sync: func() error { x.syncs++; return nil },
		Add:  func(spec string) error { x.added = append(x.added, spec); return x.addErr },
		Now:  func() time.Time { return x.now },
		Loc:  loc,
	}
	x.ag = &Agent{Env: env, Dir: t.TempDir(), Cfg: agentkit.WidgetCfg{MaxAsksPerDay: 50}}
	x.ag.Call = func(_ context.Context, msgs []agentkit.Message) (string, error) {
		x.prompts = append(x.prompts, msgs[len(msgs)-1].Content)
		if len(x.replies) == 0 {
			return "", errors.New("no scripted reply")
		}
		r := x.replies[0]
		x.replies = x.replies[1:]
		return r, nil
	}
	return x
}

func (x *fx) snap() Snapshot {
	s, err := x.ag.Env.Take()
	if err != nil {
		x.t.Fatal(err)
	}
	return s
}
