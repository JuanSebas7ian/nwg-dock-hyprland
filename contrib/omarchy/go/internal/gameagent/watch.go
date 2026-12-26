package gameagent

import (
	"context"
	"time"
)

// Collect takes one reading through the Env (cpu is the busy percent the sampler measured).
func Collect(e Env, cpu float64) Sample {
	s := Sample{CPU: cpu, Pressure: -1}
	if e.Pressure != nil {
		s.Pressure = e.Pressure()
	}
	if e.UploadKBps != nil {
		s.UpKBps = e.UploadKBps()
	}
	if e.Mem != nil {
		m := e.Mem()
		if m.TotalMB > 0 {
			s.MemPct = 100 * float64(m.TotalMB-m.AvailMB) / float64(m.TotalMB)
		}
		if m.SwapTotalMB > 0 {
			s.SwapPct = 100 * float64(m.SwapUsedMB) / float64(m.SwapTotalMB)
		}
	}
	if e.GPU != nil {
		if g := e.GPU(); g.OK {
			s.GPUUtil, s.VRAMMB, s.GPUTemp = g.Util, g.MemUsedMB, g.TempC
		}
	}
	if e.CPUTempC != nil {
		s.CPUTemp = e.CPUTempC()
	}
	if e.Clients != nil {
		for _, c := range e.Clients() {
			s.Games = append(s.Games, clean(c.Name, 40))
		}
	}
	if st := e.State; st != nil {
		s.Frozen = len(st().Frozen)
	}
	return s
}

// Watch measures game mode while it is on and saves the session when it is switched off. It is what
// `omarchy-gameai watch` runs (started by omarchy-game when the mode goes on); it exits by itself. sleep returns false
// when the program must stop.
func Watch(ctx context.Context, e Env, st Store, interval time.Duration, cpu func() float64, sleep func(time.Duration) bool) {
	st.Recover()
	step := max(int(interval.Seconds()), 1)
	for ctx.Err() == nil {
		state := e.State()
		if !state.On {
			st.Finish()
			return
		}
		st.Tick(e.Now(), Collect(e, cpu()), state.Auto, step)
		if !sleep(interval) {
			return
		}
	}
}
