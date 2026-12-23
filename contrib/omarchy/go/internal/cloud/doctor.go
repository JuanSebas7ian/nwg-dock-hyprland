package cloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"omarchy/internal/agentkit"
)

// Doctor: is every cloud signed in and working? It reads the state the widget already has, adds a reachability
// check of each provider and a look at how the saved logins are protected, and says for each service what is
// wrong, why, and the next step. The verdict is plain code (never the model). Two kinds of fix exist:
//
//   - "restart": start a stopped or failed mount again. Safe, and only offered when the cause is the service
//     itself, never for a sign-in, network, quota or configuration problem. At most 2 attempts per service per day.
//   - "reconnect": open the provider's own sign-in (a browser window or a terminal). It always waits for a click
//     and runs a fixed command for that service: it never sees, types or stores a password, a code or a token.

type Fix struct {
	Type  string `json:"type"` // restart | reconnect
	Label string `json:"label"`
}

type Check struct {
	ID       string   `json:"id"` // drive | icloud | gphotos | dropbox | credenciales
	Label    string   `json:"label"`
	State    string   `json:"state"` // ok | warn | bad | off
	Cause    string   `json:"cause"` // none | auth | network | service | config | quota
	Evidence string   `json:"evidence,omitempty"`
	Next     []string `json:"next,omitempty"`
	Fix      *Fix     `json:"fix,omitempty"`
}

type Report struct {
	At      int64   `json:"at"`
	Overall string  `json:"overall"` // ok | warn | bad
	Checks  []Check `json:"checks"`
	Online  bool    `json:"online"`
	Deep    bool    `json:"deep"`
}

// Input is everything the verdict depends on, so it can be tested without a network or a Google account.
type Input struct {
	Status     M
	Net        map[string]bool // provider id -> reachable
	Rclone     bool            // rclone is installed
	Remotes    []string        // rclone remotes configured
	DriveProbe *probeResult    // set only by a deep check
	Secrets    []secretFile    // files that hold saved logins
}

type probeResult struct {
	OK, Auth bool
	Detail   string
}

type secretFile struct {
	Path string
	Mode os.FileMode
}

var (
	secretRe = regexp.MustCompile(`(?i)(access_token|refresh_token|id_token|client_secret|password|passwd|authorization|token|code)(["']?\s*[:=]\s*["']?|\s+)[^\s"',;&}]{6,}`)
	bearerRe = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]{6,}`)
	googleRe = regexp.MustCompile(`ya29\.[A-Za-z0-9._-]+|1//[A-Za-z0-9._-]{8,}|GOCSPX-[A-Za-z0-9_-]+`)
)

// redact strips anything that looks like a credential from text that will be shown or sent in a notification.
func redact(s string) string {
	s = bearerRe.ReplaceAllString(s, "bearer «oculto»")
	s = googleRe.ReplaceAllString(s, "«oculto»")
	return secretRe.ReplaceAllString(s, "$1=«oculto»")
}

func clean(s string, n int) string { return agentkit.Clean(redact(s), n) }

var (
	appleADP    = regexp.MustCompile(`(?i)requestPCS|X-APPLE-WEBAUTH-TOKEN`)
	quotaRe     = regexp.MustCompile(`(?i)rateLimit|quota|429|RESOURCE_EXHAUSTED|storageQuotaExceeded|too many requests`)
	stuckItemRe = regexp.MustCompile(`(?i)error while trying to create this media item|failed to commit batch`)
	dropAuthRe  = regexp.MustCompile(`(?i)link(ed)? to a dropbox|sign in|log in|not linked|waiting to be linked`)
)

func worse(a, b string) string {
	rank := map[string]int{"ok": 0, "off": 0, "warn": 1, "bad": 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func hasRemote(rs []string, want string) bool {
	for _, r := range rs {
		if r == want {
			return true
		}
	}
	return false
}

// Diagnose turns the state of the four services into a verdict per service.
func Diagnose(in Input, driveRemote, icloudRemote string) []Check {
	var cs []Check
	netDown := func(id string) bool { v, known := in.Net[id]; return known && !v }

	// ---- Google Drive
	d := sub(in.Status, "gdrive")
	c := Check{ID: "drive", Label: "Google Drive", State: "ok", Cause: "none"}
	switch {
	case !in.Rclone:
		c.State, c.Cause, c.Evidence = "bad", "config", "rclone no está instalado"
		c.Next = []string{"Instala rclone (sudo pacman -S rclone)"}
	case !hasRemote(in.Remotes, driveRemote):
		c.State, c.Cause, c.Evidence = "off", "config", "el remoto de Google Drive no está configurado en rclone"
		c.Next = []string{"Configura el remoto con «rclone config» (tipo drive)"}
	case boolean(d, "needsAuth") || IsAuthError(str(d, "lastError")) || (in.DriveProbe != nil && in.DriveProbe.Auth):
		c.State, c.Cause = "bad", "auth"
		c.Evidence = clean(firstNonEmpty(str(d, "lastError"), probeDetail(in.DriveProbe), "Google rechazó el permiso guardado"), 140)
		c.Next = []string{"Pulsa Reconnect: se abre la ventana de Google, eliges tu cuenta y aceptas (yo no veo ni escribo tu contraseña)",
			"Si se repite cada 7 días: el cliente OAuth está en modo «Testing»; en Google Cloud › pantalla de consentimiento › «Publicar aplicación»"}
		c.Fix = &Fix{"reconnect", "Reconnect Google Drive"}
	case netDown("drive"):
		c.State, c.Cause, c.Evidence = "warn", "network", "no se alcanza a Google (googleapis.com)"
		c.Next = []string{"Revisa tu conexión o la VPN; no es un problema de la cuenta"}
	case in.DriveProbe != nil && !in.DriveProbe.OK:
		c.State, c.Cause, c.Evidence = "warn", "network", clean(in.DriveProbe.Detail, 140)
		c.Next = []string{"Google no respondió a la prueba: reintenta en unos minutos"}
	case str(d, "service") == "failed" || str(d, "service") == "inactive" || !boolean(d, "mounted"):
		c.State, c.Cause = "bad", "service"
		c.Evidence = "el montaje no está activo (servicio: " + clean(str(d, "service"), 20) + ")"
		c.Next = []string{"Arrancar el montaje de nuevo; si vuelve a caer, mira «journalctl --user -u rclone-gdrive»"}
		c.Fix = &Fix{"restart", "Restart Drive mount"}
	case quotaRe.MatchString(str(d, "lastError")):
		c.State, c.Cause, c.Evidence = "warn", "quota", clean(str(d, "lastError"), 140)
		c.Next = []string{"Google limitó las peticiones o el espacio: se reintenta solo; no hace falta tocar nada"}
	case num(sub(d, "cache"), "erroredFiles") > 0:
		c.State, c.Cause = "warn", "service"
		c.Evidence = fmt.Sprintf("%d archivos no se pudieron subir", int(num(sub(d, "cache"), "erroredFiles")))
		c.Next = []string{"Revisa que haya espacio en Drive y que los nombres sean válidos"}
	default:
		if q := sub(d, "quota"); q != nil && num(q, "total") > 0 && num(q, "used")/num(q, "total") > 0.95 {
			c.State, c.Cause, c.Evidence = "warn", "quota", fmt.Sprintf("Drive está al %.0f%%", 100*num(q, "used")/num(q, "total"))
			c.Next = []string{"Libera espacio o amplía el plan"}
		}
	}
	cs = append(cs, c)

	// ---- iCloud Drive
	ic := sub(in.Status, "icloud")
	c = Check{ID: "icloud", Label: "iCloud Drive", State: "ok", Cause: "none"}
	days, hasDays := 0.0, false
	if a := sub(ic, "auth"); a != nil {
		if v, ok := a["daysLeft"]; ok && v != nil {
			days, hasDays = num(a, "daysLeft"), true
		}
	}
	switch {
	case !in.Rclone:
		c.State, c.Cause, c.Evidence = "off", "config", "rclone no está instalado"
	case !boolean(ic, "configured") || !hasRemote(in.Remotes, icloudRemote):
		c.State, c.Cause, c.Evidence = "off", "config", "iCloud no está conectado"
		c.Next = []string{"Conéctalo con «icloud-setup» (pide tu Apple ID y el código 2FA en la terminal)"}
		c.Fix = &Fix{"reconnect", "Connect iCloud"}
	case str(ic, "authError") != "" && appleADP.MatchString(str(ic, "authError")):
		c.State, c.Cause = "bad", "auth"
		c.Evidence = clean(str(ic, "authError"), 140)
		c.Next = []string{"Es típico de la «Protección avanzada de datos» de Apple: rclone no la soporta. Desactívala en Ajustes de Apple ID › iCloud › Protección avanzada, entra en icloud.com y renueva la sesión",
			"Renueva la sesión con «Renew Apple sign-in» (solo pide el código 2FA)"}
		c.Fix = &Fix{"reconnect", "Renew Apple sign-in"}
	case str(ic, "authError") != "" || (hasDays && days <= 0):
		c.State, c.Cause = "bad", "auth"
		c.Evidence = clean(firstNonEmpty(str(ic, "authError"), "la sesión de Apple caducó"), 140)
		c.Next = []string{"Renueva la sesión: se abre una terminal y solo pide el código 2FA de tu iPhone (yo no lo veo)"}
		c.Fix = &Fix{"reconnect", "Renew Apple sign-in"}
	case netDown("icloud"):
		c.State, c.Cause, c.Evidence = "warn", "network", "no se alcanza a iCloud (icloud.com)"
		c.Next = []string{"Revisa tu conexión o la VPN"}
	case str(ic, "service") == "failed" || str(ic, "service") == "inactive" || !boolean(ic, "mounted"):
		c.State, c.Cause = "bad", "service"
		c.Evidence = "el montaje no está activo (servicio: " + clean(str(ic, "service"), 20) + ")"
		c.Next = []string{"Arrancar el montaje de nuevo"}
		c.Fix = &Fix{"restart", "Restart iCloud mount"}
	case hasDays && days <= 3:
		c.State, c.Cause = "warn", "auth"
		c.Evidence = fmt.Sprintf("la sesión de Apple caduca en %d días", int(days))
		c.Next = []string{"Renuévala antes de que caduque (solo pide el código 2FA)"}
		c.Fix = &Fix{"reconnect", "Renew Apple sign-in"}
	}
	cs = append(cs, c)

	// ---- Google Photos uploader
	gp := sub(in.Status, "gphotos")
	state := str(gp, "state")
	if boolean(gp, "running") {
		state = "running"
	}
	c = Check{ID: "gphotos", Label: "Google Fotos", State: "ok", Cause: "none"}
	switch {
	case state == "missing":
		c.State, c.Cause, c.Evidence = "off", "config", "gphotos-sync no está instalado"
	case state == "setup":
		c.State, c.Cause, c.Evidence = "off", "config", "Google Fotos no está conectado"
		c.Next = []string{"Conéctalo con «gphotos-setup» (crea tu propio cliente de Google, ~5 min)"}
		c.Fix = &Fix{"reconnect", "Connect Google Photos"}
	case state == "auth":
		c.State, c.Cause, c.Evidence = "bad", "auth", "Google retiró el permiso de Fotos"
		c.Next = []string{"Vuelve a dar el permiso con «gphotos-setup reconnect» (se abre el navegador de Google)"}
		c.Fix = &Fix{"reconnect", "Reconnect Google Photos"}
	case netDown("gphotos") && (state == "error" || str(gp, "error") != ""):
		c.State, c.Cause, c.Evidence = "warn", "network", "no se alcanza a la API de Google Fotos"
		c.Next = []string{"Revisa tu conexión o la VPN"}
	case quotaRe.MatchString(str(gp, "error")):
		c.State, c.Cause, c.Evidence = "warn", "quota", clean(str(gp, "error"), 140)
		c.Next = []string{"La API de Fotos tiene cuota diaria: sigue sola en la pasada siguiente"}
	case stuckItemRe.MatchString(str(gp, "error")):
		c.State, c.Cause, c.Evidence = "warn", "service", "Google rechaza un archivo concreto de la cola y la pasada se repite sin subir nada: "+clean(str(gp, "error"), 110)
		c.Next = []string{"No es la sesión: Google no acepta un archivo (formato no admitido o dañado) y lo reintenta siempre. Mira «gphotos-sync status» para ver cuál y apártalo de las carpetas que se suben (yo no borro ni muevo nada)"}
	case state == "error" || str(gp, "error") != "":
		c.State, c.Cause, c.Evidence = "warn", "service", clean(firstNonEmpty(str(gp, "error"), "la última pasada falló"), 140)
		c.Next = []string{"Se reintenta en la siguiente pasada; si sigue, mira «gphotos-sync status» y el registro de gphotos-sync.service"}
	}
	cs = append(cs, c)

	// ---- Dropbox
	db := sub(in.Status, "dropbox")
	c = Check{ID: "dropbox", Label: "Dropbox", State: "ok", Cause: "none"}
	st := str(db, "statusText")
	switch {
	case !boolean(db, "installed"):
		c.State, c.Cause, c.Evidence = "off", "config", "Dropbox no está instalado"
	case !boolean(db, "authenticated") || dropAuthRe.MatchString(st):
		c.State, c.Cause, c.Evidence = "bad", "auth", clean(firstNonEmpty(st, "la cuenta no está vinculada"), 140)
		c.Next = []string{"Ejecuta «dropbox-cli start» en una terminal: muestra un enlace para vincular tu cuenta (lo abres tú en el navegador)"}
		c.Fix = &Fix{"reconnect", "Link Dropbox account"}
	case !boolean(db, "running"):
		c.State, c.Cause, c.Evidence = "warn", "service", "el cliente de Dropbox está parado"
		c.Next = []string{"Arrancar el cliente (una sola instancia)"}
		c.Fix = &Fix{"restart", "Start Dropbox"}
	case netDown("dropbox"):
		c.State, c.Cause, c.Evidence = "warn", "network", "no se alcanza a Dropbox"
		c.Next = []string{"Revisa tu conexión o la VPN"}
	case boolean(db, "quotaKnown") && num(db, "quotaBytes") > 0 && num(db, "usedBytes")/num(db, "quotaBytes") > 0.95:
		c.State, c.Cause = "warn", "quota"
		c.Evidence = fmt.Sprintf("Dropbox está al %.0f%%", 100*num(db, "usedBytes")/num(db, "quotaBytes"))
		c.Next = []string{"Libera espacio: con el plan Basic se llena rápido"}
	}
	cs = append(cs, c)

	// ---- how the saved logins are protected (modes only: the content is never read)
	c = Check{ID: "credenciales", Label: "Credenciales guardadas", State: "ok", Cause: "none"}
	var loose []string
	for _, f := range in.Secrets {
		if f.Mode&0o077 != 0 {
			loose = append(loose, fmt.Sprintf("%s (%04o)", f.Path, f.Mode&0o777))
		}
	}
	if len(loose) > 0 {
		c.State, c.Cause = "warn", "config"
		c.Evidence = "otros usuarios del equipo podrían leer: " + clean(strings.Join(loose, ", "), 200)
		c.Next = []string{"Restringe el acceso: chmod 600 sobre esos archivos"}
	}
	cs = append(cs, c)
	return cs
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func probeDetail(p *probeResult) string {
	if p == nil {
		return ""
	}
	return p.Detail
}

func overall(cs []Check) string {
	o := "ok"
	for _, c := range cs {
		o = worse(o, c.State)
	}
	return o
}

// ---- gathering the facts

var providerHosts = map[string]string{"drive": "www.googleapis.com:443", "icloud": "www.icloud.com:443", "gphotos": "photoslibrary.googleapis.com:443", "dropbox": "www.dropbox.com:443"}

func defaultDial(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (g *Agent) dial(addr string) bool {
	if g.Dial != nil {
		return g.Dial(addr)
	}
	return defaultDial(addr)
}

func (g *Agent) collect(deep bool) Input {
	in := Input{Net: map[string]bool{}}
	if g.Status != nil {
		in.Status = g.Status()
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for id, addr := range providerHosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok := g.dial(addr)
			mu.Lock()
			in.Net[id] = ok
			mu.Unlock()
		}()
	}
	wg.Wait()
	if g.Facts != nil {
		in.Rclone, in.Remotes, in.Secrets = g.Facts()
	}
	if deep && g.Probe != nil {
		ok, auth, detail := g.Probe()
		in.DriveProbe = &probeResult{ok, auth, detail}
	}
	return in
}

// realFacts: is rclone installed, which remotes exist, and the permissions of the files that keep logins.
func realFacts() (bool, []string, []secretFile) {
	_, err := lookPath("rclone")
	var remotes []string
	if err == nil {
		out, _, _, _ := run(10*time.Second, "rclone", "listremotes")
		remotes = strings.Fields(out)
	}
	var sf []secretFile
	for _, p := range []string{filepath.Join(home(), ".config/rclone/rclone.conf"), filepath.Join(home(), ".config/omarchy-google/client.json"), filepath.Join(home(), ".config/gphotos-sync/token.json")} {
		if st, e := os.Stat(p); e == nil {
			sf = append(sf, secretFile{p, st.Mode()})
		}
	}
	return err == nil, remotes, sf
}

// RunDoctor makes the report. deep also asks Google (up to ~45 s), the plain check does not.
func (g *Agent) RunDoctor(deep bool) Report {
	in := g.collect(deep)
	var up int
	for _, v := range in.Net {
		if v {
			up++
		}
	}
	r := Report{At: g.now().Unix(), Deep: deep, Online: up > 0}
	r.Checks = Diagnose(in, "rclone:", "icloud:")
	if !r.Online && len(in.Net) > 0 { // no provider answers at all: it is the connection, whatever else is said
		for i, c := range r.Checks {
			if c.ID != "credenciales" && c.State != "off" && c.Cause != "auth" && c.Cause != "config" {
				r.Checks[i] = Check{ID: c.ID, Label: c.Label, State: "warn", Cause: "network", Evidence: "no hay conexión a internet",
					Next: []string{"Revisa tu red o la VPN; en cuanto vuelva, se revisa solo"}}
			}
		}
	}
	r.Overall = overall(r.Checks)
	return r
}

func (g *Agent) doctorPath() string { return filepath.Join(g.Dir, "doctor.json") }

func (g *Agent) LoadDoctor() (Report, bool) {
	var r Report
	b, err := os.ReadFile(g.doctorPath())
	if err != nil || json.Unmarshal(b, &r) != nil || r.At == 0 {
		return Report{}, false
	}
	return r, true
}

// Doctor runs the check, stores it, optionally applies the safe fixes and notifies. fix and notify are what the timer asks for.
func (g *Agent) Doctor(deep, fix, notify bool) Report {
	r := g.RunDoctor(deep)
	if fix {
		for i, c := range r.Checks {
			if c.Fix == nil || c.Fix.Type != "restart" || c.Cause != "service" {
				continue
			}
			if !g.takeFixAttempt(c.ID) {
				r.Checks[i].Next = append(r.Checks[i].Next, "Ya se intentó arrancar 2 veces hoy: no se insiste solo")
				continue
			}
			err := g.ApplyFix(c.ID, "restart")
			g.audit().Log("doctor-fix", c.ID+": "+fmt.Sprint(err))
		}
		time.Sleep(g.fixWait())
		again := g.RunDoctor(deep)
		for i := range r.Checks {
			if r.Checks[i].Fix != nil && r.Checks[i].Fix.Type == "restart" && again.Checks[i].State == "ok" {
				r.Checks[i] = again.Checks[i]
				r.Checks[i].Evidence = "se arregló solo: se volvió a arrancar el servicio"
			}
		}
		r.Overall = overall(r.Checks)
	}
	if b, err := json.Marshal(r); err == nil {
		agentkit.WriteFile(g.doctorPath(), b)
	}
	if notify {
		g.notifyProblems(r)
	}
	return r
}

func (g *Agent) fixWait() time.Duration {
	if g.FixWait != nil {
		return *g.FixWait
	}
	return 4 * time.Second
}

// ---- limits on fixing: 2 restarts per service per day

type fixFile struct {
	Day string         `json:"day"`
	N   map[string]int `json:"n"`
}

const maxFixesPerDay = 2

func (g *Agent) takeFixAttempt(id string) bool {
	p := filepath.Join(g.Dir, "fixes.json")
	var f fixFile
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	day := g.now().Format("2006-01-02")
	if f.Day != day || f.N == nil {
		f = fixFile{Day: day, N: map[string]int{}}
	}
	if f.N[id] >= maxFixesPerDay {
		return false
	}
	f.N[id]++
	b, _ := json.Marshal(f)
	agentkit.WriteFile(p, b)
	return true
}

// ---- notifying: once per problem, again after 12 h while it lasts, and once when it is gone

type notified map[string]int64

func (g *Agent) notifyProblems(r Report) {
	p := filepath.Join(g.Dir, "notified.json")
	prev := notified{}
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &prev)
	}
	now := g.now().Unix()
	cur := notified{}
	send := g.Notify
	if send == nil {
		send = desktopNotify
	}
	for _, c := range r.Checks {
		if c.State != "bad" && c.State != "warn" {
			continue
		}
		key := c.ID + "|" + c.Cause + "|" + c.State
		cur[key] = prev[key]
		if prev[key] != 0 && now-prev[key] < 12*3600 {
			continue
		}
		cur[key] = now
		level := "normal"
		if c.State == "bad" {
			level = "critical"
		}
		body := clean(c.Evidence, 120)
		if len(c.Next) > 0 {
			body += " — " + clean(c.Next[0], 140)
		}
		send(level, c.Label+": "+map[string]string{"auth": "hay que iniciar sesión", "network": "sin conexión", "service": "el servicio falló", "config": "falta configurar", "quota": "límite de espacio o cuota"}[c.Cause], body)
	}
	for key := range prev {
		if _, still := cur[key]; !still {
			send("low", "Nube", "Ya funciona: "+strings.SplitN(key, "|", 2)[0])
		}
	}
	b, _ := json.Marshal(cur)
	agentkit.WriteFile(p, b)
}

func desktopNotify(level, title, body string) {
	urg := map[string]string{"critical": "critical", "low": "low"}[level]
	if urg == "" {
		urg = "normal"
	}
	_ = exec.Command("notify-send", "-a", "Cloud", "-u", urg, "-i", "weather-overcast", title, body).Run()
}

// ---- applying a fix (the same code for the agent, the panel and the timer)

// ApplyFix runs one fix on one service. restart is refused unless the service really failed on its own.
func (g *Agent) ApplyFix(id, typ string) error {
	switch typ {
	case "restart":
		var c *Check
		rep := g.RunDoctor(false)
		for i := range rep.Checks {
			if rep.Checks[i].ID == id {
				c = &rep.Checks[i]
			}
		}
		if c == nil || c.Fix == nil || c.Fix.Type != "restart" {
			return errors.New("nothing to restart: that service is not stopped or failed")
		}
		if c.Cause != "service" {
			return fmt.Errorf("restarting would not help: the cause is %s", c.Cause)
		}
		if id == "dropbox" {
			if g.StartDropbox == nil {
				return errors.New("starting Dropbox is not available")
			}
			return g.StartDropbox()
		}
		r, ok := g.root(id)
		if !ok || r.Unit == "" {
			return errors.New("not a service this agent manages")
		}
		g.Unit("reset-failed", r.Unit) // a unit that failed too often will not start until this is cleared
		if res := g.Unit("restart", r.Unit); res["ok"] != true {
			return errors.New(clean(fmt.Sprint(res["error"]), 120))
		}
		return nil
	case "reconnect":
		if g.Reconnect == nil {
			return errors.New("reconnecting is not available")
		}
		var c *Check
		rep := g.RunDoctor(false)
		for i := range rep.Checks {
			if rep.Checks[i].ID == id {
				c = &rep.Checks[i]
			}
		}
		if c == nil || c.Fix == nil || c.Fix.Type != "reconnect" {
			return errors.New("that service does not need to sign in right now")
		}
		switch id {
		case "drive", "icloud", "gphotos", "dropbox":
			return g.Reconnect(id)
		}
		return errors.New("not a service that signs in")
	}
	return fmt.Errorf("unknown fix %q", typ)
}

// terminal opens a window running a FIXED command: the user types whatever it asks, this code never sees it.
func terminal(title string, argv ...string) error {
	args := append([]string{"--", "xdg-terminal-exec", "--title=" + title}, argv...)
	cmd := exec.Command("uwsm-app", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func realReconnect(id string, c ICloud) error {
	switch id {
	case "drive":
		if r := DefaultDrive().ReauthNow(); r["ok"] != true {
			return errors.New(fmt.Sprint(r["error"]))
		}
		return nil
	case "icloud":
		if c.Configured() {
			return terminal("iCloud", "icloud-setup", "reconnect")
		}
		return terminal("iCloud", "icloud-setup")
	case "gphotos":
		return terminal("GoogleFotos", "gphotos-setup", "reconnect")
	case "dropbox":
		return terminal("Dropbox", "dropbox-cli", "start")
	}
	return errors.New("unknown service")
}

// diagnosisText is what the model gets: the verdict computed by code, with D1.. codes for the fixes it may propose.
func (g *Agent) diagnosisText(rf *refs) string {
	rep := g.RunDoctor(false)
	var b strings.Builder
	b.WriteString("DIAGNÓSTICO DE CUENTAS (lo calcula el código, no lo discutas ni lo suavices):\n")
	n := 0
	for _, c := range rep.Checks {
		line := fmt.Sprintf("  %s: %s", c.Label, c.State)
		if c.Cause != "none" {
			line += " (causa: " + c.Cause + ")"
		}
		if c.Evidence != "" {
			line += " · " + clean(c.Evidence, 120)
		}
		if c.Fix != nil {
			n++
			code := fmt.Sprintf("D%d", n)
			rf.fix[code] = c
			line += fmt.Sprintf(" · ARREGLO %s = %s «%s»", code, c.Fix.Type, c.Fix.Label)
		}
		b.WriteString(line + "\n")
		for _, nx := range c.Next {
			b.WriteString("      siguiente paso: " + clean(nx, 160) + "\n")
		}
	}
	if !rep.Online {
		b.WriteString("  SIN CONEXIÓN: ningún proveedor responde; es la red, no las cuentas\n")
	}
	return b.String()
}
