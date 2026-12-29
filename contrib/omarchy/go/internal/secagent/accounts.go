package secagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Account is something the code can see is used from this PC. What happens on the provider's side (two-step
// verification, open sessions, connected apps) cannot be read without signing in, so the user checks it.
type Account struct {
	ID, Name, URL, Check string
	seen                 []string // files or rclone types that show it is in use
}

var catalog = []Account{
	{ID: "google", Name: "Google", URL: "https://myaccount.google.com/security-checkup", Check: "verificación en dos pasos o llave de acceso, dispositivos, apps conectadas, correo de recuperación", seen: []string{".config/omarchy-gcal/token.json", "rclone:drive", "rclone:googlephotos"}},
	{ID: "github", Name: "GitHub", URL: "https://github.com/settings/security", Check: "2FA, sesiones, llaves SSH, tokens y apps autorizadas", seen: []string{".config/gh/hosts.yml"}},
	{ID: "apple", Name: "Apple", URL: "https://account.apple.com", Check: "dispositivos de confianza, números de recuperación", seen: []string{"rclone:iclouddrive"}},
	{ID: "dropbox", Name: "Dropbox", URL: "https://www.dropbox.com/account/security", Check: "2FA, dispositivos y apps vinculadas", seen: []string{".dropbox/info.json"}},
	{ID: "anthropic", Name: "Claude", URL: "https://claude.ai/settings/account", Check: "sesiones abiertas y conectores autorizados", seen: []string{".claude/.credentials.json"}},
	{ID: "openai", Name: "OpenAI", URL: "https://chatgpt.com/#settings/Security", Check: "2FA y sesiones", seen: []string{".codex/auth.json"}},
	{ID: "spotify", Name: "Spotify", URL: "https://www.spotify.com/account/apps/", Check: "apps con acceso; cierra sesión en todas partes si dudas", seen: []string{".config/omarchy-spotify/token.json"}},
	{ID: "surfshark", Name: "Surfshark", URL: "https://my.surfshark.com/", Check: "2FA y claves WireGuard registradas", seen: []string{".config/omarchy-vpn/surfshark.json"}},
}

// ReviewEvery is how long a manual account review stays valid.
const ReviewEvery = 90 * 24 * time.Hour

func (e Env) reviewsPath() string {
	return filepath.Join(e.State, "omarchy-agents", "security", "accounts.json")
}

// Reviews maps account id to the last time the user said it was checked.
func (e Env) Reviews() map[string]int64 {
	m := map[string]int64{}
	_ = json.Unmarshal(e.read(e.reviewsPath()), &m)
	return m
}

// Detected lists the accounts this PC shows signs of using. Token contents are never read.
func (e Env) Detected() []Account {
	types := map[string]bool{}
	for _, line := range strings.Split(string(e.read(e.p(".config", "rclone", "rclone.conf"))), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "type" {
			types[strings.TrimSpace(v)] = true
		}
	}
	var out []Account
	for _, a := range catalog {
		for _, sign := range a.seen {
			if t, ok := strings.CutPrefix(sign, "rclone:"); ok {
				if !types[t] {
					continue
				}
			} else if _, err := os.Stat(e.p(sign)); err != nil {
				continue
			}
			out = append(out, a)
			break
		}
	}
	return out
}

func (s *scan) accounts() {
	done := s.e.Reviews()
	var due []string
	for _, a := range s.e.Detected() {
		if at := done[a.ID]; at == 0 || s.e.Now().Sub(time.Unix(at, 0)) > ReviewEvery {
			due = append(due, a.Name)
		}
	}
	if len(due) > 0 {
		s.add(Finding{Key: "accounts-due", Level: "medium", Area: "cuentas", Title: fmt.Sprintf("%d cuentas sin revisar en los últimos 90 días", len(due)),
			Evidence: strings.Join(due, ", "), Fix: "omarchy-secai accounts muestra qué mirar en cada una."})
	}
}
