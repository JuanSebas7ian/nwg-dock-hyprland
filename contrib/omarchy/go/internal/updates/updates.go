// Package updates is the automatic update check behind the Drivers tab: it
// decides what is worth telling the user and remembers what it already said.
//
// Nothing here changes the system. Applying updates needs root. By default the
// automatic part is: check, judge the risk, notify once, one click to open the
// update in a terminal (omarchy update asks for the password there).
//
// Opt-in: a root-owned helper (omarchy-autoupdate, see contrib/omarchy/autoupdate)
// can install LOW-RISK packages by itself. It never runs anything of the user's
// and skips everything delicate (kernel, NVIDIA, firmware, boot, Omarchy...);
// this package only reads what it left (AutoStatus) to tell the user.
package updates

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"omarchy/internal/drivers"
)

// Config is ~/.config/omarchy-drivers/config.json.
type Config struct {
	AutoCheck     bool `json:"autoCheck"`     // the watcher checks by itself
	IntervalHours int  `json:"intervalHours"` // between checks (1..168)
	Notify        bool `json:"notify"`        // desktop notification
	RemindDays    int  `json:"remindDays"`    // repeat the same notice after N days (0 = never)
}

// DefaultConfig is what a fresh install uses.
func DefaultConfig() Config {
	return Config{AutoCheck: true, IntervalHours: 6, Notify: true, RemindDays: 3}
}

// Clamp keeps a hand-edited config usable.
func (c Config) Clamp() Config {
	if c.IntervalHours < 1 {
		c.IntervalHours = 1
	}
	if c.IntervalHours > 168 {
		c.IntervalHours = 168
	}
	if c.RemindDays < 0 {
		c.RemindDays = 0
	}
	if c.RemindDays > 60 {
		c.RemindDays = 60
	}
	return c
}

// Risk is the compatibility verdict for the pending update.
const (
	RiskOK      = "ok"      // nothing breaks the drivers
	RiskWarn    = "warn"    // things to do afterwards (reboot, restart shell)
	RiskBlocked = "blocked" // the update would break something: do not apply yet
	RiskUnknown = "unknown" // could not be evaluated (offline)
)

// RiskFromCode maps the exit code of compat.Preflight.
func RiskFromCode(code int) string {
	switch code {
	case 0:
		return RiskOK
	case 1:
		return RiskWarn
	case 2:
		return RiskBlocked
	}
	return RiskUnknown
}

// Where the root helper (omarchy-autoupdate) keeps its result and where it lives.
const (
	AutoStatusPath = "/var/lib/omarchy/autoupdate/status.json"
	AutoHelperPath = "/usr/local/lib/omarchy/omarchy-autoupdate"
)

// AutoStatus is what the root helper wrote after its last run.
type AutoStatus struct {
	Mode          string   `json:"mode"`   // "safe" (on) or "off"
	Result        string   `json:"result"` // off, none, skipped, needs-approval, applied, failed, dry-run
	Reason        string   `json:"reason"`
	At            int64    `json:"at"`
	RunID         string   `json:"runId"`
	DryRun        bool     `json:"dryRun"`
	Packages      []string `json:"packages"`
	NeedsApproval []string `json:"needsApproval"`
	Snapshot      any      `json:"snapshot"`
}

// LoadAuto reads the helper's status (nil if it is not installed or never ran).
func LoadAuto(path string) *AutoStatus {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var a AutoStatus
	if json.Unmarshal(b, &a) != nil || a.RunID == "" && a.Result == "" {
		return nil
	}
	return &a
}

// AutoInstalled says whether the root helper is installed.
func AutoInstalled() bool {
	st, err := os.Stat(AutoHelperPath)
	return err == nil && !st.IsDir()
}

// Pkg is a pending package.
type Pkg struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

// State is ~/.local/state/omarchy-drivers/auto.json.
type State struct {
	CheckedAt    int64       `json:"checkedAt"`
	Total        int         `json:"total"`
	DriverPkgs   int         `json:"driverPkgs"`
	Omarchy      *Pkg        `json:"omarchy,omitempty"`
	Kernel       *Pkg        `json:"kernel,omitempty"`
	NVIDIA       *Pkg        `json:"nvidia,omitempty"`
	Reboot       bool        `json:"reboot"`
	Risk         string      `json:"risk"`
	RiskLines    []string    `json:"riskLines,omitempty"`
	Signature    string      `json:"signature"`
	NotifiedSig  string      `json:"notifiedSig,omitempty"`
	NotifiedAt   int64       `json:"notifiedAt,omitempty"`
	NotifiedBoot string      `json:"notifiedBoot,omitempty"`
	Auto         *AutoStatus `json:"auto,omitempty"`
	AutoNotified string      `json:"autoNotified,omitempty"` // runId of the automatic run already announced
	Error        string      `json:"error,omitempty"`
	LastOKCheck  int64       `json:"lastOkCheck,omitempty"`
	BootID       string      `json:"bootId,omitempty"`
}

// Signature identifies a set of pending updates: same set, same signature,
// so the user is told once and not at every check.
func Signature(pk []Pkg) string {
	l := make([]string, 0, len(pk))
	for _, p := range pk {
		l = append(l, p.Name+"="+p.To)
	}
	sort.Strings(l)
	h := sha256.Sum256([]byte(strings.Join(l, "\n")))
	return hex.EncodeToString(h[:8])
}

// Notice is a desktop notification to show.
type Notice struct {
	Title, Body string
	Critical    bool
	Action      bool // offer the "Update now" button
}

// Decide says whether to notify. prev is the state before this check and cur
// the new one (Signature, Total, Risk, Reboot, BootID already filled in).
func Decide(prev, cur State, cfg Config, now time.Time) (*Notice, State) {
	next := cur
	next.NotifiedSig, next.NotifiedAt, next.NotifiedBoot = prev.NotifiedSig, prev.NotifiedAt, prev.NotifiedBoot
	next.AutoNotified = prev.AutoNotified
	// What the root helper did by itself is told once per run, whatever the network says now.
	if a := cur.Auto; a != nil && a.Mode == "safe" && !a.DryRun && a.RunID != "" && a.RunID != prev.AutoNotified {
		var an *Notice
		switch a.Result {
		case "applied":
			an = &Notice{Title: fmt.Sprintf("%d packages updated automatically", len(a.Packages)), Body: a.Reason + autoSnapshot(a)}
		case "failed":
			an = &Notice{Title: "Automatic update failed", Body: a.Reason, Critical: true}
		}
		if an != nil {
			next.AutoNotified = a.RunID
			return an, next
		}
	}
	if cur.Error != "" || cur.Risk == RiskUnknown {
		return nil, next // never raise an alarm because the network was down
	}
	if cur.Total == 0 {
		next.NotifiedSig, next.NotifiedAt = "", 0
	}
	var n *Notice
	if cur.Total > 0 {
		isNew := cur.Signature != prev.NotifiedSig
		remind := cfg.RemindDays > 0 && prev.NotifiedAt > 0 && now.Sub(time.Unix(prev.NotifiedAt, 0)) >= time.Duration(cfg.RemindDays)*24*time.Hour
		if isNew || remind {
			n = &Notice{Title: headline(cur), Body: body(cur), Critical: cur.Risk == RiskBlocked, Action: cur.Risk != RiskBlocked}
			next.NotifiedSig, next.NotifiedAt = cur.Signature, now.Unix()
		}
	}
	if n == nil && cur.Reboot && cur.BootID != "" && cur.BootID != prev.NotifiedBoot {
		n = &Notice{Title: "Reboot to load the new drivers", Body: "The running kernel or NVIDIA module is older than the installed one."}
		next.NotifiedBoot = cur.BootID
	}
	return n, next
}

func autoSnapshot(a *AutoStatus) string {
	switch v := a.Snapshot.(type) {
	case float64:
		return fmt.Sprintf(" · snapshot #%d to go back", int(v))
	case string:
		if v != "" {
			return " · snapshot #" + v + " to go back"
		}
	}
	return ""
}

func headline(s State) string {
	switch {
	case s.Risk == RiskBlocked:
		return fmt.Sprintf("%d updates: do not apply yet", s.Total)
	case s.Kernel != nil || s.NVIDIA != nil:
		return fmt.Sprintf("%d updates, including the kernel or NVIDIA", s.Total)
	}
	return fmt.Sprintf("%d updates available", s.Total)
}

func body(s State) string {
	var p []string
	if s.Omarchy != nil {
		p = append(p, "Omarchy "+s.Omarchy.From+" → "+s.Omarchy.To)
	}
	if s.Kernel != nil {
		p = append(p, "kernel "+s.Kernel.To)
	}
	if s.NVIDIA != nil {
		p = append(p, "NVIDIA "+s.NVIDIA.To)
	}
	if s.DriverPkgs > 0 {
		p = append(p, fmt.Sprintf("%d driver packages", s.DriverPkgs))
	}
	if a := s.Auto; a != nil && a.Mode == "safe" && a.Result == "needs-approval" && len(a.NeedsApproval) > 0 {
		list := a.NeedsApproval
		more := ""
		if len(list) > 4 {
			list, more = list[:4], fmt.Sprintf(" +%d", len(a.NeedsApproval)-4)
		}
		p = append(p, "automatic update skipped, needs your approval: "+strings.Join(list, ", ")+more)
	}
	switch s.Risk {
	case RiskOK:
		p = append(p, "compatibility check: OK")
	case RiskWarn:
		p = append(p, "compatibility check: OK, with things to do afterwards")
	case RiskBlocked:
		p = append(p, "compatibility check: it would break something")
		for i, l := range s.RiskLines {
			if i >= 2 {
				break
			}
			p = append(p, l)
		}
	}
	return strings.Join(p, " · ")
}

// FromEnv builds the part of a State that comes from the system.
func FromEnv(st drivers.Status, e drivers.Env, now time.Time) State {
	s := State{CheckedAt: now.Unix(), Total: st.TotalUpdates, DriverPkgs: st.TotalUpdates - len(st.OtherUpdates),
		Reboot: st.State == "reboot", Risk: RiskUnknown}
	var all []Pkg
	for _, u := range e.Updates {
		p := Pkg{Name: u.Name, From: u.Installed, To: u.Available}
		all = append(all, p)
		pp := p
		switch u.Name {
		case "omarchy":
			s.Omarchy = &pp
		case "linux":
			s.Kernel = &pp
		case "nvidia-open-dkms":
			s.NVIDIA = &pp
		}
	}
	s.Signature = Signature(all)
	if e.UpdatesError != "" {
		s.Error = e.UpdatesError
	}
	return s
}

// Paths.
func ConfigPath(home string) string {
	return filepath.Join(home, ".config", "omarchy-drivers", "config.json")
}
func StatePath(home string) string {
	return filepath.Join(home, ".local", "state", "omarchy-drivers", "auto.json")
}

// LoadConfig reads the config, filling what is missing with the defaults.
func LoadConfig(path string) Config {
	c := DefaultConfig()
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c.Clamp()
}

// SaveConfig writes the config atomically.
func SaveConfig(path string, c Config) error { return writeJSON(path, c.Clamp()) }

// LoadState reads the state (zero value if none).
func LoadState(path string) State {
	var s State
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// SaveState writes the state atomically.
func SaveState(path string, s State) error { return writeJSON(path, s) }

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Set changes one config key from text ("autoCheck on", "intervalHours 12").
func Set(c Config, key, val string) (Config, error) {
	on := val == "1" || val == "on" || val == "true" || val == "yes"
	if !on && val != "0" && val != "off" && val != "false" && val != "no" {
		on = false
	}
	num := func() (int, error) {
		var n int
		if _, err := fmt.Sscanf(val, "%d", &n); err != nil {
			return 0, fmt.Errorf("%s needs a number, got %q", key, val)
		}
		return n, nil
	}
	switch key {
	case "autoCheck":
		c.AutoCheck = on
	case "notify":
		c.Notify = on
	case "intervalHours":
		n, err := num()
		if err != nil {
			return c, err
		}
		c.IntervalHours = n
	case "remindDays":
		n, err := num()
		if err != nil {
			return c, err
		}
		c.RemindDays = n
	default:
		return c, fmt.Errorf("unknown setting %q (autoCheck, notify, intervalHours, remindDays)", key)
	}
	return c.Clamp(), nil
}
