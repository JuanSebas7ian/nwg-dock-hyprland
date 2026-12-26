// Package gameagent is the agent of the Game mode widget. It explains what game mode did and whether it is working
// (what is paused, what still eats the machine while you play), keeps the statistics of the games you play (time,
// sessions, load, temperatures, frame rates when MangoHud logged them) and PROPOSES three things only: switch game
// mode on, switch it off, and thaw background jobs left frozen. The model proposes, code decides: each one waits for a
// click, is checked again against the live state and goes through the closed set of functions in Env. The agent never
// kills a process, edits a config file or touches a game; the statistics are measured by code (the watcher), never
// written by the model.
package gameagent

import (
	"time"

	"omarchy/internal/game"
)

// Client is a program GameMode is optimizing right now (a game started with gamemoderun).
type Client struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
}

type Mem struct {
	TotalMB, AvailMB, SwapTotalMB, SwapUsedMB int
}

type GPU struct {
	OK                    bool
	Util                  float64
	MemUsedMB, MemTotalMB int
	TempC, PowerW         float64
}

// Env is everything the agent touches outside itself, so tests replace it. There is deliberately no generic «run a
// command»: each function below is the whole of what the agent can do (or read) on the machine.
type Env struct {
	State      func() game.State
	Pressure   func() float64 // CPU pressure, percent (-1 unknown)
	UploadKBps func() int
	Clients    func() []Client
	GameLike   func() []string // names of game-looking programs running with or without GameMode
	Mem        func() Mem
	GPU        func() GPU
	CPUTempC   func() float64
	Top        func(n int) []string // names of the programs using most CPU right now
	Frozen     func() []string      // background units that are frozen (whatever the mode says)
	HooksOK    func() bool          // gamemode.ini switches the mode on and off by itself
	FPSDir     string               // MangoHud logs
	// The three changes (only called from a click, after validation, within a daily budget).
	On   func() error
	Off  func() error
	Thaw func(units []string) error
	Now  func() time.Time
}
