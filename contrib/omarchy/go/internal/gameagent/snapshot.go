package gameagent

import (
	"fmt"
	"strings"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/game"
)

func clean(s string, n int) string { return agentkit.Clean(s, n) }

// Snapshot is what the agent knows right now. The model sees names of games and programs (this PC only, never the
// network) and numbers: no paths, command lines, window titles or accounts.
type Snapshot struct {
	State    game.State
	Clients  []Client
	GameLike []string
	Pressure float64
	UpKBps   int
	Mem      Mem
	GPU      GPU
	CPUTemp  float64
	Top      []string
	Leftover []string // frozen background units while the mode is off
	HooksOK  bool
	Sessions []Session
	Current  *Session
	Games    []GameStat
	FPS      []FPSLog
	Now      time.Time
}

func (e Env) Take(st Store) Snapshot {
	s := Snapshot{Now: e.Now()}
	if e.State != nil {
		s.State = e.State()
	}
	s.Pressure = -1
	if e.Pressure != nil {
		s.Pressure = e.Pressure()
	}
	if e.UploadKBps != nil {
		s.UpKBps = e.UploadKBps()
	}
	if e.Clients != nil {
		s.Clients = e.Clients()
	}
	if e.GameLike != nil {
		s.GameLike = e.GameLike()
	}
	if e.Mem != nil {
		s.Mem = e.Mem()
	}
	if e.GPU != nil {
		s.GPU = e.GPU()
	}
	if e.CPUTempC != nil {
		s.CPUTemp = e.CPUTempC()
	}
	if e.Top != nil {
		s.Top = e.Top(3)
	}
	if e.Frozen != nil && !s.State.On {
		s.Leftover = e.Frozen()
	}
	s.HooksOK = e.HooksOK == nil || e.HooksOK()
	s.Sessions = st.Sessions()
	if c, ok := st.Current(); ok {
		s.Current = &c
	}
	all := s.Sessions
	s.Games = Games(all, s.Now)
	s.FPS = FPSLogs(e.FPSDir)
	return s
}

func (s Snapshot) Playing() bool { return len(s.Clients) > 0 }

func (s Snapshot) MemPct() float64 {
	if s.Mem.TotalMB <= 0 {
		return 0
	}
	return 100 * float64(s.Mem.TotalMB-s.Mem.AvailMB) / float64(s.Mem.TotalMB)
}

func (s Snapshot) SwapPct() float64 {
	if s.Mem.SwapTotalMB <= 0 {
		return 0
	}
	return 100 * float64(s.Mem.SwapUsedMB) / float64(s.Mem.SwapTotalMB)
}

func hm(secs int) string {
	if secs < 90 {
		return fmt.Sprintf("%d s", secs)
	}
	if secs < 3600 {
		return fmt.Sprintf("%d min", secs/60)
	}
	return fmt.Sprintf("%d h %02d min", secs/3600, secs%3600/60)
}

func names(c []Client) string {
	var n []string
	for _, x := range c {
		n = append(n, clean(x.Name, 40))
	}
	return strings.Join(n, ", ")
}

// Text is the context given to the model (inside <datos>).
func (s Snapshot) Text() string {
	var b strings.Builder
	b.WriteString("MODO JUEGO (congela subidas, respaldos e indexador mientras juegas; lo activa GameMode con gamemoderun o tú a mano)\n")
	if s.State.On {
		how := "a mano"
		if s.State.Auto {
			how = "por un juego (GameMode)"
		}
		fmt.Fprintf(&b, "Estado: ENCENDIDO %s", how)
		if t, err := time.Parse(time.RFC3339, s.State.Since); err == nil {
			fmt.Fprintf(&b, ", desde hace %s", hm(int(s.Now.Sub(t).Seconds())))
		}
		fmt.Fprintf(&b, "\nEn pausa: %d tareas congeladas, %d temporizadores parados, %d servicios con prioridad mínima, Xalia de Proton cerrado: %d\n",
			len(s.State.Frozen), len(s.State.Stopped), len(s.State.Slowed), s.State.Xalia)
	} else {
		b.WriteString("Estado: APAGADO\n")
	}
	if len(s.Clients) > 0 {
		fmt.Fprintf(&b, "Jugando ahora (GameMode los optimiza): %s\n", names(s.Clients))
	} else if len(s.GameLike) > 0 {
		var n []string
		for _, g := range lastN(s.GameLike, 5) {
			n = append(n, clean(g, 40))
		}
		fmt.Fprintf(&b, "Programas que parecen juegos pero GameMode no los ve: %s\n", strings.Join(n, ", "))
	} else {
		b.WriteString("Ningún juego en marcha.\n")
	}
	fmt.Fprintf(&b, "Ganchos de gamemode.ini (encender y apagar solo con gamemoderun): %s\n", map[bool]string{true: "bien", false: "FALTAN"}[s.HooksOK])
	if len(s.Leftover) > 0 {
		fmt.Fprintf(&b, "Tareas de fondo CONGELADAS con el modo apagado (olvidadas): %d\n", len(s.Leftover))
	}
	b.WriteString("\nAHORA\n")
	fmt.Fprintf(&b, "- Espera de CPU (presión): %s\n", pct(s.Pressure))
	fmt.Fprintf(&b, "- Subida de red: %d KB/s\n", s.UpKBps)
	if s.Mem.TotalMB > 0 {
		fmt.Fprintf(&b, "- RAM: %.0f %% usada (%d MB libres de %d); swap %.0f %%\n", s.MemPct(), s.Mem.AvailMB, s.Mem.TotalMB, s.SwapPct())
	}
	if s.GPU.OK {
		fmt.Fprintf(&b, "- GPU: %.0f %% de uso, VRAM %d de %d MB, %.0f °C, %.0f W\n", s.GPU.Util, s.GPU.MemUsedMB, s.GPU.MemTotalMB, s.GPU.TempC, s.GPU.PowerW)
	}
	if s.CPUTemp > 0 {
		fmt.Fprintf(&b, "- CPU: %.0f °C\n", s.CPUTemp)
	}
	if len(s.Top) > 0 {
		var n []string
		for _, t := range s.Top {
			n = append(n, clean(t, 30))
		}
		fmt.Fprintf(&b, "- Programas que más CPU usan: %s\n", strings.Join(n, ", "))
	}
	if s.Current != nil {
		c := *s.Current
		fmt.Fprintf(&b, "\nSESIÓN EN CURSO: %s, espera de CPU media %.1f %% (máx %.0f %%), RAM máx %.0f %%, GPU máx %.0f °C\n", hm(c.Secs()), c.AvgPressure, c.MaxPressure, c.MaxMem, c.MaxGPUTemp)
	}
	if len(s.Sessions) == 0 {
		b.WriteString("\nHISTORIAL: aún no hay sesiones guardadas (se miden mientras el modo está encendido; las de menos de 1 minuto no se guardan).\n")
	} else {
		var tot7, tot int
		for _, x := range s.Sessions {
			d := 0
			for _, g := range x.Games {
				d += g.Secs
			}
			tot += d
			if s.Now.Sub(time.Unix(x.End, 0)) <= 7*24*time.Hour {
				tot7 += d
			}
		}
		fmt.Fprintf(&b, "\nHISTORIAL (medido por código): %d sesiones; jugado en total %s, en los últimos 7 días %s\n", len(s.Sessions), hm(tot), hm(tot7))
		b.WriteString("Por juego (tiempo total, 7 días, sesiones, espera de CPU media, VRAM máx, sesiones malas):\n")
		for _, g := range lastN(s.Games, 10) {
			fmt.Fprintf(&b, "- %s: %s, %s, %d, %.1f %%, %d MB, %d\n", clean(g.Name, 40), hm(g.Secs), hm(g.Secs7d), g.Sessions, g.AvgPressure, g.MaxVRAM, g.Bad)
		}
		b.WriteString("Últimas sesiones (de más reciente a más antigua):\n")
		for i := len(s.Sessions) - 1; i >= 0 && i >= len(s.Sessions)-6; i-- {
			x := s.Sessions[i]
			var gs []string
			for _, g := range x.Games {
				gs = append(gs, clean(g.Name, 30))
			}
			fmt.Fprintf(&b, "- %s, %s, juegos: %s, veredicto %s (%s)\n", time.Unix(x.Start, 0).Format("2006-01-02 15:04"), hm(x.Secs()), orNone(gs), x.Verdict, strings.Join(x.Why, "; "))
		}
	}
	if len(s.FPS) > 0 {
		b.WriteString("\nFOTOGRAMAS (de los registros de MangoHud):\n")
		for _, f := range lastN(s.FPS, 6) {
			fmt.Fprintf(&b, "- %s: %.0f fps de media, mínimo 1 %% %.0f fps (%d muestras)\n", clean(f.Game, 40), f.Avg, f.Low1, f.Frames)
		}
	} else {
		b.WriteString("\nFOTOGRAMAS: no hay registros de MangoHud (se graban con Shift izquierdo + F2 dentro de un juego lanzado con mangohud).\n")
	}
	return b.String()
}

func pct(v float64) string {
	if v < 0 {
		return "desconocida"
	}
	return fmt.Sprintf("%.1f %%", v)
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "(ninguno detectado)"
	}
	return strings.Join(s, ", ")
}
