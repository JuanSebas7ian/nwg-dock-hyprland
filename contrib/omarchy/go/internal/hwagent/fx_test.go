package hwagent

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"omarchy/internal/agentkit"
)

var t0 = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

type fakeInfo struct {
	fs.FileInfo
	mode os.FileMode
}

func (f fakeInfo) Mode() os.FileMode { return f.mode }
func (f fakeInfo) IsDir() bool       { return f.mode.IsDir() }

// fx is a machine in memory: files, command outputs, and a record of every command and terminal launch.
type fx struct {
	t       *testing.T
	files   map[string]string
	modes   map[string]os.FileMode
	cmds    map[string]string // "name arg arg" -> output
	codes   map[string]int
	ran     []string
	termRun []string
	fixRan  []string
	fixCode int
	termErr error
	now     time.Time
	dir     string
	prompts []string
	reply   string
	env     Env
	ag      *Agent
}

func newFx(t *testing.T, reply string) *fx {
	x := &fx{t: t, files: map[string]string{}, modes: map[string]os.FileMode{}, cmds: map[string]string{}, codes: map[string]int{}, now: t0, dir: t.TempDir(), reply: reply}
	home := t.TempDir()
	x.env = Env{
		Home: home, Now: func() time.Time { return x.now },
		Run: func(_ time.Duration, name string, args ...string) (string, int) {
			if err := Allowed(name, args); err != nil {
				x.ran = append(x.ran, "REFUSED "+name+" "+strings.Join(args, " "))
				return "", -2
			}
			k := strings.TrimSpace(name + " " + strings.Join(args, " "))
			x.ran = append(x.ran, k)
			return x.cmds[k], x.codes[k]
		},
		Read: func(p string) string { return strings.TrimSpace(x.files[p]) },
		Raw:  func(p string) []byte { return []byte(x.files[p]) },
		List: func(p string) []string {
			seen := map[string]bool{}
			var out []string
			for f := range x.files {
				if strings.HasPrefix(f, p+"/") {
					n := strings.SplitN(strings.TrimPrefix(f, p+"/"), "/", 2)[0]
					if !seen[n] {
						seen[n] = true
						out = append(out, n)
					}
				}
			}
			sort.Strings(out)
			return out
		},
		Exists: func(p string) bool {
			if _, ok := x.files[p]; ok {
				return true
			}
			for f := range x.files {
				if strings.HasPrefix(f, p+"/") {
					return true
				}
			}
			return false
		},
		Stat: func(p string) (os.FileInfo, error) {
			if m, ok := x.modes[p]; ok {
				return fakeInfo{mode: m}, nil
			}
			return nil, os.ErrNotExist
		},
		Lstat: os.Lstat, Chmod: os.Chmod,
		Fix: func(name string, args ...string) (string, int) {
			if AllowedFix(name, args) != nil {
				x.fixRan = append(x.fixRan, "REFUSED "+name+" "+strings.Join(args, " "))
				return "", -2
			}
			x.fixRan = append(x.fixRan, name+" "+strings.Join(args, " "))
			return "", x.fixCode
		},
		Terminal: func(c string) error {
			if x.termErr != nil {
				return x.termErr
			}
			x.termRun = append(x.termRun, c)
			return nil
		},
	}
	x.healthy()
	x.ag = &Agent{Env: x.env, Dir: x.dir, Cfg: agentkit.WidgetCfg{MaxAsksPerDay: 50}, Model: agentkit.Model{Name: "test"}}
	x.ag.Trk = Tracker{Env: x.env, Dir: x.dir}
	x.ag.Sec = Security{Env: x.env, Dir: x.dir, Pending: func() []Pkg { tr, _ := x.ag.Trk.Load(); return tr.Pending }, Accepted: func() []string { return AcceptedRisksFn() }}
	x.ag.SpecsFn = func() Specs { return Specs{Board: "TestBoard", CPU: "TestCPU 6 cores"} }
	x.ag.Call = func(_ context.Context, m []agentkit.Message) (string, error) {
		x.prompts = append(x.prompts, m[len(m)-1].Content)
		return x.reply, nil
	}
	return x
}

// AcceptedRisksFn is replaced by tests that need accepted risks; the default reads nothing.
var AcceptedRisksFn = func() []string { return nil }

// healthy sets the machine to a state with no findings at all.
func (x *fx) healthy() {
	x.files["/proc/cmdline"] = "root=/dev/mapper/root quiet"
	x.files["/sys/firmware/efi/efivars/SecureBoot-8be4df61"] = "\x06\x00\x00\x00\x01"
	x.files["/sys/kernel/security/lockdown"] = "none [integrity] confidentiality"
	x.files["/sys/class/tpm/tpm0/x"] = "1"
	x.files["/sys/devices/system/cpu/vulnerabilities/meltdown"] = "Not affected"
	x.files["/sys/devices/system/cpu/vulnerabilities/tsa"] = "Mitigation: Clear CPU buffers"
	x.files["/proc/cpuinfo"] = "model name : AMD Ryzen 5 9600X\nmicrocode : 0xb404035\n"
	x.files["/usr/lib/modules/7.3.6-arch1-2/x"] = "1"
	x.cmds["uname -r"] = "7.3.6-arch1-2\n"
	x.cmds["lsblk -J -o NAME,TYPE,MOUNTPOINTS"] = `{"blockdevices":[{"name":"nvme0n1","type":"disk","children":[{"name":"root","type":"crypt","mountpoints":["/"]}]}]}`
	x.cmds["systemctl is-active ufw"] = "active\n"
	x.cmds["systemctl is-active nftables"] = "inactive\n"
	x.cmds["systemctl is-active firewalld"] = "inactive\n"
	x.cmds["systemctl is-active sshd"] = "inactive\n"
	x.cmds["systemctl is-active ssh"] = "inactive\n"
	x.cmds["ss -tulnpH"] = "udp UNCONN 0 0 127.0.0.1:323 0.0.0.0:*\n"
	x.cmds["pacman -Qq amd-ucode"] = "amd-ucode\n"
	x.cmds["fwupdmgr security --json"] = `{"SecurityAttributes":[]}`
	x.cmds["checkupdates"] = ""
	x.codes["checkupdates"] = 2
	x.codes["fwupdmgr get-updates --json"] = 2
	x.cmds["omarchy-hwcheck --json"] = `{"findings":[{"id":"HW01","level":"ok","title":"fine"}]}`
	x.cmds["/usr/local/lib/omarchy/omarchy-compat preflight"] = "OK C01 fine\n"
}

func (x *fx) scan() SecReport {
	x.ag.Sec.Dir = x.dir
	return x.ag.Sec.Scan(false)
}

func find(r SecReport, key string) *Finding {
	for i := range r.Findings {
		if r.Findings[i].Key == key {
			return &r.Findings[i]
		}
	}
	return nil
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var _ = errors.New
var _ = filepath.Join

func timeDays(n int) (d time.Duration) { return time.Duration(n) * 24 * time.Hour }
