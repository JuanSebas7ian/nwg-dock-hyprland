package vpnagent

import (
	"fmt"
	"sort"
	"strings"
)

// Action is one of the three things the agent can propose. All of them wait for a click.
type Action struct {
	Type     string `json:"type"` // connect | disconnect | leaktest
	Provider string `json:"provider,omitempty"`
	ID       string `json:"id,omitempty"`
	Label    string `json:"label"`
}

const loadHigh = 80

// CheckConnect says why connecting to l is not allowed right now ("" nil = fine). Re-run at click time on a fresh state.
func (s Snapshot) CheckConnect(provider, id string) error {
	l, ok := s.ByID(provider, id)
	if !ok {
		return fmt.Errorf("that location is not in the current list")
	}
	if l.Provider == "surfshark" && !s.SurfsharkReady {
		return fmt.Errorf("Surfshark is not set up on this PC yet (the panel's Accounts screen guides it)")
	}
	if s.Connected && l.Current {
		return fmt.Errorf("already connected to %s", l.Name())
	}
	return nil
}

func (s Snapshot) CheckDisconnect() error {
	if !s.Connected {
		return fmt.Errorf("the VPN is not connected")
	}
	return nil
}

// CheckLeak: the leak test only means something through the tunnel, and it contacts bash.ws (so it waits for a click).
func (s Snapshot) CheckLeak() error {
	if !s.Connected {
		return fmt.Errorf("connect the VPN first: the leak test checks what leaks while it is on")
	}
	return nil
}

type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // info | warn | crit
	Title  string  `json:"title"`
	Action *Action `json:"action,omitempty"`
}

func connectAction(l Loc, prefix string) *Action {
	return &Action{Type: "connect", Provider: l.Provider, ID: l.ID, Label: prefix + l.Name() + " (" + l.Provider + ")"}
}

// betterSameCountry is a less loaded server of the same provider and country, at least 15 points lighter.
func (s Snapshot) betterSameCountry(cur Loc) (Loc, bool) {
	var cands []Loc
	for _, l := range s.Locs {
		if l.Provider == cur.Provider && l.Country == cur.Country && !l.Current && l.Load >= 0 && l.Load <= cur.Load-15 {
			cands = append(cands, l)
		}
	}
	if len(cands) == 0 {
		return Loc{}, false
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Load < cands[j].Load })
	return cands[0], true
}

// Insights are computed from the live state: the model explains them but cannot add or remove one.
func Insights(s Snapshot) []Insight {
	out := []Insight{}
	if s.Connected && s.IPv6Leak {
		out = append(out, Insight{Key: "ipv6-leak", Level: "crit", Title: "IPv6 sale por tu red normal aunque la VPN esté activa: tu proveedor de internet puede verlo. Reconecta o ejecuta la prueba de fugas."})
	}
	if s.Connected {
		for _, id := range []string{"surfshark", "proton"} {
			if a := s.Apps[id]; a.Running && s.Provider != "" && s.Provider != "other" {
				out = append(out, Insight{Key: "app-" + id, Level: "warn", Title: "La app oficial de " + id + " está abierta mientras usas la VPN del panel: dos kill switch a la vez pueden cortar la red. Deja activo solo uno."})
			}
		}
		if l, ok := s.Current(); ok && l.Load >= loadHigh {
			in := Insight{Key: "load-high", Level: "warn", Title: fmt.Sprintf("El servidor actual (%s) va al %d %% de carga: puede ir lento.", l.Name(), l.Load)}
			if b, ok := s.betterSameCountry(l); ok {
				in.Title += fmt.Sprintf(" Hay uno más libre en %s (%d %%).", b.Country, b.Load)
				in.Action = connectAction(b, "Switch to ")
			}
			out = append(out, in)
		}
		if !s.HasIPv4 {
			out = append(out, Insight{Key: "no-ip", Level: "warn", Title: "Estás conectado pero no pude comprobar tu IP pública: puede que el túnel no tenga salida a internet."})
		}
	} else if l, ok := s.LastLoc(); ok && s.CheckConnect(l.Provider, l.ID) == nil {
		out = append(out, Insight{Key: "not-connected", Level: "info", Title: "La VPN está desconectada: tu tráfico sale directo por tu proveedor de internet.", Action: connectAction(l, "Reconnect to ")})
	}
	if s.SurfsharkReady && !s.KeyVerified {
		out = append(out, Insight{Key: "key-unverified", Level: "info", Title: "El par de claves de Surfshark está creado pero sin verificar: si no conecta, hay que registrarlo en la web de Surfshark."})
	}
	if !s.SurfsharkReady {
		hasProton := false
		for _, l := range s.Locs {
			hasProton = hasProton || l.Provider == "proton"
		}
		if !hasProton {
			out = append(out, Insight{Key: "no-setup", Level: "warn", Title: "No hay ninguna VPN configurada (ni Surfshark ni un perfil de Proton): la pantalla Accounts explica cómo."})
		}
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
