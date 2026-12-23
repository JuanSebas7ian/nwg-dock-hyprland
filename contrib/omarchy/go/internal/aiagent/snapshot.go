package aiagent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"omarchy/internal/agentkit"
)

// Model is one model the llama.cpp router knows (downloaded GGUF or an Ollama blob reused by the router).
type Model struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"` // hf | ollama
	Size   int64  `json:"size"`
	Quant  string `json:"quant"`
	Status string `json:"status"` // loaded | loading | unloaded | not in server (Apply)
	Fit    string `json:"fit"`    // gpu | partial | cpu
	Ctx    int    `json:"ctx"`
	Native int    `json:"nativeCtx"`
	MoE    bool   `json:"moe"`
	Cache  string `json:"cache"`
	Arch   string `json:"arch"`
}

type OModel struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Family string `json:"family"`
	Params string `json:"params"`
	Quant  string `json:"quant"`
	Loaded bool   `json:"loaded"`
}

// Snapshot is `omarchy-llm status` plus the downloads that are running.
type Snapshot struct {
	Backend string `json:"backend"`
	Llama   struct {
		Running        bool    `json:"running"`
		PendingRestart bool    `json:"pendingRestart"`
		DefaultModel   string  `json:"defaultModel"`
		Models         []Model `json:"models"`
	} `json:"llama"`
	Ollama struct {
		Running bool     `json:"running"`
		Version string   `json:"version"`
		Models  []OModel `json:"models"`
	} `json:"ollama"`
	GPU struct {
		Name  string `json:"name"`
		Total int64  `json:"total"`
		Used  int64  `json:"used"`
		Free  int64  `json:"free"`
	} `json:"gpu"`
	Disk    int64 `json:"diskFree"`
	Decider struct {
		Up    bool   `json:"up"`
		Model string `json:"model"`
	} `json:"decider"`
	Config struct {
		IdleSeconds int                       `json:"idleSeconds"`
		MaxLoaded   int                       `json:"maxLoaded"`
		AutoTune    bool                      `json:"autoTune"`
		Defaults    map[string]any            `json:"defaults"`
		Models      map[string]map[string]any `json:"models"`
	} `json:"config"`
	Downloads []string `json:"-"`
	Self      string   `json:"-"` // the model that runs this agent
	Mem       Mem      `json:"-"`
}

// Take reads the live state.
func (e Env) Take() (Snapshot, error) {
	var s Snapshot
	out, code := e.Run(30*time.Second, "omarchy-llm", "status")
	if code != 0 {
		return s, fmt.Errorf("omarchy-llm status failed (code %d)", code)
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		return s, fmt.Errorf("omarchy-llm status gave no JSON")
	}
	if u, c := e.Run(5*time.Second, "systemctl", "--user", "list-units", "omarchy-llm-pull-*", "--no-legend", "--plain"); c == 0 {
		for _, l := range strings.Split(u, "\n") {
			if f := strings.Fields(l); len(f) > 0 && strings.HasPrefix(f[0], "omarchy-llm-pull-") {
				s.Downloads = append(s.Downloads, f[0])
			}
		}
	}
	if e.Mem != nil {
		s.Mem = e.Mem()
	}
	return s, nil
}

const maxModels = 30

// ModelsView is what the model can refer to as M1…Mn, sorted by name so codes are stable for a given state.
func (s Snapshot) ModelsView() []Model {
	m := append([]Model{}, s.Llama.Models...)
	sort.SliceStable(m, func(i, j int) bool { return m[i].ID < m[j].ID })
	if len(m) > maxModels {
		m = m[:maxModels]
	}
	return m
}

func (s Snapshot) find(id string) (Model, bool) {
	for _, m := range s.Llama.Models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

func (s Snapshot) loaded() []Model {
	var l []Model
	for _, m := range s.Llama.Models {
		if m.Status == "loaded" || m.Status == "loading" {
			l = append(l, m)
		}
	}
	return l
}

func gb(b int64) string { return fmt.Sprintf("%.1f GB", float64(b)/(1<<30)) }

func clean(s string, n int) string { return agentkit.Clean(s, n) }

// Text is the context the model gets. Names of models come from files and catalogues, so they are cleaned and clipped.
func (s Snapshot) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "LOCAL AI (backend por defecto de los agentes: %s)\n", clean(s.Backend, 10))
	if s.Self != "" {
		fmt.Fprintf(&b, "El modelo que te está ejecutando a ti: %s (no se puede borrar desde aquí).\n", clean(s.Self, 60))
	}
	if s.Mem.OK {
		fmt.Fprintf(&b, "Memoria: RAM disponible %s, swap en uso %s de %s, espera por memoria %.0f%%. Cargar un modelo se rechaza si dejaría la RAM o la VRAM sin margen.\n", gb(s.Mem.Avail), gb(s.Mem.SwapUsed), gb(s.Mem.SwapTotal), s.Mem.PSIFull)
	}
	fmt.Fprintf(&b, "GPU %s: %s en uso de %s (%s libres). Disco de los modelos: %s libres.\n", clean(s.GPU.Name, 40), gb(s.GPU.Used), gb(s.GPU.Total), gb(s.GPU.Free), gb(s.Disk))
	fmt.Fprintf(&b, "Servidor llama.cpp: %s%s. Modelo por defecto de los agentes: %s. Ollama: %s%s. Decider (router): %s.\n",
		map[bool]string{true: "activo", false: "apagado"}[s.Llama.Running],
		map[bool]string{true: " (hay ajustes pendientes: hace falta reiniciarlo)", false: ""}[s.Llama.PendingRestart],
		clean(s.Llama.DefaultModel, 60), map[bool]string{true: "activo " + clean(s.Ollama.Version, 12), false: "apagado"}[s.Ollama.Running],
		"", map[bool]string{true: "activo", false: "apagado"}[s.Decider.Up])
	fmt.Fprintf(&b, "Ajustes: se descarga de la GPU tras %d s sin uso, máximo %d modelo(s) cargados, autoajuste de contexto %s.\n", s.Config.IdleSeconds, s.Config.MaxLoaded, map[bool]string{true: "activo", false: "apagado"}[s.Config.AutoTune])
	b.WriteString("\nMODELOS DEL SERVIDOR (códigos para pedir acciones):\n")
	for i, m := range s.ModelsView() {
		moe := ""
		if m.MoE {
			moe = " MoE"
		}
		fmt.Fprintf(&b, "M%d %s [%s%s, %s] %s, %s, contexto %d (nativo %d, caché %s), cabe: %s, estado: %s%s\n", i+1, clean(m.ID, 60), clean(m.Source, 8), moe, clean(m.Quant, 14), gb(m.Size), clean(m.Arch, 14),
			m.Ctx, m.Native, clean(m.Cache, 8), clean(m.Fit, 8), clean(m.Status, 30), map[bool]string{true: " ← POR DEFECTO", false: ""}[m.ID == s.Llama.DefaultModel])
	}
	if len(s.Ollama.Models) > 0 {
		b.WriteString("\nOLLAMA (sus modelos):\n")
		for _, m := range s.Ollama.Models {
			fmt.Fprintf(&b, "- %s %s %s%s\n", clean(m.Name, 60), gb(m.Size), clean(m.Params, 10), map[bool]string{true: " (cargado)", false: ""}[m.Loaded])
		}
	}
	if len(s.Downloads) > 0 {
		fmt.Fprintf(&b, "\nDESCARGAS EN CURSO: %d\n", len(s.Downloads))
	}
	return b.String()
}
