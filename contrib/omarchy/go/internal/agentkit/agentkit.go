// Package agentkit is what every widget agent shares: a local-only model client,
// the limits that hold whatever the model says (action caps, daily budgets), a
// short memory, an audit log and the skill brief. The model proposes; the widget
// code validates and decides. Nothing here talks to the internet.
package agentkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Model is the local OpenAI-compatible server (llama-router).
type Model struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	Timeout int    `json:"timeout"` // seconds
	// Runner is how the model is reached: "pi" (default, a confined `pi -p`) or "http" (direct, same local-only rules).
	Runner string `json:"runner"`
}

// WidgetCfg are the per-widget limits; zero values mean the defaults below.
type WidgetCfg struct {
	MaxAutoPerDay     int    `json:"maxAutoPerDay"`     // changes applied without asking, per day (default 60)
	MaxAsksPerDay     int    `json:"maxAsksPerDay"`     // questions to the model per day (default 200)
	AutoLibraryWrites bool   `json:"autoLibraryWrites"` // let the agent also change your library without asking
	Off               bool   `json:"off"`
	Model             string `json:"model"` // pin a model for this widget ("" = the shared one)
}

// Config is ~/.config/omarchy-agents/config.json, shared by every widget agent.
type Config struct {
	Model   Model                `json:"model"`
	Widgets map[string]WidgetCfg `json:"widgets"`
}

func ConfigPath() string {
	h, _ := os.UserHomeDir()
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "omarchy-agents", "config.json")
	}
	return filepath.Join(h, ".config", "omarchy-agents", "config.json")
}

// StateDir is where one widget keeps its agent state (history, pending proposals, budgets, audit log).
func StateDir(widget string) string {
	h, _ := os.UserHomeDir()
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		base = filepath.Join(h, ".local", "state")
	}
	d := filepath.Join(base, "omarchy-agents", widget)
	_ = os.MkdirAll(d, 0o700)
	return d
}

// Load reads the config over the defaults (a missing or broken file gives the defaults).
func Load() Config {
	c := Config{Model: Model{URL: "http://127.0.0.1:8080/v1", Name: "gemma4-12b", Timeout: 120, Runner: "pi"}, Widgets: map[string]WidgetCfg{}}
	if b, err := os.ReadFile(ConfigPath()); err == nil {
		var f Config
		if json.Unmarshal(b, &f) == nil {
			if f.Model.URL != "" {
				c.Model.URL = f.Model.URL
			}
			if f.Model.Name != "" {
				c.Model.Name = f.Model.Name
			}
			if f.Model.Runner == "http" {
				c.Model.Runner = "http"
			}
			if f.Model.Timeout > 0 {
				c.Model.Timeout = min(f.Model.Timeout, 600)
			}
			if f.Widgets != nil {
				c.Widgets = f.Widgets
			}
		}
	}
	return c
}

func (c Config) Widget(name string) WidgetCfg {
	w := c.Widgets[name]
	if w.MaxAutoPerDay <= 0 {
		w.MaxAutoPerDay = 60
	}
	if w.MaxAsksPerDay <= 0 {
		w.MaxAsksPerDay = 200
	}
	w.MaxAutoPerDay = min(w.MaxAutoPerDay, 500)
	w.MaxAsksPerDay = min(w.MaxAsksPerDay, 2000)
	return w
}

// LocalURL accepts only http(s) URLs whose host is loopback: the model never leaves this PC.
func LocalURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("model URL %q is not valid", raw)
	}
	h := u.Hostname()
	if h != "localhost" {
		ip := net.ParseIP(h)
		if ip == nil || !ip.IsLoopback() {
			return "", fmt.Errorf("model URL %q is not local: only 127.0.0.1, localhost and ::1 are allowed", raw)
		}
	}
	return strings.TrimRight(raw, "/"), nil
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Run answers a chat with the configured runner: Pi by default.
func Run(ctx context.Context, m Model, state string, msgs []Message, maxTokens int) (string, error) {
	if m.Runner == "http" {
		return Call(ctx, m, msgs, maxTokens)
	}
	return RunPi(ctx, m, state, msgs)
}

// Call sends a chat to the local model. Reasoning is off (it could spend every token thinking) and a
// redirect to anything but loopback fails.
func Call(ctx context.Context, m Model, msgs []Message, maxTokens int) (string, error) {
	base, err := LocalURL(m.URL)
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(map[string]any{"model": m.Name, "temperature": 0.2, "max_tokens": maxTokens, "stream": false,
		"chat_template_kwargs": map[string]any{"enable_thinking": false}, "messages": msgs})
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient(m).Do(req)
	if err != nil {
		return "", fmt.Errorf("local model unreachable (%s): %w", base, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("model answered %d: %s", resp.StatusCode, Clip(string(data), 200))
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &r) != nil || len(r.Choices) == 0 || strings.TrimSpace(r.Choices[0].Message.Content) == "" {
		return "", errors.New("the local model returned no answer")
	}
	return r.Choices[0].Message.Content, nil
}

// httpClient follows no redirect that leaves loopback.
func httpClient(m Model) *http.Client {
	return &http.Client{Timeout: time.Duration(max(m.Timeout, 5)) * time.Second,
		CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			_, err := LocalURL(r.URL.String())
			return err
		}}
}

// ExtractJSON decodes the first balanced {...} of a model reply (models wrap JSON in prose or fences).
func ExtractJSON(s string, v any) error {
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		depth, inStr, esc := 0, false, false
		for j := i; j < len(s); j++ {
			c := s[j]
			switch {
			case esc:
				esc = false
			case inStr && c == '\\':
				esc = true
			case c == '"':
				inStr = !inStr
			case !inStr && c == '{':
				depth++
			case !inStr && c == '}':
				depth--
				if depth == 0 {
					if json.Unmarshal([]byte(s[i:j+1]), v) == nil {
						return nil
					}
					goto next
				}
			}
		}
	next:
	}
	return errors.New("the model did not answer in the expected format")
}

var ctrl = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f]`)

// Clean makes text from outside (song names, file names...) safe to show the model and the panel:
// no control characters, one line, no angle brackets (so it cannot fake the data markers), bounded.
func Clean(s string, n int) string {
	s = ctrl.ReplaceAllString(s, " ")
	s = strings.NewReplacer("\n", " ", "\r", " ", "<", "‹", ">", "›").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	return Clip(s, n)
}

func Clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Cap enforces an action limit in code (the prompt only asks for it).
func Cap[T any](in []T, n int) ([]T, int) {
	if len(in) > n {
		return in[:n], len(in) - n
	}
	return in, 0
}

// Budget is a per-day counter ("asks", "auto") that holds whatever the model or a page says.
type Budget struct {
	Dir  string
	Name string
	Max  int
	Now  func() time.Time
}

type budgetFile struct {
	Date string `json:"date"`
	N    int    `json:"n"`
}

func (b Budget) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b Budget) read() budgetFile {
	var f budgetFile
	if d, err := os.ReadFile(filepath.Join(b.Dir, "budget-"+b.Name+".json")); err == nil {
		_ = json.Unmarshal(d, &f)
	}
	if day := b.now().Format("2006-01-02"); f.Date != day {
		f = budgetFile{Date: day}
	}
	return f
}

func (b Budget) Left() int { return b.Max - b.read().N }

func (b Budget) Charge(n int) {
	f := b.read()
	f.N += n
	d, _ := json.Marshal(f)
	WriteFile(filepath.Join(b.Dir, "budget-"+b.Name+".json"), d)
}

// WriteFile writes atomically with 0600.
func WriteFile(path string, data []byte) {
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// Turn is one exchange kept as short memory.
type Turn struct {
	You   string `json:"you"`
	Agent string `json:"agent"`
}

type History struct{ Path string }

func (h History) Read() []Turn {
	var t []Turn
	if b, err := os.ReadFile(h.Path); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	return t
}

// Add keeps the last 12 turns, each clipped.
func (h History) Add(you, agent string) {
	t := append(h.Read(), Turn{Clean(you, 300), Clean(agent, 500)})
	if len(t) > 12 {
		t = t[len(t)-12:]
	}
	d, _ := json.Marshal(t)
	WriteFile(h.Path, d)
}

func (h History) Clear() { _ = os.Remove(h.Path) }

// Audit appends one line per decision (what was applied, proposed or dropped); the file is trimmed at 1 MB.
type Audit struct{ Path string }

func (a Audit) Log(kind, detail string) {
	if st, err := os.Stat(a.Path); err == nil && st.Size() > 1<<20 {
		_ = os.Rename(a.Path, a.Path+".1")
	}
	f, err := os.OpenFile(a.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	line, _ := json.Marshal(map[string]string{"at": time.Now().Format(time.RFC3339), "kind": kind, "detail": Clip(detail, 300)})
	_, _ = f.Write(append(line, '\n'))
}

// Brief reads the part of a skill meant for the local model: the block between
// <!-- agent-brief --> and <!-- /agent-brief --> of ~/.agents/kb/Skills/<name>/SKILL.md
// (STUDY... style override: OMARCHY_AGENT_SKILL_<NAME> is a path, for tests).
func Brief(name string) string {
	p := os.Getenv("OMARCHY_AGENT_SKILL_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")))
	if p == "" {
		h, _ := os.UserHomeDir()
		p = filepath.Join(h, ".agents", "kb", "Skills", name, "SKILL.md")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	s := string(b)
	i := strings.Index(s, "<!-- agent-brief -->")
	j := strings.Index(s, "<!-- /agent-brief -->")
	if i < 0 || j < i {
		return ""
	}
	return strings.TrimSpace(s[i+len("<!-- agent-brief -->") : j])
}
