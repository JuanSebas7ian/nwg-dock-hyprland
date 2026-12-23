package iphoneagent

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Action is one of the few things the agent can propose. All of them wait for a click.
type Action struct {
	Type  string `json:"type"` // import | backup | drive | safe | airplay_on | airplay_off | set_auto_import | set_auto_backup
	UDID  string `json:"udid,omitempty"`
	Value string `json:"value,omitempty"`
	Label string `json:"label"`
}

const (
	maxBackupDays = 30
	lowBattery    = 15
	staleDays     = 14
	lowFreeShare  = 10 // percent
	bigSafeBytes  = 1_000_000_000
	whatsAppBig   = 5_000_000_000
)

func isJob(t string) bool { return t == "import" || t == "backup" || t == "drive" || t == "safe" }

// CheckJob says why a job cannot start on d right now (nil = fine). Re-run at click time on a fresh state.
func (s Snapshot) CheckJob(job string, d Dev) error {
	switch {
	case !d.Connected:
		return fmt.Errorf("%s is not connected: plug it in by cable", d.Code)
	case !d.Trusted:
		return fmt.Errorf("%s does not trust this PC yet: tap «Trust» on the device", d.Code)
	case d.Unreachable:
		return fmt.Errorf("%s is locked or asleep: unlock it and try again", d.Code)
	case d.AnyJob():
		return fmt.Errorf("%s is already busy with another job", d.Code)
	}
	switch job {
	case "backup":
		if d.Battery >= 0 && d.Battery < lowBattery && !d.Charging {
			return fmt.Errorf("%s has %d %% battery: charge it before a backup", d.Code, d.Battery)
		}
	case "drive":
		if !d.DriveOn {
			return fmt.Errorf("the upload to Google Drive is turned off in the panel")
		}
		if d.BackupTime.IsZero() || !d.BackupOK {
			return fmt.Errorf("there is no good local backup of %s to upload yet", d.Code)
		}
	}
	return nil
}

func (s Snapshot) CheckAirPlay(on bool) error {
	switch {
	case !s.AirPlayOK:
		return fmt.Errorf("AirPlay (UxPlay) is not installed")
	case s.AirPlay == on:
		return fmt.Errorf("AirPlay is already %s", map[bool]string{true: "on", false: "off"}[on])
	}
	return nil
}

func (s Snapshot) CheckSet(key, value string) error {
	switch key {
	case "autoImport":
		if value != "on" && value != "off" {
			return fmt.Errorf("auto-import is on or off")
		}
		if (value == "on") == s.AutoImport {
			return fmt.Errorf("auto-import is already %s", value)
		}
	case "autoBackupDays":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > maxBackupDays {
			return fmt.Errorf("days between automatic backups must be 0 (off) to %d", maxBackupDays)
		}
		if n == s.AutoBackupDays {
			return fmt.Errorf("automatic backups are already %s", map[bool]string{true: "every " + value + " days", false: "off"}[n > 0])
		}
	default:
		return fmt.Errorf("that setting cannot be changed by the agent")
	}
	return nil
}

type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // info | warn | crit
	Title  string  `json:"title"`
	Action *Action `json:"action,omitempty"`
}

func jobAction(job string, d Dev, label string) *Action {
	return &Action{Type: job, UDID: d.UDID, Label: label + " (" + d.Code + ")"}
}

// Insights are computed from the live state: the model explains them but cannot add or remove one.
func Insights(s Snapshot) []Insight {
	out := []Insight{}
	connected := 0
	for _, d := range s.Devs {
		if d.Connected {
			connected++
		}
		nm := d.Class + " " + d.Code
		switch {
		case d.Connected && !d.Trusted:
			out = append(out, Insight{Key: "trust-" + d.Code, Level: "warn", Title: nm + " está conectado pero no confía en este PC: desbloquéalo y toca «Confiar»; hasta entonces no se puede importar ni respaldar."})
			continue
		case d.Connected && d.Unreachable:
			out = append(out, Insight{Key: "asleep-" + d.Code, Level: "info", Title: nm + " no responde (bloqueado o dormido): desbloquéalo."})
			continue
		}
		stale := d.BackupTime.IsZero() || s.Now.Sub(d.BackupTime) > staleDays*24*time.Hour
		if d.Connected && d.Trusted && !d.AnyJob() {
			switch {
			case d.Pending > 0:
				out = append(out, Insight{Key: "pending-" + d.Code, Level: "info",
					Title:  fmt.Sprintf("%s tiene %d fotos o videos nuevos (%s) sin importar a este PC.", nm, d.Pending, gb(d.PendingBytes)),
					Action: jobAction("import", d, "Import new photos")})
			}
			if stale {
				t := nm + " nunca se ha respaldado en este PC."
				if !d.BackupTime.IsZero() {
					t = fmt.Sprintf("%s lleva más de %d días sin respaldo (el último fue %s).", nm, staleDays, ago(s.Now, d.BackupTime))
				}
				in := Insight{Key: "backup-stale-" + d.Code, Level: "warn", Title: t}
				if s.CheckJob("backup", d) == nil {
					in.Action = jobAction("backup", d, "Back up now")
				}
				out = append(out, in)
			}
			if !d.BackupTime.IsZero() && d.BackupOK && d.DriveOn && (d.DriveTime.IsZero() || d.DriveTime.Before(d.BackupTime)) && s.CheckJob("drive", d) == nil {
				out = append(out, Insight{Key: "drive-behind-" + d.Code, Level: "info",
					Title:  nm + ": el último respaldo local aún no está en Google Drive.",
					Action: jobAction("drive", d, "Upload the backup to Google Drive")})
			}
		} else if !d.Connected && stale {
			out = append(out, Insight{Key: "offline-stale-" + d.Code, Level: "info", Title: nm + " no está conectado y su último respaldo es " + ago(s.Now, d.BackupTime) + ": conéctalo por cable para respaldarlo."})
		}
		if !d.BackupTime.IsZero() && !d.BackupOK {
			out = append(out, Insight{Key: "backup-failed-" + d.Code, Level: "crit", Title: nm + ": el último respaldo FALLÓ. Revisa el cable y el espacio en disco y vuelve a intentarlo."})
		}
		if !d.DriveTime.IsZero() && !d.DriveOK {
			out = append(out, Insight{Key: "drive-failed-" + d.Code, Level: "warn", Title: nm + ": la última subida a Google Drive falló; revisa la cuenta de Google en el widget Cloud."})
		}
		if d.Encrypted == "no" && !d.BackupTime.IsZero() {
			out = append(out, Insight{Key: "unencrypted-" + d.Code, Level: "warn", Title: nm + ": los respaldos NO están cifrados: no incluyen contraseñas guardadas ni datos de Salud/Llavero, y quien lea la carpeta ve todo lo demás. Se activa a mano con `omarchy-iphone encryption on` en una terminal (pide una contraseña; el agente no la toca)."})
		}
		if d.Total > 0 && d.Free*100 < d.Total*lowFreeShare {
			t := fmt.Sprintf("%s casi lleno: libre %s de %s.", nm, gb(d.Free), gb(d.Total))
			if d.Safe > 0 {
				t += fmt.Sprintf(" Hay %s de fotos ya copiadas y verificadas: se liberan con «Optimizar almacenamiento» o borrando tramos desde el propio dispositivo (el agente no borra nada).", gb(d.SafeBytes))
			} else if d.SafeTime.IsZero() {
				t += " Haz primero la revisión «seguras de borrar» para saber qué fotos ya están a salvo."
			}
			out = append(out, Insight{Key: "low-space-" + d.Code, Level: "warn", Title: t})
		}
		if d.SafeTime.IsZero() && d.ScanTotal > 0 && d.Connected && d.Trusted && !d.AnyJob() && s.CheckJob("safe", d) == nil && d.Free*100 < d.Total*30 {
			out = append(out, Insight{Key: "safe-never-" + d.Code, Level: "info", Title: nm + ": todavía no has revisado qué fotos son seguras de borrar.", Action: jobAction("safe", d, "Check what is safe to delete")})
		}
		if d.SafeMismatched > 0 {
			out = append(out, Insight{Key: "mismatch-" + d.Code, Level: "crit", Title: fmt.Sprintf("%s: %d copias en este PC no coinciden con el original. NO borres nada del dispositivo hasta repetir la revisión.", nm, d.SafeMismatched)})
		}
		if d.WhatsApp >= whatsAppBig {
			out = append(out, Insight{Key: "whatsapp-" + d.Code, Level: "info", Title: fmt.Sprintf("%s: WhatsApp ocupa %s; solo se libera dentro de WhatsApp (Ajustes › Almacenamiento y datos › Administrar almacenamiento).", nm, gb(d.WhatsApp))})
		}
		if d.Battery >= 0 && d.Battery < lowBattery && !d.Charging && d.Connected {
			out = append(out, Insight{Key: "battery-" + d.Code, Level: "info", Title: fmt.Sprintf("%s tiene %d %% de batería y no está cargando.", nm, d.Battery)})
		}
	}
	if len(s.Devs) > 0 && s.AutoBackupDays == 0 {
		a := &Action{Type: "set_auto_backup", Value: "7", Label: "Back up automatically every 7 days"}
		if s.CheckSet("autoBackupDays", "7") != nil {
			a = nil
		}
		out = append(out, Insight{Key: "auto-backup-off", Level: "info", Title: "El respaldo automático está apagado: solo se respalda cuando tú lo pides.", Action: a})
	}
	if connected == 0 && len(s.Devs) > 0 {
		out = append(out, Insight{Key: "none-connected", Level: "info", Title: "No hay ningún iPhone o iPad conectado ahora."})
	}
	return out
}

func InsightsText(in []Insight) string {
	if len(in) == 0 {
		return "OBSERVACIONES CALCULADAS POR CÓDIGO: ninguna (todo en orden).\n"
	}
	var b strings.Builder
	b.WriteString("OBSERVACIONES CALCULADAS POR CÓDIGO (son hechos):\n")
	for _, i := range in {
		fmt.Fprintf(&b, "- [%s] %s\n", i.Level, i.Title)
	}
	return b.String()
}
