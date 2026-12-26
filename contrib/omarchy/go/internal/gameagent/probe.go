package gameagent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"omarchy/internal/game"
)

// Everything below reads the machine (read-only) or calls the three changes. Nothing here takes a command from the model.

func RealEnv() Env {
	home, _ := os.UserHomeDir()
	ctl := filepath.Join(home, ".local", "bin", "omarchy-game")
	path := game.StatePath()
	return Env{
		State:      func() game.State { return game.Load(path) },
		Pressure:   func() float64 { return game.Pressure("/proc/pressure/cpu") },
		UploadKBps: func() int { return uploadKBps(400 * time.Millisecond) },
		Clients:    realClients,
		GameLike:   realGameLike,
		Mem:        func() Mem { b, _ := os.ReadFile("/proc/meminfo"); return ParseMem(string(b)) },
		GPU: func() GPU {
			b, err := exec.Command("nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw", "--format=csv,noheader,nounits").Output()
			if err != nil {
				return GPU{}
			}
			return ParseGPU(string(b))
		},
		CPUTempC: cpuTemp,
		Top:      topCPU,
		Frozen:   realFrozen,
		HooksOK: func() bool {
			b, err := os.ReadFile(filepath.Join(home, ".config", "gamemode.ini"))
			return err == nil && strings.Contains(string(b), "omarchy-game on --auto") && strings.Contains(string(b), "omarchy-game off --auto")
		},
		FPSDir: filepath.Join(home, ".local", "share", "MangoHud", "logs"),
		On:     func() error { return runCtl(ctl, "on") },
		Off:    func() error { return runCtl(ctl, "off") },
		Thaw:   realThaw,
		Now:    time.Now,
	}
}

func runCtl(ctl, verb string) error {
	if out, err := exec.Command(ctl, verb).CombinedOutput(); err != nil {
		return fmt.Errorf("omarchy-game %s failed: %s", verb, strings.TrimSpace(string(out)))
	}
	return nil
}

// ParseMem reads /proc/meminfo.
func ParseMem(s string) Mem {
	kb := map[string]int{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 {
			n, _ := strconv.Atoi(f[1])
			kb[strings.TrimSuffix(f[0], ":")] = n
		}
	}
	return Mem{TotalMB: kb["MemTotal"] / 1024, AvailMB: kb["MemAvailable"] / 1024,
		SwapTotalMB: kb["SwapTotal"] / 1024, SwapUsedMB: (kb["SwapTotal"] - kb["SwapFree"]) / 1024}
}

// ParseGPU reads «util, used MiB, total MiB, °C, W» (nvidia-smi csv without units).
func ParseGPU(s string) GPU {
	f := strings.Split(strings.TrimSpace(strings.SplitN(s, "\n", 2)[0]), ",")
	if len(f) < 5 {
		return GPU{}
	}
	n := func(i int) float64 { v, _ := strconv.ParseFloat(strings.TrimSpace(f[i]), 64); return v }
	return GPU{OK: true, Util: n(0), MemUsedMB: int(n(1)), MemTotalMB: int(n(2)), TempC: n(3), PowerW: n(4)}
}

func cpuTemp() float64 {
	ms, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, m := range ms {
		if n, _ := os.ReadFile(filepath.Join(m, "name")); strings.TrimSpace(string(n)) == "k10temp" {
			if b, err := os.ReadFile(filepath.Join(m, "temp1_input")); err == nil {
				v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
				return float64(v) / 1000
			}
		}
	}
	return 0
}

// ---- network

func txBytes() map[string]int64 {
	out := map[string]int64{}
	ents, _ := os.ReadDir("/sys/class/net")
	for _, e := range ents {
		n := e.Name()
		if n == "lo" || strings.HasPrefix(n, "docker") || strings.HasPrefix(n, "veth") || strings.HasPrefix(n, "br-") {
			continue
		}
		b, _ := os.ReadFile(filepath.Join("/sys/class/net", n, "statistics", "tx_bytes"))
		v, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		out[n] = v
	}
	return out
}

func uploadKBps(d time.Duration) int {
	a := txBytes()
	time.Sleep(d)
	best := int64(0)
	for n, v := range txBytes() {
		best = max(best, v-a[n])
	}
	return int(float64(best) / 1024 / d.Seconds())
}

// ---- processes

var clientPID = regexp.MustCompile(`\b(\d{2,})\b`)

// ParseClients extracts the pids from `gamemodelist` (whatever the exact wording, a client line carries its pid).
func ParseClients(out string) []int {
	var pids []int
	for _, l := range strings.Split(out, "\n") {
		low := strings.ToLower(l)
		if strings.TrimSpace(l) == "" || strings.HasPrefix(low, "no ") || strings.Contains(low, "cannot") || strings.Contains(low, "error") {
			continue
		}
		if m := clientPID.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			pids = append(pids, n)
		}
	}
	return pids
}

// GameName finds a readable name for a program: the folder under steamapps/common, else a Windows .exe, else comm.
func GameName(cmdline []string, comm string) string {
	for _, a := range cmdline {
		for _, sep := range []string{"/steamapps/common/", `\steamapps\common\`} {
			if i := strings.Index(a, sep); i >= 0 {
				rest := a[i+len(sep):]
				if k := strings.IndexAny(rest, `/\`); k >= 0 {
					rest = rest[:k]
				}
				if rest != "" {
					return rest
				}
			}
		}
	}
	for _, a := range cmdline {
		if strings.HasSuffix(strings.ToLower(a), ".exe") {
			a = a[strings.LastIndexAny(a, `/\`)+1:]
			return strings.TrimSuffix(a, a[len(a)-4:])
		}
	}
	return comm
}

func procInfo(pid int) ([]string, string, bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil, "", false
	}
	c, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00"), strings.TrimSpace(string(c)), true
}

func realClients() []Client {
	out, _ := exec.Command("gamemodelist").Output()
	var cs []Client
	for _, pid := range ParseClients(string(out)) {
		if cmd, comm, ok := procInfo(pid); ok {
			cs = append(cs, Client{PID: pid, Name: GameName(cmd, comm)})
		}
	}
	return cs
}

var notGames = []string{"Proton", "SteamLinuxRuntime", "Steamworks Shared", "Steam Controller Configs"}

func isGameDir(n string) bool {
	for _, x := range notGames {
		if strings.HasPrefix(n, x) {
			return false
		}
	}
	return true
}

func realGameLike() []string {
	ents, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	seen := map[string]bool{}
	var out []string
	for _, f := range ents {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := strings.TrimRight(string(b), "\x00")
		if !strings.Contains(s, "steamapps/common/") && !strings.Contains(s, `steamapps\common\`) {
			continue
		}
		if n := GameName(strings.Split(s, "\x00"), ""); n != "" && isGameDir(n) && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func readJiffies() map[int][2]string {
	ents, _ := filepath.Glob("/proc/[0-9]*/stat")
	m := map[int][2]string{}
	for _, f := range ents {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := string(b)
		i, j := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if i < 0 || j < i {
			continue
		}
		fl := strings.Fields(s[j+1:])
		if len(fl) < 13 {
			continue
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(s[:i]))
		ut, _ := strconv.Atoi(fl[11])
		st, _ := strconv.Atoi(fl[12])
		m[pid] = [2]string{s[i+1 : j], strconv.Itoa(ut + st)}
	}
	return m
}

// topCPU names the n programs that used most CPU over a short window (by program name, summed).
func topCPU(n int) []string {
	a := readJiffies()
	time.Sleep(400 * time.Millisecond)
	by := map[string]int{}
	for pid, v := range readJiffies() {
		if p, ok := a[pid]; ok {
			x, _ := strconv.Atoi(v[1])
			y, _ := strconv.Atoi(p[1])
			if x > y {
				by[v[0]] += x - y
			}
		}
	}
	type kv struct {
		k string
		v int
	}
	var l []kv
	for k, v := range by {
		l = append(l, kv{k, v})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v || (l[i].v == l[j].v && l[i].k < l[j].k) })
	var out []string
	for _, x := range l {
		if len(out) == n || x.v < 3 { // under 3 jiffies in 0.4 s: noise
			break
		}
		out = append(out, x.k)
	}
	return out
}

// CPUSampler measures the CPU busy percent between two calls.
type CPUSampler struct{ idle, total uint64 }

func (c *CPUSampler) Busy() float64 {
	b, _ := os.ReadFile("/proc/stat")
	return c.busyOf(string(b))
}

func (c *CPUSampler) busyOf(stat string) float64 {
	l := strings.SplitN(stat, "\n", 2)[0]
	f := strings.Fields(l)
	if len(f) < 5 || f[0] != "cpu" {
		return 0
	}
	var tot, idle uint64
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		tot += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	dt, di := tot-c.total, idle-c.idle
	first := c.total == 0
	c.total, c.idle = tot, idle
	if first || dt == 0 {
		return 0
	}
	return 100 * float64(dt-di) / float64(dt)
}

// ---- frozen background units

func realFrozen() []string {
	out, err := exec.Command("systemctl", "--user", "list-units", "--type=service", "--all", "--no-legend", "--plain").Output()
	if err != nil {
		return nil
	}
	var fr []string
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || !game.Matches(f[0]) {
			continue
		}
		b, _ := exec.Command("systemctl", "--user", "show", f[0], "-p", "FreezerState", "-p", "ControlGroup").Output()
		st, cg := "", ""
		for _, kv := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(kv, "FreezerState="); ok {
				st = v
			}
			if v, ok := strings.CutPrefix(kv, "ControlGroup="); ok {
				cg = v
			}
		}
		if st == "frozen" {
			fr = append(fr, f[0])
		} else if cg != "" {
			if v, err := os.ReadFile(filepath.Join(game.CgroupRoot, cg, "cgroup.freeze")); err == nil && strings.TrimSpace(string(v)) == "1" {
				fr = append(fr, f[0])
			}
		}
	}
	return fr
}

// thawable keeps only units game mode itself freezes: never anything else, whatever the caller passes.
func thawable(units []string) []string {
	var out []string
	for _, u := range units {
		if game.Matches(u) {
			out = append(out, u)
		}
	}
	return out
}

func realThaw(units []string) error {
	var bad []string
	for _, u := range thawable(units) {
		_, err := exec.Command("systemctl", "--user", "thaw", u).CombinedOutput()
		b, _ := exec.Command("systemctl", "--user", "show", u, "-p", "ControlGroup", "--value").Output()
		cg := strings.TrimSpace(string(b))
		if cg != "" {
			if werr := os.WriteFile(filepath.Join(game.CgroupRoot, cg, "cgroup.freeze"), []byte("0"), 0o644); werr == nil {
				err = nil
			}
		}
		if err != nil {
			bad = append(bad, u)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("could not resume: %s", strings.Join(bad, ", "))
	}
	return nil
}
