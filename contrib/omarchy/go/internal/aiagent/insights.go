package aiagent

import (
	"fmt"
	"strings"
)

// Insight is something the code noticed (never the model). The model only explains these; it cannot add, remove or
// downgrade them. Action, when present, is one change a click can apply (validated again at click time).
type Insight struct {
	Key    string  `json:"key"`
	Level  string  `json:"level"` // warn | info
	Title  string  `json:"title"`
	Detail string  `json:"detail"`
	Action *Action `json:"action,omitempty"`
}

func Insights(s Snapshot) []Insight {
	var out []Insight
	add := func(i Insight) { out = append(out, i) }
	if !s.Llama.Running {
		add(Insight{Key: "router-down", Level: "warn", Title: "The llama.cpp server is not running", Detail: "Agents that use llama.cpp cannot answer. It starts by itself when an agent asks for a model (omarchy-llm run) or with «Load» on a model."})
	}
	if s.Llama.Running && s.Llama.PendingRestart {
		var act *Action
		if s.CheckRestart() == nil {
			act = &Action{Type: "restart", Label: "Restart the server to apply the new settings"}
		}
		add(Insight{Key: "pending-restart", Level: "info", Title: "Settings are waiting for a restart", Detail: "Some setting or model list changed after the server started. A restart applies it and frees the loaded model (it loads again on the next request).", Action: act})
	}
	if s.Llama.DefaultModel != "" {
		if _, ok := s.find(s.Llama.DefaultModel); !ok {
			add(Insight{Key: "default-missing", Level: "warn", Title: "The default model is not installed", Detail: "Agents ask for " + clean(s.Llama.DefaultModel, 60) + ", which is not in the list. Pick another default model (Installed tab)."})
		}
	}
	if s.Disk > 0 && s.Disk < 25<<30 {
		add(Insight{Key: "disk-low", Level: "warn", Title: "Little disk space for models", Detail: fmt.Sprintf("%s free. A single model is often 5-20 GB; downloads need to leave %s free.", gb(s.Disk), gb(keepFreeBytes))})
	}
	var slow []string
	for _, m := range s.ModelsView() {
		if m.Fit == "partial" || m.Fit == "cpu" {
			slow = append(slow, clean(m.ID, 40)+" ("+m.Fit+")")
		}
	}
	if len(slow) > 0 {
		add(Insight{Key: "partial-fit", Level: "info", Title: fmt.Sprintf("%d model(s) do not fit entirely on the GPU", len(slow)), Detail: strings.Join(slow, ", ") + ". «partial» keeps attention on the GPU and the rest in RAM (slower, fine for MoE); «cpu» is too big to be useful."})
	}
	if !s.Decider.Up {
		add(Insight{Key: "decider-down", Level: "info", Title: "The Decider router is not running", Detail: "It is a separate small service (~2 GB of VRAM) used by the assistant project; nothing here depends on it."})
	}
	if len(s.Downloads) > 0 {
		add(Insight{Key: "downloading", Level: "info", Title: fmt.Sprintf("%d download(s) running", len(s.Downloads)), Detail: "The model appears in the list when it finishes (the server list updates by itself)."})
	}
	if len(out) == 0 {
		add(Insight{Key: "all-calm", Level: "info", Title: "Nothing to fix", Detail: "The server answers, the default model is installed and there is room on the disk."})
	}
	return out
}

func InsightsText(in []Insight) string {
	var b strings.Builder
	b.WriteString("\nOBSERVACIONES CALCULADAS POR CÓDIGO (hechos, no los cambies):\n")
	for _, i := range in {
		fmt.Fprintf(&b, "- [%s] %s: %s\n", i.Level, clean(i.Title, 80), clean(i.Detail, 240))
	}
	return b.String()
}
