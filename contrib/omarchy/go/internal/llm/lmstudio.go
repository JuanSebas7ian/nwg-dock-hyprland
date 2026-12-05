package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// LMStudioModel is a GGUF in LM Studio's own models folder, or one the server lists.
type LMStudioModel struct {
	ID     string `json:"id"`
	Size   int64  `json:"size,omitempty"`
	Loaded bool   `json:"loaded"`
	Type   string `json:"type,omitempty"`
	Quant  string `json:"quant,omitempty"`
	Arch   string `json:"arch,omitempty"`
}

// LMStudioStatus is what the widget shows. LM Studio is a desktop app (AppImage),
// not a service: "installed" and "server" are separate facts.
type LMStudioStatus struct {
	Installed bool            `json:"installed"`
	Version   string          `json:"version,omitempty"`
	Launched  bool            `json:"launched"` // ~/.lmstudio exists: the app has run once
	AppOpen   bool            `json:"appOpen"`  // the app's process is alive
	Server    bool            `json:"server"`   // OpenAI-compatible API answers
	Endpoint  string          `json:"endpoint"`
	LMS       string          `json:"lms,omitempty"` // CLI path, created by the app on first run
	ModelsDir string          `json:"modelsDir"`
	Models    []LMStudioModel `json:"models"`
	Error     string          `json:"error,omitempty"`
}

const lmsPort = "1234"

// LMStudio inspects the install; home is the user's home directory.
func LMStudio(ctx context.Context, home string) LMStudioStatus {
	st := LMStudioStatus{Models: []LMStudioModel{}, Endpoint: "http://127.0.0.1:" + lmsPort + "/v1",
		ModelsDir: filepath.Join(home, ".lmstudio", "models")}
	if _, err := os.Stat("/usr/bin/lm-studio"); err == nil {
		st.Installed = true
	}
	if out, err := exec.CommandContext(ctx, "pacman", "-Q", "lmstudio-bin").Output(); err == nil {
		if f := strings.Fields(string(out)); len(f) == 2 {
			st.Version = f[1]
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".lmstudio")); err == nil {
		st.Launched = true
	}
	if p := filepath.Join(home, ".lmstudio", "bin", "lms"); fileExists(p) {
		st.LMS = p
	}
	st.AppOpen = lmAppRunning()

	byID := map[string]*LMStudioModel{}
	_ = filepath.WalkDir(st.ModelsDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".gguf") && !strings.Contains(d.Name(), "mmproj") {
			rel, _ := filepath.Rel(st.ModelsDir, p)
			if fi, e := d.Info(); e == nil {
				m := &LMStudioModel{ID: strings.TrimSuffix(rel, filepath.Ext(rel)), Size: fi.Size()}
				byID[m.ID] = m
			}
		}
		return nil
	})

	hc := &http.Client{Timeout: 1500 * time.Millisecond}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+lmsPort+"/api/v0/models", nil)
	if resp, err := hc.Do(req); err == nil {
		defer resp.Body.Close()
		var v struct {
			Data []struct {
				ID    string `json:"id"`
				Type  string `json:"type"`
				State string `json:"state"`
				Quant string `json:"quantization"`
				Arch  string `json:"arch"`
			} `json:"data"`
		}
		if json.NewDecoder(resp.Body).Decode(&v) == nil {
			st.Server = true
			for _, d := range v.Data {
				m, ok := byID[d.ID]
				if !ok {
					m = &LMStudioModel{ID: d.ID}
					byID[d.ID] = m
				}
				m.Loaded, m.Type, m.Quant, m.Arch = d.State == "loaded", d.Type, d.Quant, d.Arch
			}
		}
	}
	for _, m := range byID {
		st.Models = append(st.Models, *m)
	}
	sort.Slice(st.Models, func(i, j int) bool {
		if st.Models[i].Loaded != st.Models[j].Loaded {
			return st.Models[i].Loaded
		}
		return st.Models[i].ID < st.Models[j].ID
	})
	return st
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func lmAppRunning() bool {
	dirs, _ := os.ReadDir("/proc")
	for _, d := range dirs {
		raw, err := os.ReadFile("/proc/" + d.Name() + "/cmdline")
		if err != nil || len(raw) == 0 {
			continue
		}
		first := strings.SplitN(string(raw), "\x00", 2)[0]
		if strings.Contains(first, "lm-studio") || strings.Contains(first, "/LM-Studio") || strings.HasSuffix(first, "/lmstudio") {
			return true
		}
	}
	return false
}
