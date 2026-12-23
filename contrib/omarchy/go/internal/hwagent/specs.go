package hwagent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Specs is the spec sheet of this machine, read without root. Serial numbers, MAC addresses and UUIDs are never read,
// so they cannot reach the model or a reply.
type Specs struct {
	Board    string   `json:"board"`
	BIOS     string   `json:"bios"`
	CPU      string   `json:"cpu"`
	Memory   string   `json:"memory"`
	GPUs     []string `json:"gpus"`
	Disks    []string `json:"disks"`
	Displays []string `json:"displays"`
	Network  []string `json:"network"`
	USB      []string `json:"usb"`
	Wireless []string `json:"wireless"`
	System   string   `json:"system"`
}

var (
	reGPU  = regexp.MustCompile(`(?i)(VGA compatible|3D controller|Display controller)`)
	reNum  = regexp.MustCompile(`\d+`)
	reUSB  = regexp.MustCompile(`^Bus \d+ Device \d+: ID ([0-9a-f]{4}:[0-9a-f]{4}) (.*)$`)
	reSafe = regexp.MustCompile(`[^\p{L}\p{N} ._:/@+,()\-]`)
)

func clean(s string, n int) string {
	s = strings.TrimSpace(reSafe.ReplaceAllString(s, ""))
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

func gib(kb float64) string { return fmt.Sprintf("%.1f GiB", kb/1024/1024) }

func field(text, key string) string {
	for _, l := range strings.Split(text, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ReadSpecs builds the sheet. Every source is optional: what cannot be read is simply left out.
func ReadSpecs(e Env) Specs {
	var sp Specs
	d := func(n string) string { return clean(e.Read("/sys/class/dmi/id/"+n), 60) }
	sp.Board = strings.TrimSpace(d("board_vendor") + " " + d("board_name"))
	sp.BIOS = strings.TrimSpace(d("bios_version") + " (" + d("bios_date") + ")")

	ci := e.Read("/proc/cpuinfo")
	lscpu, _ := e.Run(5*time.Second, "lscpu")
	model := clean(field(ci, "model name"), 60)
	thr, cores := field(lscpu, "Thread(s) per core"), field(lscpu, "Core(s) per socket")
	cpu := model
	if cores != "" && thr != "" {
		c, t := reNum.FindString(cores), reNum.FindString(thr)
		if ci, ti := atoi(c), atoi(t); ci > 0 && ti > 0 {
			cpu += fmt.Sprintf(" · %d cores / %d threads", ci, ci*ti)
		}
	}
	if mx := atoi(e.Read("/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq")); mx > 0 {
		cpu += fmt.Sprintf(" · up to %.1f GHz", float64(mx)/1e6)
	}
	if l3 := field(lscpu, "L3 cache"); l3 != "" {
		cpu += " · L3 " + clean(strings.Fields(l3)[0]+" "+strings.Fields(l3)[1], 12)
	}
	if mc := field(ci, "microcode"); mc != "" {
		cpu += " · microcode " + clean(mc, 14)
	}
	sp.CPU = cpu

	mi := e.Read("/proc/meminfo")
	var tot, swap float64
	fmt.Sscanf(field(mi, "MemTotal"), "%f", &tot)
	fmt.Sscanf(field(mi, "SwapTotal"), "%f", &swap)
	sp.Memory = gib(tot) + " RAM"
	if swap > 0 {
		sp.Memory += " · swap " + gib(swap)
	}
	sp.Memory += " · module details (DDR type/speed) need root: not read"

	pci, _ := e.Run(8*time.Second, "lspci", "-nn")
	for _, l := range strings.Split(pci, "\n") {
		if reGPU.MatchString(l) {
			_, after, _ := strings.Cut(l, ": ")
			sp.GPUs = append(sp.GPUs, clean(after, 100))
		}
	}
	if smi, code := e.Run(8*time.Second, "nvidia-smi", "--query-gpu=name,memory.total,driver_version,pcie.link.gen.current,pcie.link.width.current", "--format=csv,noheader"); code == 0 && strings.TrimSpace(smi) != "" {
		for _, l := range strings.Split(strings.TrimSpace(smi), "\n") {
			p := strings.Split(l, ",")
			if len(p) >= 5 {
				sp.GPUs = append(sp.GPUs, clean(fmt.Sprintf("NVIDIA detail: %s · %s · driver %s · PCIe Gen%s x%s", strings.TrimSpace(p[0]), strings.TrimSpace(p[1]), strings.TrimSpace(p[2]), strings.TrimSpace(p[3]), strings.TrimSpace(p[4])), 140))
			}
		}
	}

	lb, _ := e.Run(8*time.Second, "lsblk", "-J", "-b", "-d", "-o", "NAME,MODEL,SIZE,ROTA,TRAN,TYPE")
	var blk struct {
		Blockdevices []struct {
			Name, Model, Tran, Type string
			Size                    json.Number
			Rota                    any
		}
	}
	if json.Unmarshal([]byte(lb), &blk) == nil {
		for _, b := range blk.Blockdevices {
			if b.Type != "disk" || strings.HasPrefix(b.Name, "zram") || strings.HasPrefix(b.Name, "loop") {
				continue
			}
			sz, _ := b.Size.Float64()
			kind := "SSD"
			if r := fmt.Sprint(b.Rota); r == "true" || r == "1" {
				kind = "HDD"
			}
			if b.Tran == "nvme" {
				kind = "NVMe"
			}
			sp.Disks = append(sp.Disks, clean(fmt.Sprintf("%s · %.0f GB %s (%s)", strings.TrimSpace(b.Model), sz/1e9, kind, b.Name), 80))
		}
	}

	hy, _ := e.Run(5*time.Second, "hyprctl", "monitors", "-j")
	var mons []struct {
		Name, Make, Model string
		Width, Height     int
		RefreshRate       float64
		Scale             float64
	}
	if json.Unmarshal([]byte(hy), &mons) == nil {
		for _, m := range mons {
			sp.Displays = append(sp.Displays, clean(fmt.Sprintf("%s %s · %dx%d @ %.0f Hz · scale %.1f", m.Name, strings.TrimSpace(m.Make+" "+m.Model), m.Width, m.Height, m.RefreshRate, m.Scale), 100))
		}
	}

	for _, n := range e.List("/sys/class/net") {
		if n == "lo" || strings.HasPrefix(n, "veth") || strings.HasPrefix(n, "docker") || strings.HasPrefix(n, "br-") {
			continue
		}
		kind, extra := "wired", ""
		if e.Exists("/sys/class/net/" + n + "/wireless") {
			kind = "Wi-Fi"
			sp.Wireless = append(sp.Wireless, n)
		} else if spd := atoi(e.Read("/sys/class/net/" + n + "/speed")); spd > 0 {
			extra = fmt.Sprintf(" · link %d Mb/s", spd)
		}
		sp.Network = append(sp.Network, clean(n+" ("+kind+")"+extra, 60))
	}
	for _, b := range e.List("/sys/class/bluetooth") {
		if strings.HasPrefix(b, "hci") && !strings.Contains(b, ":") {
			sp.Wireless = append(sp.Wireless, "Bluetooth "+b)
		}
	}

	if usb, _ := e.Run(5*time.Second, "lsusb"); usb != "" {
		for _, l := range strings.Split(usb, "\n") {
			if m := reUSB.FindStringSubmatch(strings.TrimSpace(l)); m != nil && !strings.Contains(m[2], "root hub") {
				sp.USB = append(sp.USB, clean(m[1]+" "+m[2], 80))
			}
		}
		sort.Strings(sp.USB)
	}

	osr := e.Read("/etc/os-release")
	name := strings.Trim(field(strings.ReplaceAll(osr, "=", ":"), "PRETTY_NAME"), `"`)
	kern, _ := e.Run(2*time.Second, "uname", "-r")
	sp.System = clean(name+" · kernel "+strings.TrimSpace(kern), 100)
	return sp
}

func atoi(s string) int {
	n := 0
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// Text is the compact form the model reads.
func (s Specs) Text() string {
	var b strings.Builder
	w := func(k string, v ...string) {
		if len(v) > 0 && strings.TrimSpace(strings.Join(v, "")) != "" {
			fmt.Fprintf(&b, "  %s: %s\n", k, strings.Join(v, " | "))
		}
	}
	b.WriteString("ESPECIFICACIONES (leídas sin root; sin números de serie, MAC ni UUID):\n")
	w("Placa", s.Board)
	w("BIOS instalada", s.BIOS)
	w("CPU", s.CPU)
	w("Memoria", s.Memory)
	w("GPU", s.GPUs...)
	w("Discos", s.Disks...)
	w("Pantallas", s.Displays...)
	w("Red", s.Network...)
	w("Inalámbrico", s.Wireless...)
	w("USB", s.USB...)
	w("Sistema", s.System)
	return b.String()
}
