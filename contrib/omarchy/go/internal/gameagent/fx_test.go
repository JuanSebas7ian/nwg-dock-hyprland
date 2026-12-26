package gameagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/game"
)

var t0 = time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)

type fx struct {
	t        *testing.T
	ag       *Agent
	now      time.Time
	state    game.State
	pressure float64
	up       int
	clients  []Client
	like     []string
	mem      Mem
	gpu      GPU
	cpuT     float64
	top      []string
	frozen   []string
	hooks    bool
	ons      int
	offs     int
	thaws    [][]string
	onErr    error
	replies  []string
	prompts  []string
}

func newFx(t *testing.T, replies ...string) *fx {
	x := &fx{t: t, now: t0, pressure: 1, hooks: true, replies: replies,
		mem: Mem{TotalMB: 32000, AvailMB: 12000, SwapTotalMB: 8000, SwapUsedMB: 100},
		gpu: GPU{OK: true, Util: 50, MemUsedMB: 4000, MemTotalMB: 12288, TempC: 60, PowerW: 100}, cpuT: 50}
	env := Env{
		State:      func() game.State { return x.state },
		Pressure:   func() float64 { return x.pressure },
		UploadKBps: func() int { return x.up },
		Clients:    func() []Client { return x.clients },
		GameLike:   func() []string { return x.like },
		Mem:        func() Mem { return x.mem },
		GPU:        func() GPU { return x.gpu },
		CPUTempC:   func() float64 { return x.cpuT },
		Top:        func(int) []string { return x.top },
		Frozen:     func() []string { return x.frozen },
		HooksOK:    func() bool { return x.hooks },
		On: func() error {
			x.ons++
			if x.onErr != nil {
				return x.onErr
			}
			x.state = game.State{On: true, Since: x.now.Format(time.RFC3339)}
			return nil
		},
		Off:  func() error { x.offs++; x.state = game.State{}; return nil },
		Thaw: func(u []string) error { x.thaws = append(x.thaws, u); x.frozen = nil; return nil },
		Now:  func() time.Time { return x.now },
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

func (x *fx) playing(name string) {
	x.clients = []Client{{PID: 4242, Name: name}}
	x.state = game.State{On: true, Auto: true, Since: x.now.Add(-10 * time.Minute).Format(time.RFC3339), Frozen: []string{"gphotos-sync.service"}}
}

func (x *fx) snap() Snapshot { return x.ag.Take() }

func keys(in []Insight) map[string]Insight {
	m := map[string]Insight{}
	for _, i := range in {
		m[i.Key] = i
	}
	return m
}
