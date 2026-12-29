// Package secagent is the local security agent: the code finds, the local model only explains. It reads names,
// permissions and settings; it never reads passwords, signs in or sends anything out.
package secagent

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

type Finding struct {
	Key      string   `json:"key"`
	Level    string   `json:"level"` // critical | high | medium | low | info
	Area     string   `json:"area"`
	Title    string   `json:"title"`
	Evidence string   `json:"evidence"`
	Fix      string   `json:"fix"`
	Path     string   `json:"path,omitempty"` // only on findings the permission repair can act on
	URL      string   `json:"url,omitempty"`
	Accepted bool     `json:"accepted,omitempty"`
	Action   *Action  `json:"action,omitempty"` // what the agent can do, on a click
	Guide    []string `json:"guide,omitempty"`  // what is left to the person
}

type Report struct {
	At       int64     `json:"at"`
	Verdict  string    `json:"verdict"` // clean | attention | risk
	Findings []Finding `json:"findings"`
	Checked  []string  `json:"checked"`
	Partial  []string  `json:"partial,omitempty"`
}

// Env is what the scan reads; tests point it at a fake home.
type Env struct {
	Home    string
	Cmdline string // /proc/cmdline
	PINMark string // /var/lib/omarchy/tpm2-pin
	State   string // $XDG_STATE_HOME
	Run     func(name string, args ...string) (string, error)
	Now     func() time.Time
}

var rank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

func (e Env) p(parts ...string) string { return filepath.Join(append([]string{e.Home}, parts...)...) }
func (e Env) read(path string) []byte {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil
	}
	b, _ := os.ReadFile(path)
	return b
}

func (e Env) short(path string) string {
	if rel, err := filepath.Rel(e.Home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return path
}

type scan struct {
	e Env
	r Report
}

func (s *scan) add(f Finding) {
	f.Title, f.Evidence, f.Fix = agentkit.Clean(f.Title, 160), agentkit.Clean(f.Evidence, 300), agentkit.Clean(f.Fix, 300)
	s.r.Findings = append(s.r.Findings, f)
}

// Scan runs every check and changes nothing.
func Scan(e Env, accepted map[string]bool) Report {
	s := &scan{e: e, r: Report{At: e.Now().Unix()}}
	for _, step := range []struct {
		name string
		fn   func(*scan)
	}{
		{"sistema (omarchy-hw security)", (*scan).system},
		{"privilegios", (*scan).privileges},
		{"credenciales en disco", (*scan).credentials},
		{"secretos sueltos", (*scan).stray},
		{"llaves SSH", (*scan).sshKeys},
		{"repositorios git", (*scan).repos},
		{"extensiones de Chrome", (*scan).extensions},
		{"respaldo", (*scan).backup},
		{"desbloqueo del disco", (*scan).unlock},
		{"amenazas publicadas", (*scan).threats},
		{"cuentas", (*scan).accounts},
	} {
		s.r.Checked = append(s.r.Checked, step.name)
		step.fn(s)
	}
	for i := range s.r.Findings {
		f := &s.r.Findings[i]
		f.Accepted = accepted[f.Key] && f.Level != "critical"
		f.Action, f.Guide = e.plan(*f)
	}
	sort.SliceStable(s.r.Findings, func(i, j int) bool { return rank[s.r.Findings[i].Level] < rank[s.r.Findings[j].Level] })
	s.r.Verdict = "clean"
	for _, f := range s.r.Findings {
		if f.Accepted {
			continue
		}
		switch f.Level {
		case "critical", "high":
			s.r.Verdict = "risk"
			return s.r
		case "medium":
			s.r.Verdict = "attention"
		}
	}
	return s.r
}

func (s *scan) system() {
	out, err := s.e.Run("omarchy-hw", "security")
	var rep struct {
		Findings []struct {
			Key, Level, Title, Evidence, Fix string
			Accepted                         bool
		}
	}
	if json.Unmarshal([]byte(out), &rep) != nil || (err != nil && len(rep.Findings) == 0) {
		s.r.Partial = append(s.r.Partial, "omarchy-hw security no respondió: el sistema quedó sin revisar")
		return
	}
	for _, f := range rep.Findings {
		if f.Accepted || f.Level == "info" {
			continue
		}
		s.add(Finding{Key: "sys-" + f.Key, Level: f.Level, Area: "sistema", Title: f.Title, Evidence: f.Evidence, Fix: f.Fix})
	}
}

var anyCommandRe = regexp.MustCompile(`NOPASSWD:\s*(ALL\b|/\S*/(bash|sh|zsh|fish|su|env|python3?|perl|tee|cp|dd)\b)`)

func (s *scan) privileges() {
	out, err := s.e.Run("id", "-nG")
	if err != nil {
		s.r.Partial = append(s.r.Partial, "grupos del usuario")
	}
	groups := map[string]bool{}
	for _, g := range strings.Fields(out) {
		groups[g] = true
	}
	if groups["docker"] {
		s.add(Finding{Key: "group-docker", Level: "high", Area: "privilegios", Title: "Tu usuario está en el grupo docker",
			Evidence: "Cualquier programa que corra como tú puede volverse administrador sin contraseña.",
			Fix:      "sudo gpasswd -d $USER docker y usa «sudo docker» o Docker sin root (afecta a tus contenedores)."})
	}
	if groups["input"] {
		s.add(Finding{Key: "group-input", Level: "medium", Area: "privilegios", Title: "Tu usuario está en el grupo input",
			Evidence: "Cualquier programa que corra como tú puede leer lo que escribes, contraseñas incluidas.",
			Fix:      "sudo gpasswd -d $USER input (puede romper los atajos del dictado o de mandos)."})
	}
	if groups["disk"] {
		s.add(Finding{Key: "group-disk", Level: "high", Area: "privilegios", Title: "Tu usuario está en el grupo disk",
			Evidence: "Permite leer y escribir los discos sin permisos de archivo.", Fix: "sudo gpasswd -d $USER disk"})
	}
	if sudo, _ := s.e.Run("sudo", "-n", "-l"); sudo != "" {
		for _, line := range strings.Split(sudo, "\n") {
			if anyCommandRe.MatchString(line) {
				s.add(Finding{Key: "sudo-nopasswd", Level: "high", Area: "privilegios", Title: "sudo sin contraseña para cualquier cosa",
					Evidence: line, Fix: "Quita esa línea con visudo (mira /etc/sudoers.d)."})
				break
			}
		}
	} else {
		s.r.Partial = append(s.r.Partial, "reglas de sudo")
	}
}

// credentialFiles are known places where tokens live. Only their permissions are looked at.
var credentialFiles = []string{
	".config/rclone/rclone.conf", ".config/omarchy-backup/.env", ".config/omarchy-backup/restic-password",
	".config/gh/hosts.yml", ".git-credentials", ".netrc", ".aws/credentials", ".docker/config.json",
	".config/omarchy-google/client.json", ".config/omarchy-gcal/token.json", ".config/omarchy-spotify/token.json",
	".config/omarchy-vpn/surfshark.json", ".claude/.credentials.json", ".codex/auth.json", ".pi/agent/auth.json",
	".gemini/oauth_creds.json", ".local/share/opencode/auth.json", ".cache/spotify-player/user_client_token.json",
}

func (s *scan) credentials() {
	home, err := os.Stat(s.e.Home)
	closed := err == nil && home.Mode().Perm()&0o077 == 0
	if err == nil && !closed {
		s.add(Finding{Key: "home-open", Level: "medium", Area: "secretos", Title: "Otros usuarios pueden entrar en tu carpeta personal",
			Evidence: fmt.Sprintf("permisos %o", home.Mode().Perm()), Fix: "chmod 700 ~"})
	}
	for _, rel := range credentialFiles {
		path := s.e.p(rel)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 == 0 {
			continue
		}
		level := "medium"
		if closed {
			level = "low" // the closed home already keeps others out
		}
		s.add(Finding{Key: "perm-" + rel, Level: level, Area: "secretos", Title: "Credencial legible por otros: " + s.e.short(path),
			Evidence: fmt.Sprintf("permisos %o", info.Mode().Perm()), Fix: "chmod 600 (lo hace «omarchy-secai open»).", Path: path})
	}
	for _, rel := range []string{".git-credentials", ".netrc"} {
		if _, err := os.Stat(s.e.p(rel)); err == nil {
			s.add(Finding{Key: "plain-" + rel, Level: "medium", Area: "secretos", Title: "Contraseñas en texto plano en ~/" + rel,
				Evidence: "El archivo existe.", Fix: "Usa el llavero (gh auth setup-git) y borra el archivo."})
		}
	}
	var docker struct {
		Auths map[string]struct{ Auth string }
	}
	if json.Unmarshal(s.e.read(s.e.p(".docker", "config.json")), &docker) == nil {
		for _, a := range docker.Auths {
			if a.Auth != "" {
				s.add(Finding{Key: "plain-docker", Level: "medium", Area: "secretos", Title: "Docker guarda una contraseña sin cifrar",
					Evidence: "~/.docker/config.json", Fix: "docker logout, o configura un «credsStore»."})
				break
			}
		}
	}
}

var strayRe = regexp.MustCompile(`(?i)^(client_secret.*\.json|.*\.(pem|p12|pfx|ppk)|id_(rsa|ed25519|ecdsa)|\.env|.*(recovery|backup)[-_ ]?codes?.*|.*(password|contraseñ|passwd).*\.(txt|csv|md)|.*\.kdbx)$`)

var keysToAccountRe = regexp.MustCompile(`(?i)((recovery|backup)[-_ ]?codes?|password|contraseñ|passwd|^id_(rsa|ed25519|ecdsa)$)`)

// skipDir keeps the walk out of private notes and out of bulky generated trees.
func skipDir(name string) bool {
	switch name {
	case "Privado", "Asistente", "node_modules", ".git", ".venv", "venv", "target", "vendor", "__pycache__":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func (s *scan) walk(root string, depth int, budget *int, visit func(path string, d fs.DirEntry)) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if *budget <= 0 {
			return fs.SkipAll
		}
		*budget--
		if d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			if path != root && (skipDir(d.Name()) || strings.Count(rel, string(filepath.Separator)) >= depth) {
				return fs.SkipDir
			}
		}
		visit(path, d)
		return nil
	})
}

func (s *scan) stray() {
	budget, found := 20000, []string{}
	for _, dir := range []string{"Documents", "Downloads", "Desktop", "Pictures"} {
		s.walk(s.e.p(dir), 3, &budget, func(path string, d fs.DirEntry) {
			if d.Type().IsRegular() && strayRe.MatchString(d.Name()) {
				found = append(found, s.e.short(path))
			}
		})
	}
	if budget <= 0 {
		s.r.Partial = append(s.r.Partial, "secretos sueltos: demasiados archivos, revisión incompleta")
	}
	for i, path := range found {
		if i == 15 {
			s.add(Finding{Key: "stray-more", Level: "medium", Area: "secretos", Title: fmt.Sprintf("Hay %d archivos sensibles más", len(found)-15), Evidence: "lista recortada", Fix: "Revisa esas carpetas."})
			break
		}
		level := "medium"
		if keysToAccountRe.MatchString(filepath.Base(path)) {
			level = "high" // opens an account by itself
		}
		s.add(Finding{Key: "stray-" + path, Level: level, Area: "secretos", Title: "Archivo sensible suelto: " + path,
			Evidence: "Se reconoce por el nombre; no se abrió.", Fix: "Muévelo a un lugar protegido o bórralo si es una copia."})
	}
}

// unencrypted reports whether an OpenSSH private key has no passphrase.
func unencrypted(b []byte) bool {
	text := string(b)
	if strings.Contains(text, "BEGIN OPENSSH PRIVATE KEY") {
		body := text[strings.Index(text, "KEY-----")+8:]
		if i := strings.Index(body, "-----END"); i >= 0 {
			body = body[:i]
		}
		raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(body), ""))
		// "openssh-key-v1\0", then the cipher name as a length-prefixed string
		return err == nil && len(raw) > 23 && string(raw[19:23]) == "none"
	}
	return strings.Contains(text, "PRIVATE KEY-----") && !strings.Contains(text, "ENCRYPTED")
}

func (s *scan) sshKeys() {
	entries, _ := os.ReadDir(s.e.p(".ssh"))
	for _, d := range entries {
		if strings.HasSuffix(d.Name(), ".pub") {
			continue
		}
		b := s.e.read(s.e.p(".ssh", d.Name()))
		if unencrypted(b) {
			s.add(Finding{Key: "ssh-nopass-" + d.Name(), Level: "medium", Area: "secretos", Title: "Llave SSH sin frase: " + d.Name(),
				Evidence: "Quien copie el archivo puede usarla.", Fix: "ssh-keygen -p -f ~/.ssh/" + d.Name()})
		}
	}
	n := 0
	for _, line := range strings.Split(string(s.e.read(s.e.p(".ssh", "authorized_keys"))), "\n") {
		if l := strings.TrimSpace(line); l != "" && !strings.HasPrefix(l, "#") {
			n++
		}
	}
	if n > 0 {
		s.add(Finding{Key: fmt.Sprintf("ssh-authorized-%d", n), Level: "low", Area: "cuentas", Title: fmt.Sprintf("%d llaves pueden entrar por SSH", n),
			Evidence: "~/.ssh/authorized_keys", Fix: "Borra las que no reconozcas."})
	}
}

var trackedRe = regexp.MustCompile(`(?i)(^|/)(\.env(\.[a-z]+)?|client_secret[^/]*\.json|id_(rsa|ed25519)|[^/]+\.(pem|p12|pfx|key))$`)
var exampleRe = regexp.MustCompile(`(?i)(example|sample|template|test|fixture)`)

func (s *scan) repos() {
	budget, repos := 30000, []string{}
	for _, dir := range []string{"src", "Proyectos", "ai/projects"} {
		s.walk(s.e.p(dir), 4, &budget, func(path string, d fs.DirEntry) {
			if d.IsDir() && len(repos) < 150 {
				if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
					repos = append(repos, path)
				}
			}
		})
	}
	for _, repo := range repos {
		out, err := s.e.Run("git", "-C", repo, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "ls-files")
		if err != nil {
			continue
		}
		var hits []string
		for _, f := range strings.Split(out, "\n") {
			// certificate bundles are public
			if trackedRe.MatchString(f) && !exampleRe.MatchString(f) && filepath.Base(f) != "cacert.pem" {
				hits = append(hits, f)
			}
		}
		if len(hits) > 0 {
			level := "medium"
			if s.foreign(repo) {
				level = "info" // someone else's public code, cloned
			}
			s.add(Finding{Key: "git-" + s.e.short(repo), Level: level, Area: "secretos", Title: fmt.Sprintf("Posibles secretos guardados en git: %s", s.e.short(repo)),
				Evidence: strings.Join(hits[:min(len(hits), 4)], ", "), Fix: "Si tienen claves reales: cámbialas y sácalas del repositorio y de su historial."})
		}
	}
}

var ownerRe = regexp.MustCompile(`(?m)^\s*user:\s*(\S+)`)
var originRe = regexp.MustCompile(`github\.com[:/]([^/]+)/`)

// foreign is true only when both the user's GitHub name and the repository's owner are known and differ.
func (s *scan) foreign(repo string) bool {
	me := ownerRe.FindSubmatch(s.e.read(s.e.p(".config", "gh", "hosts.yml")))
	out, err := s.e.Run("git", "-C", repo, "config", "--get", "remote.origin.url")
	owner := originRe.FindStringSubmatch(out)
	return me != nil && err == nil && owner != nil && !strings.EqualFold(string(me[1]), owner[1])
}

var broad = map[string]bool{"<all_urls>": true, "*://*/*": true, "http://*/*": true, "https://*/*": true}
var powerful = map[string]bool{"debugger": true, "nativeMessaging": true, "cookies": true, "webRequest": true, "history": true, "proxy": true, "clipboardRead": true}

type manifest struct {
	Name            string
	DefaultLocale   string `json:"default_locale"`
	Permissions     []any
	HostPermissions []string                     `json:"host_permissions"`
	ContentScripts  []struct{ Matches []string } `json:"content_scripts"`
}

func (s *scan) extensionName(dir string, m manifest) string {
	key, ok := strings.CutPrefix(m.Name, "__MSG_")
	if !ok {
		return m.Name
	}
	key = strings.TrimSuffix(key, "__")
	var msgs map[string]struct{ Message string }
	_ = json.Unmarshal(s.e.read(filepath.Join(dir, "_locales", m.DefaultLocale, "messages.json")), &msgs)
	for k, v := range msgs {
		if strings.EqualFold(k, key) {
			return v.Message
		}
	}
	return m.Name
}

func (s *scan) extensions() {
	dirs, _ := filepath.Glob(s.e.p(".config/google-chrome/*/Extensions/*/*"))
	var names []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		var m manifest
		if json.Unmarshal(s.e.read(filepath.Join(dir, "manifest.json")), &m) != nil {
			continue
		}
		id := filepath.Base(filepath.Dir(dir))
		if seen[id] {
			continue
		}
		hosts := append([]string{}, m.HostPermissions...)
		for _, c := range m.ContentScripts {
			hosts = append(hosts, c.Matches...)
		}
		strong := []string{}
		for _, p := range m.Permissions {
			if v, ok := p.(string); ok {
				hosts = append(hosts, v)
				if powerful[v] {
					strong = append(strong, v)
				}
			}
		}
		all := false
		for _, h := range hosts {
			all = all || broad[h]
		}
		if all && len(strong) > 0 {
			seen[id] = true
			names = append(names, agentkit.Clean(s.extensionName(dir, m), 50)+" ("+strings.Join(strong, ", ")+")")
		}
	}
	if len(names) > 0 {
		sort.Strings(names)
		s.add(Finding{Key: fmt.Sprintf("chrome-ext-%d", len(names)), Level: "low", Area: "navegador",
			Title:    fmt.Sprintf("%d extensiones de Chrome pueden ver todas las páginas y tienen permisos fuertes", len(names)),
			Evidence: strings.Join(names, "; "), Fix: "En chrome://extensions quita las que no uses o no reconozcas."})
	}
}

func (s *scan) backup() {
	var st struct {
		OK bool
		At int64
	}
	b := s.e.read(filepath.Join(s.e.State, "omarchy-backup", "status.json"))
	if json.Unmarshal(b, &st) != nil {
		s.add(Finding{Key: "backup-none", Level: "medium", Area: "respaldo", Title: "No hay registro de respaldo", Evidence: "sin status.json", Fix: "Ejecuta omarchy-backup."})
		return
	}
	age := s.e.Now().Sub(time.Unix(st.At, 0))
	if !st.OK || age > 72*time.Hour {
		s.add(Finding{Key: "backup-stale", Level: "medium", Area: "respaldo", Title: "El respaldo cifrado está atrasado o falló",
			Evidence: fmt.Sprintf("último intento hace %d días, correcto: %v", int(age.Hours()/24), st.OK), Fix: "Ejecuta omarchy-backup y revisa last.log."})
	}
}

// threats takes what omarchy-secwatch (Rust) matched against the public advisory lists.
func (s *scan) threats() {
	t := s.e.Threats()
	if t.At == 0 || s.e.Now().Sub(time.Unix(t.At, 0)) > 48*time.Hour {
		s.add(Finding{Key: "intel-stale", Level: "low", Area: "amenazas", Title: "La inteligencia de amenazas está desactualizada",
			Evidence: "omarchy-secwatch no ha escrito en 48 horas.", Fix: "systemctl --user restart omarchy-secwatch"})
	}
	for _, i := range t.Items {
		if rank[i.Level] == 0 && i.Level != "critical" {
			continue // a level this side does not know
		}
		s.add(Finding{Key: i.Key, Level: i.Level, Area: "amenazas", Title: i.Title, Evidence: i.Evidence, Fix: i.Fix, URL: i.URL})
	}
}

// Threats is threats.json, written by omarchy-secwatch.
type Threats struct {
	At      int64    `json:"at"`
	Sources []Source `json:"sources"`
	Items   []struct {
		Key, Level, Title, Evidence, Fix, URL string
	} `json:"items"`
}

type Source struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	OK      bool   `json:"ok"`
	Fetched int64  `json:"fetched"`
}

func (e Env) Threats() Threats {
	var t Threats
	_ = json.Unmarshal(e.read(filepath.Join(e.State, "omarchy-agents", "security", "threats.json")), &t)
	return t
}

// tpmPIN reads the yes/no mark left when the PIN was enrolled (the LUKS header itself needs root). The one written by
// root wins; the user one covers an enrolment made before the mark existed.
func (e Env) tpmPIN() bool {
	mark := e.read(e.PINMark)
	if len(mark) == 0 {
		mark = e.read(filepath.Join(e.State, "omarchy-agents", "security", "tpm-pin"))
	}
	return strings.TrimSpace(string(mark)) == "yes"
}

// unlock warns when the disk opens with the TPM alone: the published volume-swap attack applies to that setup.
func (s *scan) unlock() {
	cmd := string(s.e.read(s.e.Cmdline))
	if strings.Contains(cmd, "tpm2-device") && !strings.Contains(cmd, "tpm2-measure-pcr") && !s.e.tpmPIN() {
		s.add(Finding{Key: "tpm-unlock-alone", Level: "medium", Area: "cifrado", Title: "El disco se abre solo con el TPM",
			Evidence: "Con Secure Boot apagado y sin PIN, quien tenga el PC entero puede obtener la llave (ataques publicados de arranque alterno y cambio de volumen).",
			Fix:      "Añade un PIN al TPM (systemd-cryptenroll --tpm2-with-pin=yes); conserva tu frase como respaldo.",
			URL:      "https://oddlama.org/blog/bypassing-disk-encryption-with-tpm2-unlock/"})
	}
}
