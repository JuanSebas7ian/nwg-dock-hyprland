package crashagent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The only repairs there are.
const (
	ActRollback  = "rollback"
	ActTitlebars = "block-titlebars"
	ActTiled     = "lower-tiled"
)

const minTiled = 4

type Action struct {
	ID    string
	Label string
}

// System is what the repairs touch.
type System struct {
	Config string                                            // XDG config home
	Run    func(name string, args ...string) (string, error) // omarchy-lastgood, hyprctl
}

var maxTiledRe = regexp.MustCompile(`(?m)^local MAX_TILED = (\d+)$`)

func (s System) tiled() (int, bool) {
	b, err := os.ReadFile(filepath.Join(s.Config, "hypr", "window-guard.lua"))
	if err != nil {
		return 0, false
	}
	m := maxTiledRe.FindSubmatch(b)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(string(m[1]))
	return n, err == nil
}

func (s System) titlebarsBlocked() bool {
	b, _ := os.ReadFile(filepath.Join(s.Config, "hypr", "hyprland.lua"))
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), `require("hypr.no-titlebars")`) {
			return true
		}
	}
	return false
}

// Actions are the repairs that make sense for this event, checked against the system as it is now.
func Actions(s System, ev Event) []Action {
	var out []Action
	if ev.Kind != KindCrash || ev.Program != "Hyprland" || ev.Cause == CauseAborted {
		return out
	}
	if st, err := s.Run("omarchy-lastgood", "status"); err == nil && strings.Contains(st, "current: changed since") {
		out = append(out, Action{ActRollback, "Volver a la última configuración de Hyprland que funcionó"})
	}
	for _, p := range ev.Plugins {
		if p == "hyprbars" && !s.titlebarsBlocked() {
			out = append(out, Action{ActTitlebars, "Bloquear el plugin de barras de título (hyprbars)"})
		}
	}
	if n, ok := s.tiled(); ok && ev.Cause == CauseBorder && n > minTiled {
		out = append(out, Action{ActTiled, fmt.Sprintf("Bajar el máximo de ventanas en mosaico de %d a %d", n, max(n-2, minTiled))})
	}
	return out
}

const noTitlebars = `-- Written by omarchy-crashai: keeps the hyprbars plugin out of Hyprland.
local load_plugin = hl.plugin.load
hl.plugin.load = function(path, ...)
  if tostring(path):find("omarchy-hyprland-titlebars", 1, true) then
    return
  end
  return load_plugin(path, ...)
end
`

// Apply runs one repair. It is checked again first: a stale offer does nothing.
func Apply(s System, ev Event, id string) (string, error) {
	ok := false
	for _, a := range Actions(s, ev) {
		ok = ok || a.ID == id
	}
	if !ok {
		return "", errors.New("ese arreglo ya no corresponde")
	}
	hypr := filepath.Join(s.Config, "hypr")
	switch id {
	case ActRollback:
		out, err := s.Run("omarchy-lastgood", "rollback")
		if err != nil {
			return "", fmt.Errorf("omarchy-lastgood: %v %s", err, out)
		}
		return "Configuración anterior restaurada. En modo seguro, cierra sesión y vuelve a entrar.", nil
	case ActTiled:
		n, _ := s.tiled()
		to := max(n-2, minTiled)
		return s.edit(filepath.Join(hypr, "window-guard.lua"), func(old string) string {
			return maxTiledRe.ReplaceAllString(old, fmt.Sprintf("local MAX_TILED = %d", to))
		}, fmt.Sprintf("Ahora hay como máximo %d ventanas en mosaico por escritorio.", to))
	case ActTitlebars:
		if err := os.WriteFile(filepath.Join(hypr, "no-titlebars.lua"), []byte(noTitlebars), 0o644); err != nil {
			return "", err
		}
		// it has to come before the defaults that load the plugin
		return s.edit(filepath.Join(hypr, "hyprland.lua"), func(old string) string {
			return strings.Replace(old, `require("default.hypr.omarchy")`,
				"require(\"hypr.no-titlebars\")\nrequire(\"default.hypr.omarchy\")", 1)
		}, "Plugin bloqueado. Cierra sesión y vuelve a entrar.")
	}
	return "", errors.New("arreglo desconocido")
}

// edit changes a config file, keeping a copy, and undoes it if Hyprland rejects it.
func (s System) edit(path string, change func(string) string, done string) (string, error) {
	old, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	next := change(string(old))
	if next == string(old) {
		return "", errors.New("no pude editar " + path)
	}
	if err := os.WriteFile(path+".bak.crashai", old, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
		return "", err
	}
	_, _ = s.Run("hyprctl", "reload")
	if out, err := s.Run("hyprctl", "configerrors"); err == nil && strings.TrimSpace(out) != "" {
		_ = os.WriteFile(path, old, 0o644)
		_, _ = s.Run("hyprctl", "reload")
		return "", errors.New("Hyprland rechazó el cambio y lo deshice: " + strings.TrimSpace(out))
	}
	return done + " Copia anterior: " + path + ".bak.crashai", nil
}
