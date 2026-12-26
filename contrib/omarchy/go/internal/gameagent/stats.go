package gameagent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Sample is one reading taken by the watcher while game mode is on.
type Sample struct {
	CPU, Pressure    float64 // busy percent, pressure percent
	MemPct, SwapPct  float64
	GPUUtil          float64
	VRAMMB           int
	GPUTemp, CPUTemp float64
	UpKBps           int
	Games            []string
	Frozen           int
}

// GameTime is the time one game was running inside a session.
type GameTime struct {
	Name string `json:"name"`
	Secs int    `json:"secs"`
}

// Session is one stretch of game mode, measured tick by tick.
type Session struct {
	Start       int64      `json:"start"`
	End         int64      `json:"end"`
	Auto        bool       `json:"auto"`
	Games       []GameTime `json:"games"`
	Samples     int        `json:"samples"`
	AvgCPU      float64    `json:"avgCpu"`
	MaxCPU      float64    `json:"maxCpu"`
	AvgPressure float64    `json:"avgPressure"`
	MaxPressure float64    `json:"maxPressure"`
	AvgMem      float64    `json:"avgMem"`
	MaxMem      float64    `json:"maxMem"`
	MaxSwap     float64    `json:"maxSwap"`
	AvgGPU      float64    `json:"avgGpu"`
	MaxGPU      float64    `json:"maxGpu"`
	MaxVRAM     int        `json:"maxVramMB"`
	MaxGPUTemp  float64    `json:"maxGpuTemp"`
	MaxCPUTemp  float64    `json:"maxCpuTemp"`
	AvgUp       float64    `json:"avgUpKBps"`
	MaxUp       int        `json:"maxUpKBps"`
	Paused      int        `json:"paused"`
	Verdict     string     `json:"verdict"`
	Why         []string   `json:"why"`
}

func (s Session) Secs() int { return int(s.End - s.Start) }

// Verdict says how a session went, by code: short (too short to judge), good, warn or bad, with the reasons.
func Verdict(s Session) (string, []string) {
	if s.Secs() < 300 || s.Samples < 10 {
		return "short", []string{"too short to judge (under 5 minutes)"}
	}
	var bad, warn []string
	if s.MaxPressure >= 40 {
		bad = append(bad, fmt.Sprintf("CPU waited for a core up to %.0f %% of the time", s.MaxPressure))
	} else if s.MaxPressure >= 25 {
		warn = append(warn, fmt.Sprintf("CPU waited for a core up to %.0f %%", s.MaxPressure))
	}
	if s.AvgPressure >= 15 {
		bad = append(bad, fmt.Sprintf("CPU waited %.0f %% of the time on average", s.AvgPressure))
	} else if s.AvgPressure >= 5 {
		warn = append(warn, fmt.Sprintf("CPU waited %.0f %% on average", s.AvgPressure))
	}
	if s.MaxMem >= 95 || s.MaxSwap >= 60 {
		bad = append(bad, fmt.Sprintf("memory ran out (RAM %.0f %%, swap %.0f %%)", s.MaxMem, s.MaxSwap))
	} else if s.MaxMem >= 90 {
		warn = append(warn, fmt.Sprintf("RAM reached %.0f %%", s.MaxMem))
	}
	if s.MaxGPUTemp >= 87 || s.MaxCPUTemp >= 92 {
		bad = append(bad, fmt.Sprintf("too hot (GPU %.0f °C, CPU %.0f °C)", s.MaxGPUTemp, s.MaxCPUTemp))
	} else if s.MaxGPUTemp >= 83 || s.MaxCPUTemp >= 88 {
		warn = append(warn, fmt.Sprintf("hot (GPU %.0f °C, CPU %.0f °C)", s.MaxGPUTemp, s.MaxCPUTemp))
	}
	if s.AvgUp >= 300 {
		warn = append(warn, fmt.Sprintf("something kept uploading %.0f KB/s while playing", s.AvgUp))
	}
	switch {
	case len(bad) > 0:
		return "bad", append(bad, warn...)
	case len(warn) > 0:
		return "warn", warn
	}
	return "good", []string{"no pressure, memory or temperature problems"}
}

// acc accumulates samples; it is saved between ticks so a crash loses at most one tick.
type acc struct {
	Start, Last                               int64
	Auto                                      bool
	N                                         int
	SumCPU, SumPress, SumMem, SumGPU, SumUp   float64
	MaxCPU, MaxPress, MaxMem, MaxSwap, MaxGPU float64
	MaxVRAM, MaxUp, Paused                    int
	MaxGT, MaxCT                              float64
	GameSecs                                  map[string]int
}

func (a *acc) add(now time.Time, s Sample, step int) {
	a.Last = now.Unix()
	a.N++
	a.SumCPU += s.CPU
	a.SumPress += math.Max(s.Pressure, 0)
	a.SumMem += s.MemPct
	a.SumGPU += s.GPUUtil
	a.SumUp += float64(s.UpKBps)
	a.MaxCPU, a.MaxPress, a.MaxMem = math.Max(a.MaxCPU, s.CPU), math.Max(a.MaxPress, s.Pressure), math.Max(a.MaxMem, s.MemPct)
	a.MaxSwap, a.MaxGPU = math.Max(a.MaxSwap, s.SwapPct), math.Max(a.MaxGPU, s.GPUUtil)
	a.MaxGT, a.MaxCT = math.Max(a.MaxGT, s.GPUTemp), math.Max(a.MaxCT, s.CPUTemp)
	a.MaxVRAM, a.MaxUp = max(a.MaxVRAM, s.VRAMMB), max(a.MaxUp, s.UpKBps)
	a.Paused = max(a.Paused, s.Frozen)
	if a.GameSecs == nil {
		a.GameSecs = map[string]int{}
	}
	for _, g := range s.Games {
		a.GameSecs[g] += step
	}
}

func (a *acc) session() Session {
	n := float64(max(a.N, 1))
	s := Session{Start: a.Start, End: a.Last, Auto: a.Auto, Samples: a.N,
		AvgCPU: a.SumCPU / n, MaxCPU: a.MaxCPU, AvgPressure: a.SumPress / n, MaxPressure: a.MaxPress,
		AvgMem: a.SumMem / n, MaxMem: a.MaxMem, MaxSwap: a.MaxSwap, AvgGPU: a.SumGPU / n, MaxGPU: a.MaxGPU,
		MaxVRAM: a.MaxVRAM, MaxGPUTemp: a.MaxGT, MaxCPUTemp: a.MaxCT, AvgUp: a.SumUp / n, MaxUp: a.MaxUp, Paused: a.Paused, Games: []GameTime{}}
	for g, sec := range a.GameSecs {
		s.Games = append(s.Games, GameTime{Name: g, Secs: sec})
	}
	sort.Slice(s.Games, func(i, j int) bool {
		return s.Games[i].Secs > s.Games[j].Secs || (s.Games[i].Secs == s.Games[j].Secs && s.Games[i].Name < s.Games[j].Name)
	})
	s.Verdict, s.Why = Verdict(s)
	return s
}

const (
	maxSessions = 300
	minSession  = 60 // seconds: shorter stretches are not worth keeping
)

// Store keeps the sessions (sessions.jsonl) and the one in progress (current.json) in the agent's own folder.
type Store struct{ Dir string }

func (st Store) sessionsPath() string { return filepath.Join(st.Dir, "sessions.jsonl") }
func (st Store) currentPath() string  { return filepath.Join(st.Dir, "current.json") }

// Sessions are the saved ones, oldest first. Broken lines are skipped.
func (st Store) Sessions() []Session {
	f, err := os.Open(st.sessionsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Session
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var s Session
		if json.Unmarshal(sc.Bytes(), &s) == nil && s.End > s.Start && s.Start > 0 {
			if s.Games == nil {
				s.Games = []GameTime{}
			}
			if s.Why == nil {
				s.Why = []string{}
			}
			out = append(out, s)
		}
	}
	return lastN(out, maxSessions)
}

func lastN[T any](s []T, n int) []T {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func (st Store) append(s Session) error {
	all := append(st.Sessions(), s)
	var b strings.Builder
	for _, x := range lastN(all, maxSessions) {
		d, _ := json.Marshal(x)
		b.Write(d)
		b.WriteByte('\n')
	}
	return writeAtomic(st.sessionsPath(), []byte(b.String()))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (st Store) loadCurrent() (*acc, bool) {
	b, err := os.ReadFile(st.currentPath())
	if err != nil {
		return nil, false
	}
	var a acc
	if json.Unmarshal(b, &a) != nil || a.Start <= 0 {
		return nil, false
	}
	return &a, true
}

func (st Store) saveCurrent(a *acc) {
	d, _ := json.Marshal(a)
	_ = writeAtomic(st.currentPath(), d)
}

// Recover closes a session a dead watcher left behind (power cut, crash): it ends at its last tick.
func (st Store) Recover() {
	if a, ok := st.loadCurrent(); ok {
		st.close(a)
	}
}

func (st Store) close(a *acc) {
	_ = os.Remove(st.currentPath())
	if a.Last-a.Start >= minSession {
		_ = st.append(a.session())
	}
}

// Tick adds one sample; the session begins with the first one.
func (st Store) Tick(now time.Time, s Sample, auto bool, step int) {
	a, ok := st.loadCurrent()
	if !ok {
		a = &acc{Start: now.Unix(), Auto: auto}
	}
	a.add(now, s, step)
	st.saveCurrent(a)
}

// Finish closes the session in progress.
func (st Store) Finish() {
	if a, ok := st.loadCurrent(); ok {
		st.close(a)
	}
}

// Current is the session in progress, if any (never saved to the history).
func (st Store) Current() (Session, bool) {
	a, ok := st.loadCurrent()
	if !ok {
		return Session{}, false
	}
	return a.session(), true
}

// GameStat is what the history says about one game.
type GameStat struct {
	Name        string  `json:"name"`
	Secs        int     `json:"secs"`
	Secs7d      int     `json:"secs7d"`
	Sessions    int     `json:"sessions"`
	Last        int64   `json:"last"`
	AvgPressure float64 `json:"avgPressure"`
	MaxGPUTemp  float64 `json:"maxGpuTemp"`
	MaxVRAM     int     `json:"maxVramMB"`
	Bad         int     `json:"badSessions"`
}

// Games sums the history per game (a session counts for each game in it; averages weigh by time).
func Games(sess []Session, now time.Time) []GameStat {
	by := map[string]*GameStat{}
	w := map[string]float64{}
	for _, s := range sess {
		for _, g := range s.Games {
			x := by[g.Name]
			if x == nil {
				x = &GameStat{Name: g.Name}
				by[g.Name] = x
			}
			x.Secs += g.Secs
			if now.Sub(time.Unix(s.End, 0)) <= 7*24*time.Hour {
				x.Secs7d += g.Secs
			}
			x.Sessions++
			x.Last = max(x.Last, s.End)
			x.AvgPressure += s.AvgPressure * float64(g.Secs)
			w[g.Name] += float64(g.Secs)
			x.MaxGPUTemp = math.Max(x.MaxGPUTemp, s.MaxGPUTemp)
			x.MaxVRAM = max(x.MaxVRAM, s.MaxVRAM)
			if s.Verdict == "bad" {
				x.Bad++
			}
		}
	}
	var out []GameStat
	for n, x := range by {
		if w[n] > 0 {
			x.AvgPressure /= w[n]
		}
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Secs > out[j].Secs || (out[i].Secs == out[j].Secs && out[i].Name < out[j].Name)
	})
	return out
}

// ---- MangoHud logs (frame rates)

// FPSLog summarizes one MangoHud CSV.
type FPSLog struct {
	Game   string  `json:"game"`
	At     int64   `json:"at"`
	Frames int     `json:"frames"`
	Avg    float64 `json:"avgFps"`
	Low1   float64 `json:"low1Fps"`
}

var logName = regexp.MustCompile(`^(.+?)_\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}\.csv$`)

// ParseFPS reads a MangoHud log (some lines of system info, then a header starting with fps,frametime) and returns the
// average frame rate and the 1 % low. ok is false when the file is not a usable log.
func ParseFPS(r *bufio.Scanner) (frames int, avg, low1 float64, ok bool) {
	col := -1
	var fps, ft []float64
	for r.Scan() {
		line := r.Text()
		if col < 0 {
			if strings.HasPrefix(line, "fps,") {
				col = 0
			}
			continue
		}
		f := strings.Split(line, ",")
		if len(f) < 2 {
			continue
		}
		a, e1 := strconv.ParseFloat(f[0], 64)
		b, e2 := strconv.ParseFloat(f[1], 64)
		if e1 != nil || e2 != nil || a < 0 || b <= 0 || a > 5000 {
			continue
		}
		fps, ft = append(fps, a), append(ft, b)
		if len(fps) >= 200000 {
			break
		}
	}
	if len(fps) < 10 {
		return 0, 0, 0, false
	}
	sum := 0.0
	for _, v := range fps {
		sum += v
	}
	sort.Float64s(ft)
	p99 := ft[min(len(ft)-1, int(float64(len(ft))*0.99))]
	return len(fps), sum / float64(len(fps)), 1000 / p99, true
}

// FPSLogs summarizes the newest MangoHud logs of a folder (at most 12 files, 8 MB each).
func FPSLogs(dir string) []FPSLog {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type fi struct {
		name string
		mod  time.Time
	}
	var files []fi
	for _, e := range ents {
		m := logName.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.Size() <= 8<<20 {
			files = append(files, fi{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	var out []FPSLog
	for _, f := range lastN(files, 12) {
		fh, err := os.Open(filepath.Join(dir, f.name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		if n, avg, low, ok := ParseFPS(sc); ok {
			out = append(out, FPSLog{Game: logName.FindStringSubmatch(f.name)[1], At: f.mod.Unix(), Frames: n, Avg: avg, Low1: low})
		}
		fh.Close()
	}
	return out
}
