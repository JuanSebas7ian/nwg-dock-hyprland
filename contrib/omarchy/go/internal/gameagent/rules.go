package gameagent

import (
	"fmt"
	"strings"
	"time"
)

// Action is one of the three things the agent can propose. All of them wait for a click.
type Action struct {
	Type  string `json:"type"` // game_on | game_off | thaw
	Label string `json:"label"`
}

const (
	staleAuto   = 30 * time.Minute // switched on by a game that is gone
	staleManual = 2 * time.Hour    // switched on by hand and forgotten
	pressWarn   = 25.0
	pressCrit   = 50.0
	upWarn      = 500
	vramLowMB   = 512
	gpuWarnC    = 83.0
	gpuCritC    = 90.0
	cpuWarnC    = 88.0
	cpuCritC    = 95.0
)

func (s Snapshot) CheckOn() error {
	if s.State.On {
		return fmt.Errorf("game mode is already on")
	}
	return nil
}

func (s Snapshot) CheckOff() error {
	if !s.State.On {
		return fmt.Errorf("game mode is already off")
	}
	return nil
}

// CheckThaw: only background units left frozen with the mode off; with the mode on the freezing is on purpose.
func (s Snapshot) CheckThaw() error {
	if s.State.On {
		return fmt.Errorf("game mode is on: those jobs are frozen on purpose (switch it off to resume them)")
	}
	if len(s.Leftover) == 0 {
		return fmt.Errorf("no background job is left frozen")
	}
	return nil
}

type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // info | warn | crit
	Title  string  `json:"title"`
	Action *Action `json:"action,omitempty"`
}

func (s Snapshot) sinceOn() time.Duration {
	if t, err := time.Parse(time.RFC3339, s.State.Since); err == nil {
		return s.Now.Sub(t)
	}
	return 0
}

// Insights are computed from the live state: the model explains them but cannot add or remove one.
func Insights(s Snapshot) []Insight {
	out := []Insight{}
	add := func(key, level, title string, a *Action) {
		out = append(out, Insight{Key: key, Level: level, Title: title, Action: a})
	}
	off := &Action{Type: "game_off", Label: "Switch game mode off (background jobs resume)"}
	on := &Action{Type: "game_on", Label: "Switch game mode on (pauses uploads, backups and indexing)"}

	if len(s.Leftover) > 0 {
		add("leftover-frozen", "crit", fmt.Sprintf("%d tareas de fondo siguen congeladas aunque el modo juego está apagado (subidas o respaldos que no avanzan). Reanúdalas.", len(s.Leftover)),
			&Action{Type: "thaw", Label: fmt.Sprintf("Resume %d frozen background jobs", len(s.Leftover))})
	}
	if s.State.On && !s.Playing() && len(s.GameLike) == 0 {
		limit := staleManual
		if s.State.Auto {
			limit = staleAuto
		}
		if d := s.sinceOn(); d >= limit {
			add("stale-on", "warn", fmt.Sprintf("El modo juego lleva %s encendido y no hay ningún juego en marcha: tus subidas y respaldos siguen en pausa.", hm(int(d.Seconds()))), off)
		}
	}
	if !s.State.On && !s.Playing() && len(s.GameLike) > 0 {
		add("game-without-mode", "info", "Parece que hay un juego abierto ("+clean(s.GameLike[0], 40)+") y el modo juego está apagado: sus subidas y respaldos compiten con él. No se lanzó con gamemoderun; puedes encenderlo a mano.", on)
	}
	if !s.HooksOK {
		add("hooks-missing", "warn", "gamemode.ini no tiene los ganchos de omarchy-game: los juegos lanzados con gamemoderun no encenderán ni apagarán el modo solos. Se arregla a mano en ~/.config/gamemode.ini.", nil)
	}
	playing := s.State.On || s.Playing()
	if playing {
		if s.Pressure >= pressWarn {
			lvl := "warn"
			if s.Pressure >= pressCrit {
				lvl = "crit"
			}
			t := fmt.Sprintf("La CPU espera un núcleo el %.0f %% del tiempo: algo compite con el juego.", s.Pressure)
			if len(s.Top) > 0 {
				t += " Lo que más usa CPU: " + strings.Join(s.Top, ", ") + "."
			}
			add("cpu-pressure", lvl, t, nil)
		}
		if s.State.On && s.UpKBps >= upWarn {
			add("uploading", "warn", fmt.Sprintf("Algo sube %d KB/s mientras juegas y no es de las tareas que el modo congela (puede ser el propio juego, un navegador o un cliente de sincronización).", s.UpKBps), nil)
		}
		if s.Mem.TotalMB > 0 && (s.Mem.AvailMB < 2048 || s.SwapPct() >= 60) {
			add("memory-low", "warn", fmt.Sprintf("Poca memoria mientras juegas: %d MB libres, swap al %.0f %%. El juego puede dar tirones.", s.Mem.AvailMB, s.SwapPct()), nil)
		}
		if s.GPU.OK && s.GPU.MemTotalMB > 0 && s.GPU.MemTotalMB-s.GPU.MemUsedMB < vramLowMB {
			add("vram-low", "warn", fmt.Sprintf("Casi sin VRAM libre (%d MB de %d): un modelo local u otra app la está ocupando.", s.GPU.MemTotalMB-s.GPU.MemUsedMB, s.GPU.MemTotalMB), nil)
		}
		if s.GPU.OK && s.GPU.TempC >= gpuWarnC {
			lvl := "warn"
			if s.GPU.TempC >= gpuCritC {
				lvl = "crit"
			}
			add("gpu-hot", lvl, fmt.Sprintf("La GPU está a %.0f °C.", s.GPU.TempC), nil)
		}
		if s.CPUTemp >= cpuWarnC {
			lvl := "warn"
			if s.CPUTemp >= cpuCritC {
				lvl = "crit"
			}
			add("cpu-hot", lvl, fmt.Sprintf("La CPU está a %.0f °C.", s.CPUTemp), nil)
		}
	}
	if s.State.On && len(s.State.Frozen) == 0 && len(s.State.Stopped) == 0 {
		add("nothing-paused", "info", "El modo está encendido pero no había nada que pausar (ninguna subida ni respaldo en marcha): normal si todo estaba quieto.", nil)
	}
	if n := len(s.Sessions); n > 0 {
		last := s.Sessions[n-1]
		if last.Verdict == "bad" && s.Now.Sub(time.Unix(last.End, 0)) < 24*time.Hour {
			add("last-session-bad", "warn", "La última sesión salió mal: "+strings.Join(last.Why, "; ")+".", nil)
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
