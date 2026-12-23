package hwagent

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

// Finding is one thing the scan found. Levels, text and fixes come from code; the model can explain them, never change
// or hide them.
type Finding struct {
	Code     string `json:"code"` // H1… (numbered per report, for the agent)
	Key      string `json:"key"`  // stable id ("cpu-vuln-tsa"): what "accept this risk" remembers
	Level    string `json:"level"`
	Title    string `json:"title"`
	Evidence string `json:"evidence"`
	Fix      string `json:"fix"`
	Accepted bool   `json:"accepted,omitempty"`
	Auto     bool   `json:"auto,omitempty"` // the autopilot fixes this one by itself (no root, reversible)
}

type SecReport struct {
	At       int64     `json:"at"`
	Deep     bool      `json:"deep"`
	Verdict  string    `json:"verdict"` // clean | attention | risk
	Findings []Finding `json:"findings"`
	Checked  []string  `json:"checked"`
	Partial  []string  `json:"partial,omitempty"`
}

var levelRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

// Security reads what the scan needs beyond Env: pending updates (from tracking), disk health, accepted risks and the
// known-USB baseline. All replaceable in tests.
type Security struct {
	Env      Env
	Pending  func() []Pkg
	Disks    func() []DiskHealth
	Dir      string // state dir
	Accepted func() []string
}

type DiskHealth struct {
	Name          string
	CriticalWarn  []string
	MediaErrors   int
	PercentUsed   int
	Spare, SpareT int
}

func (s Security) add(list *[]Finding, key, level, title, evidence, fix string) {
	*list = append(*list, Finding{Key: key, Level: level, Title: title, Evidence: agentkit.Clean(evidence, 220), Fix: agentkit.Clean(fix, 220)})
}

// sensitiveRe is the set of packages whose delay matters for security.
var sensitiveRe = regexp.MustCompile(`^(linux|linux-lts|linux-zen|linux-firmware.*|amd-ucode|intel-ucode|openssl|glibc|sudo|openssh|systemd|nvidia.*|mesa|libwebp|curl|gnupg|pacman|bash|libxml2|zlib|expat|firefox|chromium|google-chrome.*)$`)

// Scan runs every check. deep adds the slow ones (file integrity of critical packages). Nothing here writes to the
// system; the only file it writes is its own baseline of USB devices.
func (s Security) Scan(deep bool) SecReport {
	e := s.Env
	var f []Finding
	var checked, partial []string
	step := func(name string, fn func()) { checked = append(checked, name); fn() }

	step("CPU vulnerabilities", func() {
		for _, n := range e.List("/sys/devices/system/cpu/vulnerabilities") {
			v := e.Read("/sys/devices/system/cpu/vulnerabilities/" + n)
			switch {
			case strings.HasPrefix(v, "Vulnerable"):
				fix := "The CPU needs microcode that only a newer BIOS (AGESA) carries; the amd-ucode / intel-ucode package cannot supply it. Update the BIOS by hand (EZ Flash)."
				if !strings.Contains(v, "No microcode") {
					fix = "Update the kernel and microcode and reboot; check the kernel command line does not disable mitigations."
				}
				s.add(&f, "cpu-vuln-"+n, "high", "CPU vulnerable: "+n, v, fix)
			case strings.HasPrefix(v, "Unknown"):
				s.add(&f, "cpu-vuln-"+n, "low", "CPU vulnerability status unknown: "+n, v, "Update the kernel.")
			}
		}
	})
	step("kernel command line", func() {
		c := " " + e.Read("/proc/cmdline") + " "
		for _, bad := range []string{" mitigations=off ", " nopti ", " nospectre_v2 ", " nospec_store_bypass_disable ", " spectre_v2=off ", " tsx_async_abort=off "} {
			if strings.Contains(c, bad) {
				s.add(&f, "cmdline-"+strings.TrimSpace(bad), "high", "Kernel mitigation turned off", strings.TrimSpace(bad)+" is on the boot line", "Remove it from the kernel parameters (kernel-param.sh remove) unless it is deliberate.")
			}
		}
	})
	step("Secure Boot, lockdown, TPM", func() {
		var sb []byte
		for _, n := range e.List("/sys/firmware/efi/efivars") {
			if strings.HasPrefix(n, "SecureBoot-") {
				sb = e.Raw("/sys/firmware/efi/efivars/" + n)
			}
		}
		switch {
		case !e.Exists("/sys/firmware/efi"):
			s.add(&f, "boot-legacy", "low", "Booted in legacy BIOS mode", "no /sys/firmware/efi", "UEFI is needed for Secure Boot and a measured boot.")
		case len(sb) >= 5 && sb[4] == 0:
			s.add(&f, "secureboot", "medium", "Secure Boot is off", "SecureBoot variable = 0", "Enable it in the BIOS once the boot chain is signed (sbctl); until then someone with the whole PC can read the TPM-sealed disk key.")
		}
		if l := e.Read("/sys/kernel/security/lockdown"); strings.Contains(l, "[none]") {
			s.add(&f, "lockdown", "low", "Kernel lockdown is off", l, "Normally follows Secure Boot; third-party DKMS modules (NVIDIA) need it off or signed.")
		}
		if !e.Exists("/sys/class/tpm/tpm0") {
			s.add(&f, "no-tpm", "low", "No TPM found", "no /sys/class/tpm/tpm0", "Enable fTPM/PTT in the BIOS to seal the disk key.")
		}
	})
	step("disk encryption", func() {
		out, code := e.Run(8*time.Second, "lsblk", "-J", "-o", "NAME,TYPE,MOUNTPOINTS")
		if code != 0 {
			partial = append(partial, "lsblk")
			return
		}
		var t struct{ Blockdevices []map[string]any }
		_ = json.Unmarshal([]byte(out), &t)
		if !hasRootOnCrypt(t.Blockdevices, false) {
			s.add(&f, "no-luks-root", "high", "The system disk is not encrypted", "no LUKS container under /", "Anyone holding the disk can read it. Reinstall with encryption.")
		}
	})
	step("firewall and exposed ports", func() {
		fw, fwName := false, ""
		for _, u := range []string{"ufw", "nftables", "firewalld"} {
			if o, _ := e.Run(3*time.Second, "systemctl", "is-active", u); strings.TrimSpace(o) == "active" {
				fw, fwName = true, u
			}
		}
		if !fw {
			s.add(&f, "no-firewall", "high", "No firewall is running", "ufw, nftables and firewalld are inactive", "Enable ufw (default: deny incoming).")
		}
		out, code := e.Run(5*time.Second, "ss", "-tulnpH")
		if code != 0 {
			partial = append(partial, "ss")
			return
		}
		var risky, open []string
		for _, l := range strings.Split(out, "\n") {
			p := strings.Fields(l)
			if len(p) < 5 {
				continue
			}
			addr := p[4]
			i := strings.LastIndex(addr, ":")
			if i < 0 {
				continue
			}
			host, port := addr[:i], addr[i+1:]
			if strings.HasPrefix(host, "127.") || host == "[::1]" || strings.HasPrefix(host, "[::ffff:127.") || strings.HasPrefix(host, "127.0.0.53") {
				continue
			}
			if notExposed(p[0], host, port) {
				continue
			}
			tag := p[0] + "/" + port
			riskyHit := riskyPorts[port]
			if who := listener(l); who != "" {
				tag += " (" + who + ")"
			}
			open = append(open, tag)
			if riskyHit {
				risky = append(risky, tag)
			}
		}
		open = uniq(open)
		if len(risky) > 0 {
			s.add(&f, "ports-risky", "high", "Risky service listening on the network", strings.Join(uniq(risky), ", "), "Stop the service or block the port in the firewall.")
		}
		if len(open) > 0 {
			fix := "Fine if the firewall limits them to your LAN."
			ev := strings.Join(first(open, 14), ", ")
			if fw {
				ev += " · firewall: active (" + fwName + ")"
				fix = "A firewall is running, which normally keeps these to your LAN; `sudo ufw status` shows the exact rules. Stop the program if you do not use it."
			}
			s.add(&f, "ports-open", "info", fmt.Sprintf("%d ports listen beyond this PC", len(open)), ev, fix)
		}
	})
	step("SSH server", func() {
		active := false
		for _, u := range []string{"sshd", "ssh"} {
			if o, _ := e.Run(3*time.Second, "systemctl", "is-active", u); strings.TrimSpace(o) == "active" {
				active = true
			}
		}
		if !active {
			return
		}
		cfg := e.Read("/etc/ssh/sshd_config")
		for _, n := range e.List("/etc/ssh/sshd_config.d") {
			cfg += "\n" + e.Read("/etc/ssh/sshd_config.d/"+n)
		}
		low := strings.ToLower(cfg)
		switch {
		case regexp.MustCompile(`(?m)^\s*permitrootlogin\s+yes`).MatchString(low):
			s.add(&f, "ssh-root", "high", "SSH allows root login", "PermitRootLogin yes", "Set PermitRootLogin no.")
		case regexp.MustCompile(`(?m)^\s*passwordauthentication\s+yes`).MatchString(low):
			s.add(&f, "ssh-password", "high", "SSH accepts passwords", "PasswordAuthentication yes", "Use keys only: PasswordAuthentication no.")
		default:
			s.add(&f, "ssh-on", "medium", "An SSH server is running", "sshd is active", "Disable it (systemctl disable --now sshd) if you do not need remote access.")
		}
	})
	step("kernel and reboot", func() {
		r, _ := e.Run(2*time.Second, "uname", "-r")
		r = strings.TrimSpace(r)
		if r != "" && !e.Exists("/usr/lib/modules/"+r) {
			s.add(&f, "reboot-kernel", "medium", "The running kernel is not the installed one", "running "+r+", its modules are gone", "Reboot to run the kernel with the latest fixes.")
		}
	})
	step("microcode", func() {
		cpu := e.Read("/proc/cpuinfo")
		pkg := "amd-ucode"
		if strings.Contains(cpu, "GenuineIntel") {
			pkg = "intel-ucode"
		}
		if _, code := e.Run(3*time.Second, "pacman", "-Qq", pkg); code != 0 {
			s.add(&f, "no-ucode", "high", "CPU microcode package missing", pkg+" is not installed", "Install "+pkg+" and reboot.")
		}
	})
	step("pending security updates", func() {
		if s.Pending == nil {
			return
		}
		now := e.Now()
		for _, p := range s.Pending() {
			if !sensitiveRe.MatchString(p.Name) {
				continue
			}
			age := 0
			if p.Since > 0 {
				age = int(now.Sub(time.Unix(p.Since, 0)).Hours() / 24)
			}
			lvl := "low"
			switch {
			case age >= 14:
				lvl = "high"
			case age >= 5:
				lvl = "medium"
			}
			s.add(&f, "pending-"+p.Name, lvl, fmt.Sprintf("Update waiting for %d days: %s", age, p.Name), fmt.Sprintf("%s → %s", p.From, p.To), "Run the driver update (the agent can open it for you).")
		}
	})
	step("failed services", func() {
		for i, a := range [][]string{{"--failed", "--no-legend", "--plain"}, {"--user", "--failed", "--no-legend", "--plain"}} {
			scope := map[bool]string{true: "user-", false: ""}[i == 1]
			out, code := e.Run(5*time.Second, "systemctl", a...)
			if code != 0 {
				continue
			}
			n := 0
			for _, l := range strings.Split(out, "\n") {
				if p := strings.Fields(l); len(p) > 0 && n < 5 {
					s.add(&f, "failed-"+scope+p[0], "low", "A service failed: "+p[0], strings.Join(p[:min(len(p), 4)], " "), "journalctl -u "+p[0]+" shows why.")
					n++
				}
			}
		}
	})
	step("secrets file permissions", func() {
		for _, rel := range credFiles {
			if m, _ := filepath.Glob(filepath.Join(e.Home, rel)); len(m) > 0 {
				for _, p := range m {
					if st, err := e.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o077 != 0 {
						s.add(&f, "perm-"+rel, "medium", "A credentials file is readable by others", fmt.Sprintf("%s mode %o", "~/"+strings.TrimPrefix(p, e.Home+"/"), st.Mode().Perm()), "chmod 600 on it.")
					}
				}
			}
		}
		if st, err := e.Stat(filepath.Join(e.Home, ".ssh")); err == nil && st.IsDir() && st.Mode().Perm()&0o077 != 0 {
			s.add(&f, "perm-ssh-dir", "medium", "~/.ssh is open to others", fmt.Sprintf("mode %o", st.Mode().Perm()), "chmod 700 ~/.ssh.")
		}
	})
	step("Bluetooth exposure", func() {
		c := e.Read(filepath.Join(e.Home, ".config/bt-autopower.conf"))
		for _, k := range []string{"DISCOVERABLE", "PAIRABLE"} {
			if regexp.MustCompile(`(?m)^` + k + `=("?)yes`).MatchString(c) {
				s.add(&f, "bt-"+strings.ToLower(k), "medium", "Bluetooth is "+strings.ToLower(k)+" all the time", k+"=yes in bt-autopower.conf", "Set it to no; turn it on only while pairing.")
			}
		}
	})
	step("new USB devices", func() { f = append(f, s.usbFindings()...) })
	step("disk health (SMART)", func() {
		if s.Disks == nil {
			return
		}
		for _, d := range s.Disks() {
			switch {
			case len(d.CriticalWarn) > 0:
				s.add(&f, "smart-crit-"+d.Name, "critical", "Disk reports a critical warning: "+d.Name, strings.Join(d.CriticalWarn, ", "), "Back up now and replace the disk.")
			case d.MediaErrors > 0:
				s.add(&f, "smart-media-"+d.Name, "high", "Disk has media errors: "+d.Name, fmt.Sprintf("%d errors", d.MediaErrors), "Back up and watch it; plan a replacement.")
			case d.SpareT > 0 && d.Spare > 0 && d.Spare < d.SpareT:
				s.add(&f, "smart-spare-"+d.Name, "high", "Disk spare capacity below threshold: "+d.Name, fmt.Sprintf("%d%% < %d%%", d.Spare, d.SpareT), "Replace the disk.")
			case d.PercentUsed >= 80:
				s.add(&f, "smart-wear-"+d.Name, "medium", "Disk is worn: "+d.Name, fmt.Sprintf("%d%% of its life used", d.PercentUsed), "Plan a replacement.")
			}
		}
	})
	step("firmware security (fwupd HSI)", func() {
		out, code := e.Run(25*time.Second, "fwupdmgr", "security", "--json")
		if code != 0 && out == "" {
			partial = append(partial, "fwupd security")
			return
		}
		f = append(f, hsiFindings(out)...)
	})
	if deep {
		step("integrity of critical packages", func() {
			out, code := e.Run(60*time.Second, "pacman", "-Qkq", "linux", "glibc", "sudo", "openssh", "openssl", "systemd", "pacman", "bash", "coreutils", "util-linux", "shadow")
			if code == -1 {
				partial = append(partial, "pacman -Qk (timeout)")
				return
			}
			var bad []string
			for _, l := range strings.Split(out, "\n") {
				l = strings.TrimSpace(l)
				if l == "" || strings.Contains(l, " /etc/") || strings.Contains(l, "(Permissions mismatch)") && !strings.Contains(l, "/usr/bin/") {
					continue
				}
				if strings.Contains(l, "(Size mismatch)") || strings.Contains(l, "(MD5 checksum mismatch)") || strings.Contains(l, "(SHA256 checksum mismatch)") || strings.Contains(l, "No such file") {
					bad = append(bad, l)
				}
			}
			if len(bad) > 0 {
				s.add(&f, "pkg-integrity", "critical", "Files of critical packages differ from the package", strings.Join(first(bad, 4), "; "), "Reinstall the packages from the official repositories and check the machine for tampering.")
			}
		})
	}

	accepted := map[string]bool{}
	if s.Accepted != nil {
		for _, k := range s.Accepted() {
			accepted[k] = true
		}
	}
	for i := range f {
		if accepted[f[i].Key] && f[i].Level != "critical" { // a critical finding can never be accepted away
			f[i].Accepted, f[i].Level = true, "info"
		}
	}
	sort.SliceStable(f, func(i, j int) bool {
		if levelRank[f[i].Level] != levelRank[f[j].Level] {
			return levelRank[f[i].Level] < levelRank[f[j].Level]
		}
		return f[i].Key < f[j].Key
	})
	verdict := "clean"
	for i := range f {
		f[i].Code = fmt.Sprintf("H%d", i+1)
		f[i].Auto = AutoFixable(f[i].Key)
		switch f[i].Level {
		case "critical", "high":
			verdict = "risk"
		case "medium":
			if verdict != "risk" {
				verdict = "attention"
			}
		}
	}
	if f == nil {
		f = []Finding{}
	}
	return SecReport{At: e.Now().Unix(), Deep: deep, Verdict: verdict, Findings: f, Checked: checked, Partial: partial}
}

var riskyPorts = map[string]bool{"21": true, "23": true, "69": true, "111": true, "135": true, "139": true, "445": true, "512": true, "513": true, "514": true, "2049": true, "3389": true, "5900": true, "5901": true}

var credFiles = []string{".config/rclone/rclone.conf", ".config/omarchy-google/*.json", ".config/omarchy-spotify/token.json", ".config/omarchy-backup/.env", ".config/omarchy-backup/restic-password", ".ssh/id_*", ".netrc", ".config/spotify-player/*.json"}

func hasRootOnCrypt(devs []map[string]any, underCrypt bool) bool {
	for _, d := range devs {
		isCrypt := underCrypt || d["type"] == "crypt"
		if mp, ok := d["mountpoints"].([]any); ok {
			for _, x := range mp {
				if x == "/" && isCrypt {
					return true
				}
			}
		}
		if ch, ok := d["children"].([]any); ok {
			var sub []map[string]any
			for _, c := range ch {
				if cm, ok := c.(map[string]any); ok {
					sub = append(sub, cm)
				}
			}
			if hasRootOnCrypt(sub, isCrypt) {
				return true
			}
		}
	}
	return false
}

// hsiFindings turns fwupd's host security attributes into findings, skipping the ones other checks already cover.
func hsiFindings(js string) []Finding {
	var d struct {
		SecurityAttributes []struct {
			AppstreamId string
			HsiResult   string
			Name        string
			Summary     string
			Flags       []string
		}
	}
	if json.Unmarshal([]byte(js), &d) != nil {
		return nil
	}
	covered := map[string]bool{"org.fwupd.hsi.Uefi.SecureBoot": true, "org.fwupd.hsi.Kernel.Lockdown": true, "org.fwupd.hsi.Kernel.Swap": true, "org.fwupd.hsi.Kernel.Tainted": true, "org.fwupd.hsi.SuspendToIdle": true, "org.fwupd.hsi.SuspendToRam": true}
	var out []Finding
	for _, a := range d.SecurityAttributes {
		bad := a.HsiResult == "not-enabled" || a.HsiResult == "not-locked" || a.HsiResult == "not-valid" || a.HsiResult == "invalid" || a.HsiResult == "not-found"
		if !bad || covered[a.AppstreamId] {
			continue
		}
		fix := "Check the BIOS setting."
		for _, fl := range a.Flags {
			if fl == "action-contact-oem" {
				fix = "Only the motherboard maker can change this (BIOS update)."
			}
		}
		out = append(out, Finding{Key: "hsi-" + strings.ToLower(strings.TrimPrefix(a.AppstreamId, "org.fwupd.hsi.")), Level: "low", Title: "Firmware security: " + a.Name, Evidence: agentkit.Clean(a.Summary+" — "+a.HsiResult, 200), Fix: fix})
	}
	return out
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range in {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func first(in []string, n int) []string {
	if len(in) > n {
		return in[:n]
	}
	return in
}

// ---- USB baseline: a device that was not there before is reported until you trust it

type usbDev struct{ ID, Name string }

func (s Security) usbNow() []usbDev {
	var out []usbDev
	for _, n := range s.Env.List("/sys/bus/usb/devices") {
		if strings.Contains(n, ":") { // interfaces
			continue
		}
		base := "/sys/bus/usb/devices/" + n + "/"
		v, p := s.Env.Read(base+"idVendor"), s.Env.Read(base+"idProduct")
		if v == "" || p == "" || (v == "1d6b") { // root hubs
			continue
		}
		name := agentkit.Clean(s.Env.Read(base+"manufacturer")+" "+s.Env.Read(base+"product"), 60)
		out = append(out, usbDev{v + ":" + p, name})
	}
	return out
}

func (s Security) usbPath() string { return filepath.Join(s.Dir, "usb-baseline.json") }

func (s Security) usbBaseline() (map[string]string, bool) {
	var m map[string]string
	b, err := os.ReadFile(s.usbPath())
	if err != nil || json.Unmarshal(b, &m) != nil {
		return nil, false
	}
	return m, true
}

func (s Security) usbFindings() []Finding {
	now := s.usbNow()
	base, ok := s.usbBaseline()
	if !ok { // first scan: everything present now is the baseline
		m := map[string]string{}
		for _, d := range now {
			m[d.ID] = d.Name
		}
		d, _ := json.Marshal(m)
		agentkit.WriteFile(s.usbPath(), d)
		return nil
	}
	var out []Finding
	for _, d := range now {
		if _, known := base[d.ID]; known {
			continue
		}
		lvl := "low"
		if regexp.MustCompile(`(?i)keyboard|teclado|hid|mouse|rubber|ducky|bad|digispark|arduino|pico|teensy|flipper`).MatchString(d.Name) {
			lvl = "medium"
		}
		out = append(out, Finding{Key: "usb-new:" + d.ID, Level: lvl, Title: "A USB device you had not used before: " + d.ID, Evidence: d.Name, Fix: "If it is yours, trust it (the agent can propose it); a keyboard you do not recognise can type commands for an attacker."})
	}
	return out
}

// TrustUSB adds a device to the baseline (what "I recognise it" means).
func (s Security) TrustUSB(id string) error {
	if !regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{4}$`).MatchString(id) {
		return fmt.Errorf("not a USB id")
	}
	base, _ := s.usbBaseline()
	if base == nil {
		base = map[string]string{}
	}
	for _, d := range s.usbNow() {
		if d.ID == id {
			base[id] = d.Name
			b, _ := json.Marshal(base)
			agentkit.WriteFile(s.usbPath(), b)
			return nil
		}
	}
	return fmt.Errorf("that device is not connected now")
}

var userRe = regexp.MustCompile(`users:\(\("([A-Za-z0-9._+-]{1,30})"`)

// listener is the program that owns a socket, from the `users:(("name",pid=…))` column of `ss -p` ("" when ss cannot say).
func listener(line string) string {
	if m := userRe.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

// notExposed: sockets that listen on this machine but are not a service offered to the network. Multicast groups (mDNS
// joins), the DHCPv6 client on its link-local address, and the gateway address of a container bridge (172.16/12, ".1":
// Docker and compose networks) are not exposure.
func notExposed(proto, host, port string) bool {
	// ss writes a link-local address as "[fe80::1]%eno1" (zone after the bracket); accept "[fe80::1%eno1]" too
	h := strings.TrimPrefix(host, "[")
	if i := strings.IndexAny(h, "]%"); i >= 0 {
		h = h[:i]
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	if ip.IsMulticast() {
		return true
	}
	if proto == "udp" && port == "546" && ip.IsLinkLocalUnicast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31 && v4[3] == 1 {
		return true
	}
	return false
}
