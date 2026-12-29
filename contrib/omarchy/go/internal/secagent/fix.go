package secagent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"omarchy/internal/agentkit"
)

// The fixes. The list is closed and only a click runs them: the model cannot. Every action comes from a finding of
// the current scan, says beforehand what it will do, and keeps what undoing it needs.

// Action is the one thing the agent can do about a finding.
type Action struct {
	Kind    string `json:"kind"` // chmod | move | group | update | check | chrome
	Label   string `json:"label"`
	Preview string `json:"preview"`
}

// Done is a change made, with what reverting it takes.
type Done struct {
	Key   string `json:"key"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Mode  uint32 `json:"mode,omitempty"`
	At    int64  `json:"at"`
}

// Groups are the only memberships the agent can remove.
var Groups = map[string]string{"group-docker": "docker", "group-input": "input"}

func doneFile() string { return filepath.Join(agentkit.StateDir(widget), "done.json") }

func History() []Done {
	var d []Done
	b, _ := os.ReadFile(doneFile())
	_ = json.Unmarshal(b, &d)
	return d
}

func findDone(key string) (Done, bool) {
	for _, d := range History() {
		if d.Key == key {
			return d, true
		}
	}
	return Done{}, false
}

// Record keeps one entry per finding; Forget drops it once undone.
func Record(d Done) {
	saveHistory(append(without(d.Key), d))
	agentkit.Audit{Path: filepath.Join(agentkit.StateDir(widget), "actions.jsonl")}.Log(d.Kind, d.Key+" "+d.From+" -> "+d.To)
}

func Forget(key string) { saveHistory(without(key)) }

func without(key string) []Done {
	return slices.DeleteFunc(History(), func(d Done) bool { return d.Key == key })
}

func saveHistory(d []Done) {
	b, _ := json.Marshal(d)
	agentkit.WriteFile(doneFile(), b)
}

func (e Env) Vault() string { return e.p(".local", "share", "omarchy-secai", "vault") }

func (e Env) long(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return e.p(rest)
	}
	return path
}

// plan says what can be done about a finding (nil: nothing here) and what is left to the person.
func (e Env) plan(f Finding) (*Action, []string) {
	switch k := f.Key; {
	case strings.HasPrefix(k, "perm-"):
		return &Action{"chmod", "Close permissions", "Deja " + e.short(f.Path) + " legible solo por ti. Se puede deshacer."}, nil
	case strings.HasPrefix(k, "stray-") && k != "stray-more":
		return &Action{"move", "Move to vault", "Mueve el archivo a " + e.short(e.Vault()) + " (solo tú puedes entrar). No se abre ni se borra. Si un programa lo usaba desde ahí, deshazlo."},
			[]string{"Decide dónde guardarlo de forma definitiva; si es una copia que ya no usas, bórralo tú."}
	case Groups[k] != "":
		g := Groups[k]
		if _, ok := findDone(k); ok {
			return nil, []string{"Ya te quité del grupo " + g + ": falta cerrar sesión y volver a entrar."}
		}
		warn := "Docker pedirá «sudo docker»; los contenedores en marcha siguen."
		if g == "input" {
			warn = "El dictado con atajo o algunos mandos podrían dejar de funcionar."
		}
		return &Action{"group", "Remove from " + g, "Abre una terminal que ejecuta «sudo gpasswd -d» para sacarte del grupo " + g + ". " + warn + " Se puede deshacer."},
			[]string{"Después cierra sesión para que surta efecto."}
	case strings.HasPrefix(k, "pkg-"), strings.HasPrefix(k, "kev-"), strings.HasPrefix(k, "exploited-"):
		var guide []string
		if strings.HasPrefix(k, "exploited-") {
			guide = []string{"Este aviso sale por el nombre del programa, no por tu versión: si ya actualizaste, márcalo como aceptado."}
		}
		return &Action{"update", "Open update", "Abre «omarchy update» en una terminal; tú confirmas. Omarchy crea antes un punto de restauración."}, guide
	case strings.HasPrefix(k, "git-"):
		return &Action{"check", "Check authors", "Mira quién escribió esos archivos en el historial de git. No los abre ni cambia nada."},
			[]string{"Si tienen claves tuyas: cámbialas primero y sácalas del historial."}
	case strings.HasPrefix(k, "chrome-ext-"):
		return &Action{"chrome", "Copy address", "Copia chrome://extensions al portapapeles; pégalo en Chrome."},
			[]string{"Quita las que no uses o no reconozcas."}
	case k == "accounts-due":
		return nil, []string{"Abre la pestaña Accounts: revisa cada una en su página y pulsa Done."}
	case k == "sys-cpu-vuln-tsa":
		return nil, []string{"Se corrige con una BIOS que traiga microcódigo nuevo.", "Ejecuta contrib/omarchy/bios/bios-update.sh prep y actualiza con EZ Flash desde la BIOS."}
	case k == "sys-secureboot" || k == "sys-lockdown" || k == "sys-hsi-amd.platformsecureboot":
		return nil, []string{"Activar Secure Boot hoy dejaría sin cargar los módulos de NVIDIA y del mando.", "Mientras tanto, el PIN del TPM protege el disco; puedes aceptar este riesgo."}
	case strings.HasPrefix(k, "sys-hsi-"):
		return nil, []string{"Es un ajuste de la BIOS: busca la opción en la configuración avanzada, o acepta el riesgo."}
	case strings.HasPrefix(k, "ssh-nopass-"):
		return nil, []string{f.Fix}
	}
	return nil, nil
}

// Fix runs the actions that need neither root nor a window: chmod, move and check.
func Fix(e Env, r Report, key string) (string, error) {
	for _, f := range r.Findings {
		if f.Key != key || f.Action == nil {
			continue
		}
		switch f.Action.Kind {
		case "chmod":
			info, err := os.Lstat(f.Path)
			if err != nil {
				return "", err
			}
			if _, err := Tighten(r, key); err != nil {
				return "", err
			}
			Record(Done{Key: key, Kind: "chmod", Label: "Permissions closed: " + e.short(f.Path), From: f.Path, Mode: uint32(info.Mode().Perm()), At: e.Now().Unix()})
			return "Permisos cerrados.", nil
		case "move":
			return e.move(key, e.long(strings.TrimPrefix(key, "stray-")))
		case "check":
			return e.authors(e.long(strings.TrimPrefix(key, "git-")), strings.Split(f.Evidence, ", "))
		}
		return "", errors.New("esa acción se abre en una ventana")
	}
	return "", errors.New("no hay nada que el agente pueda hacer con eso")
}

// ownFile accepts a regular file inside the home whose path has no links in it.
func (e Env) ownFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("el archivo cambió; vuelve a revisar")
	}
	home, err1 := filepath.EvalSymlinks(e.Home)
	real, err2 := filepath.EvalSymlinks(path)
	rel, err3 := filepath.Rel(e.Home, path)
	if err1 != nil || err2 != nil || err3 != nil || strings.HasPrefix(rel, "..") || real != filepath.Join(home, rel) {
		return nil, errors.New("no toco enlaces ni archivos fuera de tu carpeta")
	}
	return info, nil
}

func (e Env) move(key, from string) (string, error) {
	info, err := e.ownFile(from)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(e.Vault(), 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(e.Vault(), 0o700); err != nil {
		return "", err
	}
	to := filepath.Join(e.Vault(), filepath.Base(from))
	for i := 2; exists(to); i++ {
		to = filepath.Join(e.Vault(), fmt.Sprintf("%d-%s", i, filepath.Base(from)))
	}
	if err := os.Rename(from, to); err != nil {
		return "", err
	}
	if err := os.Chmod(to, 0o600); err != nil {
		return "", err
	}
	Record(Done{Key: key, Kind: "move", Label: "Moved to vault: " + filepath.Base(from), From: from, To: to, Mode: uint32(info.Mode().Perm()), At: e.Now().Unix()})
	return "Movido a " + e.short(to), nil
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// Undo reverts a chmod or a move.
func Undo(e Env, key string) (string, error) {
	d, ok := findDone(key)
	if !ok {
		return "", errors.New("no hay nada que deshacer")
	}
	switch d.Kind {
	case "chmod":
		if _, err := e.ownFile(d.From); err != nil {
			return "", err
		}
		if err := os.Chmod(d.From, os.FileMode(d.Mode)&0o777); err != nil {
			return "", err
		}
	case "move":
		if _, err := e.ownFile(d.To); err != nil {
			return "", err
		}
		if exists(d.From) {
			return "", errors.New("ya hay un archivo en el sitio original; no lo piso")
		}
		if err := os.Rename(d.To, d.From); err != nil {
			return "", err
		}
		if err := os.Chmod(d.From, os.FileMode(d.Mode)&0o777); err != nil {
			return "", err
		}
	default:
		return "", errors.New("eso se deshace en una ventana")
	}
	Forget(key)
	agentkit.Audit{Path: filepath.Join(agentkit.StateDir(widget), "actions.jsonl")}.Log("undo", key)
	return "Deshecho.", nil
}

// authors tells files written by someone else (examples that came with a cloned project) from the user's own,
// using only git's history.
func (e Env) authors(repo string, files []string) (string, error) {
	git := func(args ...string) (string, error) {
		out, err := e.Run("git", append([]string{"-C", repo, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
		return strings.TrimSpace(out), err
	}
	me, _ := git("config", "user.email")
	login := ""
	if m := ownerRe.FindSubmatch(e.read(e.p(".config", "gh", "hosts.yml"))); m != nil {
		login = strings.ToLower(string(m[1]))
	}
	if me == "" && login == "" {
		return "", errors.New("no sé cuál es tu correo de git: no puedo distinguirlo")
	}
	mine, other := 0, 0
	for _, f := range files {
		out, err := git("log", "--format=%ae", "--", f)
		if err != nil || out == "" {
			continue
		}
		own := false
		for _, a := range strings.Split(strings.ToLower(out), "\n") {
			own = own || (me != "" && a == strings.ToLower(me)) || (login != "" && strings.Contains(a, login))
		}
		if own {
			mine++
		} else {
			other++
		}
	}
	switch {
	case mine > 0:
		return fmt.Sprintf("%d de esos archivos los tocaste tú: revisa que no tengan claves reales.", mine), nil
	case other > 0:
		return fmt.Sprintf("Los %d archivos revisados los escribieron otras personas: parecen ejemplos del proyecto. Puedes aceptar el riesgo.", other), nil
	}
	return "", errors.New("no encontré esos archivos en el historial")
}
