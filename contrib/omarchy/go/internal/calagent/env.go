// Package calagent is the agent of the clock/calendar widget (Google Calendar). It explains the agenda, finds free
// time and spots clashes, and PROPOSES two things only: create an event and refresh the calendar. The model proposes,
// code decides: every proposal waits for a click, is checked again against the live calendar, and goes through the
// closed set of functions in Env.
//
// What it can NEVER do, whatever the model writes: delete, move or edit an existing event, invite or e-mail anyone
// (events are created without guests), write a description, location or video link, touch calendar sharing or
// settings, or sign in. The model sees titles and times (cleaned, fenced as data) and calendar CODES (C1…): never
// descriptions, locations, links, guests, account names or calendar names.
package calagent

import (
	"time"

	"omarchy/internal/gcal"
	"omarchy/internal/google"
)

// Env is everything the agent touches outside itself, so tests replace it.
type Env struct {
	// Load reads the cached calendar (no network) and says whether Google Calendar is connected.
	Load func() (d gcal.Data, configured bool)
	// Sync downloads the calendar again (only from a click).
	Sync func() error
	// Add creates one event from the JSON form of gcal.Form (only from a click, after validation).
	Add func(spec string) error
	Now func() time.Time
	Loc *time.Location
}

func RealEnv(svc *gcal.Service) Env {
	return Env{
		Load: func() (gcal.Data, bool) {
			var d gcal.Data
			google.ReadJSON(svc.Cache, &d)
			return d, svc.Configured()
		},
		Sync: func() error { _, err := svc.Sync(); return err },
		Add:  func(spec string) error { _, err := svc.Add(spec); return err },
		Now:  time.Now,
		Loc:  time.Local,
	}
}
