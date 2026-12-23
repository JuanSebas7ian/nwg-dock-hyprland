package aiagent

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxModelBytes  = 30 << 30 // one download
	keepFreeBytes  = 10 << 30 // disk that must stay free after it
	maxCtx         = 131072
	minCtx         = 2048
	minIdle        = 60
	maxIdle        = 7200
	maxLoadedLimit = 2
)

// deleteRe: a model is only proposed for deletion when the user's own request said so.
var deleteRe = regexp.MustCompile(`(?i)\b(borra\w*|elimina\w*|quita\w*|desinstala\w*|suprime|delete|remove|uninstall)\b`)

// DeleteAsked reports whether the user's words ask for a removal.
func DeleteAsked(text string) bool { return deleteRe.MatchString(text) }

// CheckSet validates a settings change. model is "" for the global ones.
func (s Snapshot) CheckSet(key, value, model string) error {
	n, nerr := strconv.Atoi(strings.TrimSpace(value))
	switch key {
	case "idleSeconds":
		switch {
		case nerr != nil:
			return fmt.Errorf("idleSeconds needs a number")
		case n < minIdle || n > maxIdle:
			return fmt.Errorf("idleSeconds must be between %d and %d (never unloading would keep VRAM taken forever)", minIdle, maxIdle)
		case n == s.Config.IdleSeconds:
			return fmt.Errorf("idleSeconds is already %d", n)
		}
	case "maxLoaded":
		switch {
		case nerr != nil:
			return fmt.Errorf("maxLoaded needs a number")
		case n < 1 || n > maxLoadedLimit:
			return fmt.Errorf("maxLoaded must be 1 or %d: more models than that cannot fit in 12 GB", maxLoadedLimit)
		case n == s.Config.MaxLoaded:
			return fmt.Errorf("maxLoaded is already %d", n)
		}
	case "autoTune":
		if value != "on" && value != "off" {
			return fmt.Errorf("autoTune must be on or off")
		}
		if (value == "on") == s.Config.AutoTune {
			return fmt.Errorf("autoTune is already %s", value)
		}
	case "ctx":
		m, ok := s.find(model)
		switch {
		case model == "" || !ok:
			return fmt.Errorf("ctx is set for one model: it needs a model of the list")
		case nerr != nil:
			return fmt.Errorf("ctx needs a number")
		case n != 0 && (n < minCtx || n > maxCtx):
			return fmt.Errorf("ctx must be 0 (automatic) or between %d and %d", minCtx, maxCtx)
		case n != 0 && m.Native > 0 && n > m.Native:
			return fmt.Errorf("%s only supports a context of %d", m.ID, m.Native)
		case n != 0 && n == m.Ctx:
			return fmt.Errorf("%s already uses a context of %d", m.ID, n)
		}
	default:
		return fmt.Errorf("«%s» is not a setting this agent changes", clean(key, 30))
	}
	return nil
}

func (s Snapshot) CheckDefault(id string) error {
	if _, ok := s.find(id); !ok {
		return fmt.Errorf("«%s» is not a model of the server", clean(id, 40))
	}
	if id == s.Llama.DefaultModel {
		return fmt.Errorf("%s is already the default", id)
	}
	return nil
}

func (s Snapshot) CheckBackend(b string) error {
	switch {
	case b != "llama" && b != "ollama":
		return fmt.Errorf("the backend is llama or ollama")
	case b == s.Backend:
		return fmt.Errorf("agents already use %s", b)
	case b == "ollama" && !s.Ollama.Running:
		return fmt.Errorf("Ollama is not running")
	}
	return nil
}

func (s Snapshot) CheckLoad(id string) error {
	m, ok := s.find(id)
	switch {
	case !ok:
		return fmt.Errorf("«%s» is not a model of the server", clean(id, 40))
	case m.Status == "loaded" || m.Status == "loading":
		return fmt.Errorf("%s is already loaded", id)
	case m.Fit == "cpu":
		return fmt.Errorf("%s is too big for this GPU (it would run on the CPU, far too slow)", id)
	}
	return s.CheckMemory(m)
}

func (s Snapshot) CheckUnload(id string) error {
	m, ok := s.find(id)
	switch {
	case !ok:
		return fmt.Errorf("«%s» is not a model of the server", clean(id, 40))
	case m.Status != "loaded" && m.Status != "loading":
		return fmt.Errorf("%s is not loaded", id)
	}
	return nil
}

// CheckRestart: only to apply settings that are waiting, never "just because".
func (s Snapshot) CheckRestart() error {
	switch {
	case !s.Llama.Running:
		return fmt.Errorf("the server is not running")
	case !s.Llama.PendingRestart:
		return fmt.Errorf("no settings are waiting for a restart")
	}
	return nil
}

// CheckDelete protects what agents depend on. user is the user's own request.
func (s Snapshot) CheckDelete(id, user string) (Model, error) {
	m, ok := s.find(id)
	switch {
	case !DeleteAsked(user):
		return m, fmt.Errorf("deleting needs you to ask for it in your own words")
	case !ok:
		return m, fmt.Errorf("«%s» is not a model of the server", clean(id, 40))
	case id == s.Llama.DefaultModel:
		return m, fmt.Errorf("%s is the default model of your agents: choose another default first", id)
	case s.Self != "" && (id == s.Self || m.Name == s.Self):
		return m, fmt.Errorf("%s is the model that runs this agent", id)
	case m.Status == "loaded" || m.Status == "loading":
		return m, fmt.Errorf("%s is loaded: unload it first", id)
	case m.Source != "hf" && m.Source != "ollama":
		return m, fmt.Errorf("%s has an unknown source", id)
	}
	return m, nil
}

// CheckPull validates a Hugging Face download of one quantization against its real file list.
func (s Snapshot) CheckPull(repo string, f HFFile) error {
	switch {
	case !repoRe.MatchString(repo):
		return fmt.Errorf("not a Hugging Face repository name")
	case f.Size <= 0:
		return fmt.Errorf("%s has no size", f.Quant)
	case f.Size > maxModelBytes:
		return fmt.Errorf("%s is %s: this agent downloads at most %s at a time", f.Quant, gb(f.Size), gb(maxModelBytes))
	case f.Fit == "cpu":
		return fmt.Errorf("%s (%s) would not fit this GPU: it would run on the CPU", f.Quant, gb(f.Size))
	case s.Disk > 0 && s.Disk-f.Size < keepFreeBytes:
		return fmt.Errorf("not enough disk: %s free, %s needed and %s must stay free", gb(s.Disk), gb(f.Size), gb(keepFreeBytes))
	case len(s.Downloads) > 0:
		return fmt.Errorf("a download is already running")
	}
	return nil
}

// CheckPullOllama: size is unknown before the download, so the disk margin is what is checked.
func (s Snapshot) CheckPullOllama(tag string) error {
	switch {
	case !tagRe.MatchString(tag):
		return fmt.Errorf("not an Ollama model name with a tag (name:tag)")
	case !s.Ollama.Running:
		return fmt.Errorf("Ollama is not running")
	case s.Disk > 0 && s.Disk < keepFreeBytes+8<<30:
		return fmt.Errorf("only %s of disk is free", gb(s.Disk))
	case len(s.Downloads) > 0:
		return fmt.Errorf("a download is already running")
	}
	for _, m := range s.Ollama.Models {
		if strings.TrimSuffix(m.Name, ":latest") == strings.TrimSuffix(tag, ":latest") {
			return fmt.Errorf("%s is already installed", tag)
		}
	}
	return nil
}

// HFFile is one quantization from `omarchy-llm hf-files`.
type HFFile struct {
	Quant  string `json:"quant"`
	Size   int64  `json:"size"`
	Fit    string `json:"fit"`
	MMProj string `json:"mmproj"`
}
