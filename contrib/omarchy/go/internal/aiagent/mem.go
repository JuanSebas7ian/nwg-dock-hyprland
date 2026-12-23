package aiagent

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Mem is the machine's memory right now, read from /proc (nothing is executed). OK=false means it could not be read.
type Mem struct {
	OK        bool
	Avail     int64   // MemAvailable
	SwapTotal int64   //
	SwapUsed  int64   //
	PSIFull   float64 // % of the last 10 s in which every task waited for memory
}

const (
	ramMargin     = 3 << 30 // RAM that must stay available after loading a model that spills into RAM
	ramMarginGPU  = 3 << 29 // 1.5 GiB for a model that sits entirely on the GPU
	vramMargin    = 1 << 30 // VRAM left for the desktop after loading
	swapBusyPct   = 70      // refuse to load when swap is this full
	psiRefusePct  = 5.0     // refuse to load while the system is already waiting for memory
	kvOverheadDiv = 8       // KV cache and buffers ≈ size/8 on top of the weights
)

// ReadMem reads /proc/meminfo and /proc/pressure/memory.
func ReadMem() Mem {
	return parseMem(readFile("/proc/meminfo"), readFile("/proc/pressure/memory"))
}

func readFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}

func parseMem(meminfo, psi string) Mem {
	var m Mem
	vals := map[string]int64{}
	sc := bufio.NewScanner(strings.NewReader(meminfo))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 {
			if n, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				vals[strings.TrimSuffix(f[0], ":")] = n << 10
			}
		}
	}
	if _, ok := vals["MemAvailable"]; !ok {
		return m
	}
	m.OK = true
	m.Avail = vals["MemAvailable"]
	m.SwapTotal = vals["SwapTotal"]
	m.SwapUsed = vals["SwapTotal"] - vals["SwapFree"]
	for _, l := range strings.Split(psi, "\n") {
		if strings.HasPrefix(l, "full ") {
			for _, f := range strings.Fields(l) {
				if v, ok := strings.CutPrefix(f, "avg10="); ok {
					m.PSIFull, _ = strconv.ParseFloat(v, 64)
				}
			}
		}
	}
	return m
}

// effVRAM is the VRAM a model could use: what is free now plus what the loaded llama model gives back when it is replaced.
func (s Snapshot) effVRAM() int64 {
	var back int64
	for _, m := range s.loaded() {
		back += m.Size + m.Size/kvOverheadDiv
	}
	if back > s.GPU.Used {
		back = s.GPU.Used
	}
	return s.GPU.Free + back
}

// CheckMemory refuses a load that would push the machine into swap or take the VRAM other programs are using.
// The model is only the proposer: this is arithmetic on the live numbers.
func (s Snapshot) CheckMemory(m Model) error {
	if !s.Mem.OK {
		return nil
	}
	if s.Mem.PSIFull >= psiRefusePct {
		return fmt.Errorf("the system is waiting for memory right now (%.0f%% of the last 10 s): loading %s would make it worse, try again when it calms down", s.Mem.PSIFull, m.ID)
	}
	if s.Mem.SwapTotal > 0 && s.Mem.SwapUsed*100/s.Mem.SwapTotal >= swapBusyPct {
		return fmt.Errorf("swap is %d%% full: loading %s would push the machine into thrashing", s.Mem.SwapUsed*100/s.Mem.SwapTotal, m.ID)
	}
	need := m.Size + m.Size/kvOverheadDiv
	vram := s.effVRAM()
	if m.Fit == "gpu" {
		if s.GPU.Total > 0 && need+vramMargin > vram {
			return fmt.Errorf("%s needs about %s of VRAM and only %s can be freed (other programs hold the rest of the GPU)", m.ID, gb(need+vramMargin), gb(vram))
		}
		if s.Mem.Avail < ramMarginGPU {
			return fmt.Errorf("only %s of RAM is available: loading %s could push the machine into swap", gb(s.Mem.Avail), m.ID)
		}
		return nil
	}
	spill := need - vram
	if spill < 0 {
		spill = 0
	}
	if s.Mem.Avail < spill+ramMargin {
		return fmt.Errorf("%s would keep about %s in RAM and only %s is available (3 GB must stay free): it would push the machine into swap", m.ID, gb(spill), gb(s.Mem.Avail))
	}
	return nil
}
