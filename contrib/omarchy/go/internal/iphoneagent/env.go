// Package iphoneagent is the agent of the iPhone/iPad widget (photos, backups, free space, AirPlay). It explains what
// is on the device and what is backed up, and PROPOSES a short closed list of changes: start an import, a backup, an
// upload to Google Drive or a «safe to delete?» check, turn AirPlay on or off, and two settings (auto-import, days
// between automatic backups). The model proposes, code decides: every proposal waits for a click, is checked again
// against the live state, and goes through the closed set of functions in Env.
//
// What it can NEVER do, whatever the model writes: delete anything on the device or on this PC (the photo freeing,
// the local backup removal and the iPhone cleanup do not exist here), change the backup password/encryption, pair or
// unpair, move folders, rename the AirPlay receiver or point backups somewhere else, and it never sees UDIDs, device
// or chat names, message text or file names (the model gets codes D1… and sizes only).
package iphoneagent

import (
	"time"

	"omarchy/internal/iphone"
)

// Env is everything the agent touches outside itself, so tests replace it. There is deliberately no generic «run a
// command»: each function below is the whole of what the agent can do to the machine.
type Env struct {
	// Status is the same JSON the panel shows (read-only).
	Status func() iphone.M
	// The changes (only called from a click, after validation, within a daily budget).
	StartJob func(job, udid string) error // import | backup | drive | safe — a detached job, as the panel starts it
	AirPlay  func(on bool) error
	Set      func(key, value string) error // only autoImport and autoBackupDays ever reach it
	Now      func() time.Time
}

func RealEnv() Env {
	p := iphone.DefaultPaths()
	run := iphone.ExecRunner(30 * time.Second)
	return Env{
		Status:   func() iphone.M { return iphone.Status(run, p, "/sys/class/net") },
		StartJob: func(job, udid string) error { return iphone.StartJob(job, udid) },
		AirPlay:  func(on bool) error { return iphone.SetAirPlay(run, p, on) },
		Set:      p.Set,
		Now:      time.Now,
	}
}
