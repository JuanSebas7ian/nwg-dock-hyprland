package hwagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/hw"
)

// Pkg is one pending package update, with the day it was first seen waiting (so "how long has this security fix been
// waiting?" has an answer).
type Pkg struct {
	Name  string `json:"name"`
	From  string `json:"from"`
	To    string `json:"to"`
	Since int64  `json:"since"`
	Class string `json:"class"` // kernel | nvidia | firmware | graphics | boot | system | other
	Risky bool   `json:"risky"` // needs a reboot or can break the boot/graphics: always a click, never automatic
}

// FwUpdate is a firmware update fwupd offers. Only releases from the official LVFS remote with a verified payload are
// ever proposed; anything that touches the system firmware (BIOS/UEFI) is manual.
type FwUpdate struct {
	Device   string `json:"device"`
	Version  string `json:"version"`
	From     string `json:"from"`
	Summary  string `json:"summary"`
	Verified bool   `json:"verified"`
	System   bool   `json:"system"` // BIOS / UEFI / capsule: never from here
	Why      string `json:"why,omitempty"`
}

type Change struct {
	Key  string `json:"key"`
	From string `json:"from"`
	To   string `json:"to"`
	At   int64  `json:"at"`
}

type BiosInfo struct {
	Installed string `json:"installed"`
	Latest    string `json:"latest"`
	Date      string `json:"date"`
	Beta      bool   `json:"beta"`
	Newer     bool   `json:"newer"`
}

type Validation struct {
	At     int64    `json:"at"`
	OK     int      `json:"ok"`
	Warn   int      `json:"warn"`
	Fail   int      `json:"fail"`
	Items  []string `json:"items"`  // the failing and warning ones: "HW05 warn: title"
	Compat string   `json:"compat"` // ok | warn | blocked | unknown
	Lines  []string `json:"compatLines"`
}

type Tracking struct {
	At         int64             `json:"at"`
	Pending    []Pkg             `json:"pending"`
	Firmware   []FwUpdate        `json:"firmware"`
	Bios       BiosInfo          `json:"bios"`
	Versions   map[string]string `json:"versions"`
	Changes    []Change          `json:"changes"` // since the previous tracking run
	Validation *Validation       `json:"validation,omitempty"`
	Errors     []string          `json:"errors,omitempty"`
}

// Tracker keeps the state of drivers and firmware over time.
type Tracker struct {
	Env  Env
	Dir  string
	BIOS func() BiosInfo // replaceable: the real one asks the vendor's page through the widget's collector
}

func (t Tracker) path(n string) string { return filepath.Join(t.Dir, n) }

func (t Tracker) Load() (Tracking, bool) {
	var tr Tracking
	b, err := os.ReadFile(t.path("tracking.json"))
	if err != nil || json.Unmarshal(b, &tr) != nil {
		return Tracking{}, false
	}
	return tr, true
}

var classRules = []struct {
	re    *regexp.Regexp
	class string
	risky bool
}{
	{regexp.MustCompile(`^(linux|linux-lts|linux-zen|linux-headers|linux-lts-headers|dkms)$`), "kernel", true},
	{regexp.MustCompile(`^(lib32-)?(nvidia.*|opencl-nvidia|egl-wayland|libva-nvidia-driver|cuda|cudnn|nccl)$`), "nvidia", true},
	{regexp.MustCompile(`^(linux-firmware.*|amd-ucode|intel-ucode|fwupd)$`), "firmware", true},
	{regexp.MustCompile(`^(lib32-)?(mesa|vulkan-.*|libdrm|xf86-video-.*)$`), "graphics", false},
	{regexp.MustCompile(`^(limine.*|mkinitcpio.*|systemd.*|plymouth|cryptsetup|btrfs-progs|grub|efibootmgr)$`), "boot", true},
	{regexp.MustCompile(`^(glibc|pacman|openssl|sudo|openssh|bash|coreutils|util-linux|gnupg)$`), "system", false},
}

func classify(name string) (string, bool) {
	for _, r := range classRules {
		if r.re.MatchString(name) {
			return r.class, r.risky
		}
	}
	return "other", false
}

// Run refreshes everything. force bypasses the one-hour cache of `checkupdates`.
func (t Tracker) Run(force bool) Tracking {
	e := t.Env
	old, hadOld := t.Load()
	tr := Tracking{At: e.Now().Unix(), Versions: map[string]string{}, Pending: []Pkg{}, Firmware: []FwUpdate{}, Changes: []Change{}}
	since := map[string]int64{}
	for _, p := range old.Pending {
		since[p.Name+" "+p.To] = p.Since
	}

	if hadOld && !force && e.Now().Sub(time.Unix(old.At, 0)) < time.Hour && len(old.Errors) == 0 {
		tr.Pending = old.Pending
	} else {
		out, code := e.Run(120*time.Second, "checkupdates")
		switch code {
		case 0:
			for _, p := range hw.ParseCheckupdates(out) {
				n := fmt.Sprint(p["name"])
				cls, risky := classify(n)
				k := n + " " + fmt.Sprint(p["to"])
				sn := since[k]
				if sn == 0 {
					sn = tr.At
				}
				tr.Pending = append(tr.Pending, Pkg{Name: n, From: fmt.Sprint(p["from"]), To: fmt.Sprint(p["to"]), Since: sn, Class: cls, Risky: risky})
			}
		case 2: // nothing to update
		default:
			tr.Errors = append(tr.Errors, "checkupdates failed (offline or the database is locked)")
			tr.Pending = old.Pending
		}
	}
	sort.SliceStable(tr.Pending, func(i, j int) bool {
		if tr.Pending[i].Risky != tr.Pending[j].Risky {
			return tr.Pending[i].Risky
		}
		return tr.Pending[i].Name < tr.Pending[j].Name
	})

	// firmware: fwupd (exit 2 = nothing to update)
	if out, code := e.Run(30*time.Second, "fwupdmgr", "get-updates", "--json"); code == 0 {
		tr.Firmware = ParseFwupdUpdates(out)
	} else if code != 2 && code != -2 {
		tr.Errors = append(tr.Errors, "fwupd could not list updates")
	}

	if t.BIOS != nil {
		tr.Bios = t.BIOS()
	}
	if tr.Bios.Installed == "" {
		tr.Bios.Installed = clean(e.Read("/sys/class/dmi/id/bios_version"), 20)
	}

	t.versions(&tr)
	if hadOld {
		tr.Changes = diffVersions(old.Versions, tr.Versions, tr.At)
		for _, c := range tr.Changes {
			t.appendHistory(c)
		}
	}
	// a driver, kernel, firmware or microcode that changed since last time is validated right away
	if len(tr.Changes) > 0 || !hadOld {
		v := t.Validate()
		tr.Validation = &v
	} else if old.Validation != nil {
		tr.Validation = old.Validation
	}
	d, _ := json.Marshal(tr)
	agentkit.WriteFile(t.path("tracking.json"), d)
	return tr
}

var watched = []string{"linux", "nvidia-open-dkms", "nvidia-utils", "cuda", "linux-firmware", "amd-ucode", "intel-ucode", "mesa", "fwupd", "limine", "systemd", "mkinitcpio", "dkms"}

func (t Tracker) versions(tr *Tracking) {
	e := t.Env
	if out, code := e.Run(8*time.Second, "pacman", append([]string{"-Q"}, watched...)...); out != "" || code == 0 {
		for _, l := range strings.Split(out, "\n") {
			if p := strings.Fields(l); len(p) == 2 {
				tr.Versions[p[0]] = p[1]
			}
		}
	}
	if k, _ := e.Run(2*time.Second, "uname", "-r"); strings.TrimSpace(k) != "" {
		tr.Versions["running-kernel"] = strings.TrimSpace(k)
	}
	if v := e.Read("/sys/module/nvidia/version"); v != "" {
		tr.Versions["nvidia-loaded"] = v
	}
	for _, l := range strings.Split(e.Read("/proc/cpuinfo"), "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "microcode" {
			tr.Versions["microcode"] = strings.TrimSpace(v)
			break
		}
	}
	if b := tr.Bios.Installed; b != "" {
		tr.Versions["bios"] = b
	}
	if out, code := e.Run(20*time.Second, "fwupdmgr", "get-devices", "--json"); code == 0 {
		for k, v := range FwupdVersions(out) {
			tr.Versions["fw:"+k] = v
		}
	}
}

func diffVersions(old, cur map[string]string, at int64) []Change {
	var out []Change
	keys := make([]string, 0, len(cur))
	for k := range cur {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if o, ok := old[k]; ok && o != cur[k] {
			out = append(out, Change{Key: k, From: o, To: cur[k], At: at})
		}
	}
	return out
}

func (t Tracker) appendHistory(c Change) {
	_ = os.MkdirAll(t.Dir, 0o700)
	f, err := os.OpenFile(t.path("history.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(c)
	f.Write(append(b, '\n'))
}

// History returns the last n recorded version changes.
func (t Tracker) History(n int) []Change {
	b, err := os.ReadFile(t.path("history.jsonl"))
	if err != nil {
		return []Change{}
	}
	var out []Change
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c Change
		if json.Unmarshal([]byte(l), &c) == nil && c.Key != "" {
			out = append(out, c)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	if out == nil {
		out = []Change{}
	}
	return out
}

// ParseFwupdUpdates reads `fwupdmgr get-updates --json`. A release counts as verified only when it comes from the
// official LVFS remote and fwupd reports both the payload and the metadata as trusted; otherwise it is listed but
// never proposed.
func ParseFwupdUpdates(js string) []FwUpdate {
	var d struct {
		Devices []struct {
			Name, Plugin, Version string
			Flags                 []string
			Releases              []struct {
				Version, Summary, RemoteId string
				TrustFlags                 []string
			}
		}
	}
	out := []FwUpdate{}
	if json.Unmarshal([]byte(js), &d) != nil {
		return out
	}
	for _, dev := range d.Devices {
		for _, r := range dev.Releases {
			u := FwUpdate{Device: clean(dev.Name, 60), Version: clean(r.Version, 30), From: clean(dev.Version, 30), Summary: clean(r.Summary, 100)}
			trusted := map[string]bool{}
			for _, f := range r.TrustFlags {
				trusted[f] = true
			}
			u.Verified = r.RemoteId == "lvfs" && trusted["payload"] && trusted["metadata"]
			low := strings.ToLower(dev.Name + " " + dev.Plugin)
			for _, f := range dev.Flags {
				if f == "is-system-firmware" || f == "needs-shutdown" {
					u.System = true
				}
			}
			if strings.Contains(low, "uefi") || strings.Contains(low, "bios") || strings.Contains(low, "system firmware") || strings.Contains(low, "flashrom") {
				u.System = true
			}
			switch {
			case u.System:
				u.Why = "system firmware (BIOS/UEFI): flash it by hand, never from here"
			case !u.Verified:
				u.Why = "not from the official LVFS remote with a trusted payload: not proposed"
			}
			out = append(out, u)
			break // the first (newest) release per device
		}
	}
	return out
}

// FwupdVersions maps device name → firmware version from `fwupdmgr get-devices --json`.
func FwupdVersions(js string) map[string]string {
	var d struct {
		Devices []struct{ Name, Version string }
	}
	m := map[string]string{}
	if json.Unmarshal([]byte(js), &d) != nil {
		return m
	}
	for _, x := range d.Devices {
		if x.Name != "" && x.Version != "" {
			m[clean(x.Name, 40)] = clean(x.Version, 30)
		}
	}
	return m
}

// Validate runs the two read-only validators this machine already has: omarchy-hwcheck (drivers, firmware, conflicts,
// updates) and the compatibility preflight (would the pending update break something?).
func (t Tracker) Validate() Validation {
	e := t.Env
	v := Validation{At: e.Now().Unix(), Compat: "unknown", Items: []string{}, Lines: []string{}}
	if out, code := e.Run(60*time.Second, "omarchy-hwcheck", "--json"); code >= 0 {
		var r struct {
			Findings []struct{ ID, Level, Title string }
		}
		if json.Unmarshal([]byte(out), &r) == nil {
			for _, f := range r.Findings {
				switch f.Level {
				case "ok", "info":
					v.OK++
				case "warn":
					v.Warn++
					v.Items = append(v.Items, f.ID+" warn: "+clean(f.Title, 100))
				default:
					v.Fail++
					v.Items = append(v.Items, f.ID+" FAIL: "+clean(f.Title, 100))
				}
			}
		}
	}
	out, code := e.Run(90*time.Second, "/usr/local/lib/omarchy/omarchy-compat", "preflight")
	switch code {
	case 0:
		v.Compat = "ok"
	case 1:
		v.Compat = "warn"
	case 2:
		v.Compat = "blocked"
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "WARN") || strings.HasPrefix(l, "FAIL") || strings.HasPrefix(l, "BLOCK") {
			v.Lines = append(v.Lines, clean(l, 160))
		}
	}
	d, _ := json.Marshal(v)
	agentkit.WriteFile(t.path("validation.json"), d)
	return v
}

// Text is the tracking summary for the model.
func (tr Tracking) Text(now time.Time) string {
	var b strings.Builder
	age := now.Sub(time.Unix(tr.At, 0)).Round(time.Minute)
	fmt.Fprintf(&b, "SEGUIMIENTO DE DRIVERS Y FIRMWARE (hace %s):\n", age)
	if len(tr.Pending) == 0 {
		b.WriteString("  Paquetes pendientes: ninguno\n")
	} else {
		fmt.Fprintf(&b, "  Paquetes pendientes (%d; «delicado» = kernel, NVIDIA, firmware, arranque: siempre con clic y reinicio):\n", len(tr.Pending))
		for i, p := range tr.Pending {
			if i >= 14 {
				fmt.Fprintf(&b, "    … y %d más\n", len(tr.Pending)-i)
				break
			}
			days := int(now.Sub(time.Unix(p.Since, 0)).Hours() / 24)
			fmt.Fprintf(&b, "    %s %s → %s [%s%s] esperando %d días\n", p.Name, p.From, p.To, p.Class, map[bool]string{true: ", delicado", false: ""}[p.Risky], days)
		}
	}
	if len(tr.Firmware) == 0 {
		b.WriteString("  Firmware de fwupd (LVFS): nada pendiente\n")
	}
	for _, u := range tr.Firmware {
		fmt.Fprintf(&b, "  Firmware: %s %s → %s%s\n", u.Device, u.From, u.Version, map[bool]string{true: "", false: " — " + u.Why}[u.Why == ""])
	}
	bi := tr.Bios
	if bi.Installed != "" {
		fmt.Fprintf(&b, "  BIOS: instalada %s", bi.Installed)
		if bi.Latest != "" {
			fmt.Fprintf(&b, "; última publicada %s (%s%s)%s", bi.Latest, bi.Date, map[bool]string{true: ", beta", false: ""}[bi.Beta], map[bool]string{true: " → hay una más nueva; se instala SOLO a mano con EZ Flash", false: ""}[bi.Newer])
		}
		b.WriteString("\n")
	}
	for _, c := range tr.Changes {
		fmt.Fprintf(&b, "  CAMBIÓ desde el último seguimiento: %s %s → %s\n", c.Key, c.From, c.To)
	}
	if v := tr.Validation; v != nil {
		fmt.Fprintf(&b, "  Validación (hwcheck + compat, hace %s): %d bien, %d avisos, %d fallos; compatibilidad de la actualización: %s\n", now.Sub(time.Unix(v.At, 0)).Round(time.Minute), v.OK, v.Warn, v.Fail, v.Compat)
		for _, it := range first(v.Items, 6) {
			fmt.Fprintf(&b, "    %s\n", it)
		}
	}
	for _, e := range tr.Errors {
		fmt.Fprintf(&b, "  Aviso: %s\n", e)
	}
	return b.String()
}

// ---- accepted risks (config the user can read and edit)

func configPath() string { return filepath.Join(hw.ConfigDir(), "omarchy-hardware", "config.json") }

// AcceptedRisks lists the finding keys the user accepted.
func AcceptedRisks() []string {
	var c struct {
		Accepted []string `json:"securityAccepted"`
	}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c.Accepted
}

var keyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9:._-]{1,60}$`)

// SetAccepted adds or removes a key, keeping every other setting of the file.
func SetAccepted(key string, on bool) error {
	if !keyRe.MatchString(key) {
		return fmt.Errorf("not a finding key")
	}
	m := map[string]any{}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	var list []string
	for _, k := range AcceptedRisks() {
		if k != key {
			list = append(list, k)
		}
	}
	if on {
		list = append(list, key)
	}
	sort.Strings(list)
	m["securityAccepted"] = list
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = os.MkdirAll(filepath.Dir(configPath()), 0o755)
	agentkit.WriteFile(configPath(), b)
	return nil
}
