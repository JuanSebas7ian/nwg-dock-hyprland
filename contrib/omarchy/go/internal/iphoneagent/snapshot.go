package iphoneagent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

func clean(s string, n int) string { return agentkit.Clean(s, n) }

var udidRe = regexp.MustCompile(`^[0-9A-Fa-f-]{24,40}$`)

type Area struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Hint  string `json:"hint,omitempty"`
}

type App struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Dev is one device the widget knows. Code is what the model sees (D1, D2…): never the UDID, never the name.
type Dev struct {
	Code        string `json:"code"`
	UDID        string `json:"-"`
	Class       string `json:"class"` // iPhone | iPad
	Model       string `json:"model"`
	IOS         string `json:"ios"`
	Connected   bool   `json:"connected"`
	Trusted     bool   `json:"trusted"`
	Unreachable bool   `json:"unreachable"`
	Battery     int    `json:"battery"` // -1 unknown
	Charging    bool   `json:"charging"`
	Total       int64  `json:"total"`
	Free        int64  `json:"free"`
	Encrypted   string `json:"encrypted"` // yes | no | unknown

	Running map[string]bool `json:"running"` // import | backup | drive | safe | free

	BackupTime  time.Time `json:"backupTime"`
	BackupOK    bool      `json:"backupOk"`
	BackupBytes int64     `json:"backupBytes"`
	DriveTime   time.Time `json:"driveTime"`
	DriveOK     bool      `json:"driveOk"`
	DriveOn     bool      `json:"driveEnabled"`

	ScanTotal    int       `json:"scanTotal"`
	Pending      int       `json:"pending"`
	PendingBytes int64     `json:"pendingBytes"`
	ImportTime   time.Time `json:"importTime"`

	SafeTime        time.Time `json:"safeTime"`
	Safe            int       `json:"safe"`
	SafeBytes       int64     `json:"safeBytes"`
	SafeNotUploaded int       `json:"safeNotUploaded"`
	SafeNotCopied   int       `json:"safeNotCopied"`
	SafeMismatched  int       `json:"safeMismatched"`
	ICloudPhotos    string    `json:"icloudPhotos"`

	StorageTime time.Time `json:"storageTime"`
	WhatsApp    int64     `json:"whatsapp"`
	Chats       []int64   `json:"chats"` // sizes only, biggest first (names are people: the model never gets them)
	Areas       []Area    `json:"areas"`
	Apps        []App     `json:"apps"`
}

func (d Dev) AnyJob() bool {
	for _, r := range d.Running {
		if r {
			return true
		}
	}
	return false
}

type Snapshot struct {
	Devs           []Dev     `json:"devices"`
	AirPlay        bool      `json:"airplayRunning"`
	AirPlayOK      bool      `json:"airplayInstalled"`
	AutoImport     bool      `json:"autoImport"`
	AutoBackupDays int       `json:"autoBackupDays"`
	DriveBackup    bool      `json:"driveBackup"`
	GPhotos        string    `json:"gphotos"`
	Now            time.Time `json:"-"`
}

type rawStatus struct {
	Devices []struct {
		UDID        string `json:"udid"`
		Class       string `json:"class"`
		Trusted     bool   `json:"trusted"`
		Unreachable bool   `json:"unreachable"`
		Model       string `json:"model"`
		IOS         string `json:"ios"`
		Battery     *struct {
			Level    int64 `json:"level"`
			Charging bool  `json:"charging"`
		} `json:"battery"`
		Storage *struct {
			Total int64 `json:"total"`
			Free  int64 `json:"free"`
		} `json:"storage"`
		BackupEncrypted *bool `json:"backupEncrypted"`
	} `json:"devices"`
	PerDevice map[string]struct {
		Device struct {
			Class, Model, IOS string
			Battery           *struct {
				Level    int64
				Charging bool
			}
			Storage         *struct{ Total, Free int64 }
			BackupEncrypted *bool `json:"backupEncrypted"`
		} `json:"device"`
		Apps struct {
			Apps []struct {
				Name  string `json:"name"`
				Total int64  `json:"total"`
			} `json:"apps"`
		} `json:"apps"`
		Jobs map[string]struct {
			Running bool `json:"running"`
		} `json:"jobs"`
		Backup struct {
			Running bool `json:"running"`
			Last    *struct {
				Time  string `json:"time"`
				OK    bool   `json:"ok"`
				Bytes int64  `json:"bytes"`
			} `json:"last"`
		} `json:"backup"`
		Drive struct {
			Enabled bool `json:"enabled"`
			Running bool `json:"running"`
			Last    *struct {
				Time string `json:"time"`
				OK   bool   `json:"ok"`
			} `json:"last"`
		} `json:"drive"`
		Photos struct {
			Running bool `json:"running"`
			Scan    *struct {
				Pending      int   `json:"pending"`
				PendingBytes int64 `json:"pendingBytes"`
				Total        int   `json:"total"`
			} `json:"scan"`
			Last *struct {
				Time string `json:"time"`
			} `json:"last"`
		} `json:"photos"`
		Storage *struct {
			Time     string `json:"time"`
			WhatsApp int64  `json:"whatsapp"`
			Areas    []Area `json:"areas"`
			Chats    []struct {
				Bytes int64 `json:"bytes"`
			} `json:"chats"`
		} `json:"storage"`
	} `json:"perDevice"`
	Safe map[string]struct {
		Time         string `json:"time"`
		Safe         int    `json:"safe"`
		SafeBytes    int64  `json:"safeBytes"`
		NotCopied    int    `json:"notCopied"`
		NotUploaded  int    `json:"notUploaded"`
		Mismatched   int    `json:"mismatched"`
		ICloudPhotos string `json:"icloudPhotos"`
	} `json:"safe"`
	AirPlay struct {
		Installed bool `json:"installed"`
		Running   bool `json:"running"`
	} `json:"airplay"`
	Config struct {
		AutoImport     bool `json:"autoImport"`
		AutoBackupDays int  `json:"autoBackupDays"`
		DriveBackup    bool `json:"driveBackup"`
	} `json:"config"`
	GPhotos struct {
		State string `json:"state"`
	} `json:"gphotos"`
}

func remarshal(in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

const maxDevs = 6

// Take reads the live state once.
func (e Env) Take() (Snapshot, error) {
	if e.Status == nil {
		return Snapshot{}, fmt.Errorf("no iPhone backend")
	}
	var r rawStatus
	if err := remarshal(e.Status(), &r); err != nil {
		return Snapshot{}, fmt.Errorf("could not read the device state: %w", err)
	}
	now := time.Now()
	if e.Now != nil {
		now = e.Now()
	}
	s := Snapshot{Now: now, AirPlay: r.AirPlay.Running, AirPlayOK: r.AirPlay.Installed, AutoImport: r.Config.AutoImport,
		AutoBackupDays: r.Config.AutoBackupDays, DriveBackup: r.Config.DriveBackup, GPhotos: clean(r.GPhotos.State, 20)}
	live := map[string]int{}
	for i, d := range r.Devices {
		live[d.UDID] = i
	}
	var ids []string
	for u := range r.PerDevice {
		ids = append(ids, u)
	}
	for u := range live {
		if _, ok := r.PerDevice[u]; !ok {
			ids = append(ids, u)
		}
	}
	sort.Strings(ids) // stable codes between questions
	for _, u := range ids {
		if !udidRe.MatchString(u) || len(s.Devs) >= maxDevs {
			continue
		}
		per := r.PerDevice[u]
		d := Dev{UDID: u, Battery: -1, Encrypted: "unknown", Running: map[string]bool{}}
		d.Class, d.Model, d.IOS = per.Device.Class, per.Device.Model, per.Device.IOS
		if per.Device.Battery != nil {
			d.Battery, d.Charging = int(per.Device.Battery.Level), per.Device.Battery.Charging
		}
		if per.Device.Storage != nil {
			d.Total, d.Free = per.Device.Storage.Total, per.Device.Storage.Free
		}
		if per.Device.BackupEncrypted != nil {
			d.Encrypted = map[bool]string{true: "yes", false: "no"}[*per.Device.BackupEncrypted]
		}
		if i, ok := live[u]; ok {
			ld := r.Devices[i]
			d.Connected, d.Trusted, d.Unreachable = true, ld.Trusted, ld.Unreachable
			if ld.Class != "" {
				d.Class = ld.Class
			}
			if ld.Model != "" {
				d.Model, d.IOS = ld.Model, ld.IOS
			}
			if ld.Battery != nil {
				d.Battery, d.Charging = int(ld.Battery.Level), ld.Battery.Charging
			}
			if ld.Storage != nil {
				d.Total, d.Free = ld.Storage.Total, ld.Storage.Free
			}
			if ld.BackupEncrypted != nil {
				d.Encrypted = map[bool]string{true: "yes", false: "no"}[*ld.BackupEncrypted]
			}
		}
		d.Class, d.Model, d.IOS = clean(d.Class, 12), clean(d.Model, 40), clean(d.IOS, 12)
		for j, v := range per.Jobs {
			d.Running[j] = v.Running
		}
		d.Running["backup"] = d.Running["backup"] || per.Backup.Running
		d.Running["drive"] = d.Running["drive"] || per.Drive.Running
		d.Running["import"] = d.Running["import"] || per.Photos.Running
		if l := per.Backup.Last; l != nil {
			d.BackupTime, d.BackupOK, d.BackupBytes = ts(l.Time), l.OK, l.Bytes
		}
		d.DriveOn = per.Drive.Enabled
		if l := per.Drive.Last; l != nil {
			d.DriveTime, d.DriveOK = ts(l.Time), l.OK
		}
		if sc := per.Photos.Scan; sc != nil {
			d.ScanTotal, d.Pending, d.PendingBytes = sc.Total, sc.Pending, sc.PendingBytes
		}
		if l := per.Photos.Last; l != nil {
			d.ImportTime = ts(l.Time)
		}
		if sf, ok := r.Safe[u]; ok {
			d.SafeTime, d.Safe, d.SafeBytes = ts(sf.Time), sf.Safe, sf.SafeBytes
			d.SafeNotUploaded, d.SafeNotCopied, d.SafeMismatched = sf.NotUploaded, sf.NotCopied, sf.Mismatched
			d.ICloudPhotos = clean(sf.ICloudPhotos, 8)
		}
		if st := per.Storage; st != nil {
			d.StorageTime, d.WhatsApp = ts(st.Time), st.WhatsApp
			for i, c := range st.Chats {
				if i >= 5 {
					break
				}
				d.Chats = append(d.Chats, c.Bytes)
			}
			for i, a := range st.Areas {
				if i >= 8 {
					break
				}
				d.Areas = append(d.Areas, Area{Name: clean(a.Name, 40), Bytes: a.Bytes, Hint: clean(a.Hint, 80)})
			}
		}
		for _, a := range per.Apps.Apps {
			if len(d.Apps) >= 8 {
				break
			}
			d.Apps = append(d.Apps, App{Name: clean(a.Name, 40), Bytes: a.Total})
		}
		s.Devs = append(s.Devs, d)
	}
	// connected devices first, so D1 is the one in front of you
	sort.SliceStable(s.Devs, func(i, j int) bool { return s.Devs[i].Connected && !s.Devs[j].Connected })
	for i := range s.Devs {
		s.Devs[i].Code = fmt.Sprintf("D%d", i+1)
	}
	return s, nil
}

func (s Snapshot) ByCode(code string) (Dev, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, d := range s.Devs {
		if d.Code == code {
			return d, true
		}
	}
	return Dev{}, false
}

func (s Snapshot) ByUDID(udid string) (Dev, bool) {
	for _, d := range s.Devs {
		if d.UDID == udid {
			return d, true
		}
	}
	return Dev{}, false
}

func gb(b int64) string { return fmt.Sprintf("%.1f GB", float64(b)/1e9) }

func ago(now, t time.Time) string {
	if t.IsZero() {
		return "nunca"
	}
	h := now.Sub(t).Hours()
	switch {
	case h < 1:
		return "hace menos de una hora"
	case h < 48:
		return fmt.Sprintf("hace %d h", int(h))
	}
	return fmt.Sprintf("hace %d días", int(h/24))
}

func yn(b bool, y, n string) string {
	if b {
		return y
	}
	return n
}

// Text is what the model reads: sizes, dates and codes. No UDIDs, device names, chat names or file names.
func (s Snapshot) Text() string {
	var b strings.Builder
	if len(s.Devs) == 0 {
		b.WriteString("DISPOSITIVOS: ninguno conocido todavía (conecta un iPhone o iPad por cable)\n")
	}
	for _, d := range s.Devs {
		conn := "NO conectado ahora"
		if d.Connected {
			conn = yn(d.Trusted, "conectado y de confianza", "conectado pero SIN confianza (hay que tocar «Confiar» en el dispositivo)")
			if d.Unreachable {
				conn = "conectado pero no responde (bloqueado o dormido)"
			}
		}
		fmt.Fprintf(&b, "%s %s %s (iOS %s): %s", d.Code, d.Class, d.Model, d.IOS, conn)
		if d.Battery >= 0 {
			fmt.Fprintf(&b, " · batería %d %%%s", d.Battery, yn(d.Charging, " cargando", ""))
		}
		if d.Total > 0 {
			fmt.Fprintf(&b, " · libre %s de %s", gb(d.Free), gb(d.Total))
		}
		b.WriteString("\n")
		var run []string
		for _, j := range []string{"import", "backup", "drive", "safe", "free"} {
			if d.Running[j] {
				run = append(run, j)
			}
		}
		if len(run) > 0 {
			fmt.Fprintf(&b, "  TRABAJO EN CURSO: %s\n", strings.Join(run, ", "))
		}
		fmt.Fprintf(&b, "  respaldo local: último %s (%s, %s) · respaldos cifrados: %s\n", ago(s.Now, d.BackupTime), yn(d.BackupTime.IsZero(), "ninguno", yn(d.BackupOK, "bien", "FALLÓ")), gb(d.BackupBytes), d.Encrypted)
		fmt.Fprintf(&b, "  subida a Google Drive: %s · último %s%s\n", yn(d.DriveOn, "activada", "apagada"), ago(s.Now, d.DriveTime), yn(!d.DriveTime.IsZero() && !d.DriveOK, " (FALLÓ)", ""))
		fmt.Fprintf(&b, "  fotos: %d en el dispositivo · %d nuevas sin importar (%s) · última importación %s\n", d.ScanTotal, d.Pending, gb(d.PendingBytes), ago(s.Now, d.ImportTime))
		if !d.SafeTime.IsZero() {
			fmt.Fprintf(&b, "  revisión de «seguras de borrar» (%s): %d copiadas y verificadas = %s; sin subir a Google Fotos: %d; sin copiar: %d; distintas: %d; Fotos de iCloud: %s\n",
				ago(s.Now, d.SafeTime), d.Safe, gb(d.SafeBytes), d.SafeNotUploaded, d.SafeNotCopied, d.SafeMismatched, d.ICloudPhotos)
		} else {
			b.WriteString("  revisión de «seguras de borrar»: nunca hecha\n")
		}
		if !d.StorageTime.IsZero() {
			fmt.Fprintf(&b, "  qué ocupa espacio (del último respaldo, %s):", ago(s.Now, d.StorageTime))
			for _, a := range d.Areas {
				fmt.Fprintf(&b, " %s %s;", a.Name, gb(a.Bytes))
			}
			b.WriteString("\n")
			if d.WhatsApp > 0 && len(d.Chats) > 0 {
				var cs []string
				for i, c := range d.Chats {
					cs = append(cs, fmt.Sprintf("chat %d: %s", i+1, gb(c)))
				}
				fmt.Fprintf(&b, "  WhatsApp %s en total; los chats más pesados (sin nombres): %s\n", gb(d.WhatsApp), strings.Join(cs, ", "))
			}
		}
		if len(d.Apps) > 0 {
			var as []string
			for _, a := range d.Apps {
				as = append(as, fmt.Sprintf("%s %s", a.Name, gb(a.Bytes)))
			}
			fmt.Fprintf(&b, "  apps más pesadas: %s\n", strings.Join(as, "; "))
		}
	}
	fmt.Fprintf(&b, "AJUSTES: importar fotos al conectar: %s · respaldo automático cada %s · AirPlay (espejo de pantalla): %s · Google Fotos: %s\n",
		yn(s.AutoImport, "sí", "no"), yn(s.AutoBackupDays > 0, fmt.Sprintf("%d días", s.AutoBackupDays), "— (apagado)"),
		yn(s.AirPlayOK, yn(s.AirPlay, "encendido", "apagado"), "no instalado"), s.GPhotos)
	return b.String()
}
