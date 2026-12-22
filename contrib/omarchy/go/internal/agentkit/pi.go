package agentkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Every widget agent runs through Pi (`pi -p`), the agent runtime of this PC, but as a *thinking box*:
//   - no tools, no extensions, no MCP, no skills, no prompt templates, no context files, offline;
//   - its own agent dir (written here, never ~/.pi) with ONE provider: the local model, URL checked to be loopback;
//   - an empty temporary working directory, a minimal environment (no tokens, no API keys, no SSH agent);
//   - no session saved, output capped, killed at the deadline (whole process group).
// Pi only turns text into text. What happens next is decided by the widget's own code.

const maxPiOutput = 1 << 20

// PiBin is the command to run (tests replace it with a stand-in).
func PiBin() string {
	if p := os.Getenv("OMARCHY_PI_BIN"); p != "" {
		return p
	}
	return "pi"
}

type piModels struct {
	Providers map[string]piProvider `json:"providers"`
}
type piProvider struct {
	API     string    `json:"api"`
	APIKey  string    `json:"apiKey"`
	BaseURL string    `json:"baseUrl"`
	Models  []piModel `json:"models"`
}
type piModel struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	ContextWindow int            `json:"contextWindow"`
	MaxTokens     int            `json:"maxTokens"`
	Reasoning     bool           `json:"reasoning"`
	Compat        map[string]any `json:"compat"`
	Cost          map[string]int `json:"cost"`
}

const piProviderName = "omarchy-local"

// prepareAgentDir writes the private Pi config and returns its path. The model URL must be local.
func prepareAgentDir(state string, m Model) (string, error) {
	base, err := LocalURL(m.URL)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(state, "pi-agent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	cfg := piModels{Providers: map[string]piProvider{piProviderName: {
		API: "openai-completions", APIKey: "local", BaseURL: base,
		Models: []piModel{{ID: m.Name, Name: m.Name, ContextWindow: 32768, MaxTokens: 1024,
			// Pi turns "--thinking off" into enable_thinking=false for the chat template; without this a reasoning
			// model spends the whole answer thinking (measured: 2.5 min and a truncated reply)
			Reasoning: true, Compat: map[string]any{"thinkingFormat": "chat-template",
				"chatTemplateKwargs": map[string]any{"enable_thinking": false}},
			Cost: map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}},
	}}}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	WriteFile(filepath.Join(dir, "models.json"), b)
	WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"quietStartup":true,"enableInstallTelemetry":false,"compaction":{"enabled":false},"retry":{"enabled":false}}`))
	return dir, nil
}

// PiArgs are the fixed flags: any change here is a security change (the tests pin them).
func PiArgs(agentDir, model, system string) []string {
	return []string{"-p", "--no-session", "--no-tools", "--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates",
		"--no-themes", "--no-context-files", "--offline", "--thinking", "off", "--agent-dir", agentDir,
		"--provider", piProviderName, "--model", model, "--system-prompt", system}
}

// PiEnv is everything Pi gets from the environment: nothing that carries a secret.
func PiEnv() []string {
	keep := []string{"PATH", "HOME", "LANG", "LC_ALL", "XDG_RUNTIME_DIR", "TERM"}
	var env []string
	for _, k := range keep {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "PI_OFFLINE=1", "PI_SKIP_VERSION_CHECK=1")
}

// RunPi sends the conversation to the local model through a confined Pi and returns its text.
// msgs[0] is the system prompt; the rest is shown as a transcript on stdin.
func RunPi(ctx context.Context, m Model, state string, msgs []Message) (string, error) {
	if len(msgs) < 2 || msgs[0].Role != "system" {
		return "", errors.New("pi needs a system prompt and a message")
	}
	if strings.TrimSpace(m.Name) == "" {
		return "", errors.New("no model name configured")
	}
	agentDir, err := prepareAgentDir(state, m)
	if err != nil {
		return "", err
	}
	var in strings.Builder
	for i, mm := range msgs[1:] {
		if i > 0 {
			role := map[string]string{"assistant": "Tu respuesta anterior", "user": "Datos nuevos"}[mm.Role]
			fmt.Fprintf(&in, "\n\n--- %s ---\n", role)
		}
		in.WriteString(mm.Content)
	}
	work, err := os.MkdirTemp("", "omarchy-agent-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	timeout := time.Duration(max(m.Timeout, 1)) * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, PiBin(), PiArgs(agentDir, m.Name, msgs[0].Content)...)
	cmd.Dir = work
	cmd.Env = PiEnv()
	cmd.Stdin = strings.NewReader(in.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var out, errb limitBuf
	out.max, errb.max = maxPiOutput, 4096
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("pi did not answer within %ds", int(timeout.Seconds()))
		}
		return "", fmt.Errorf("pi failed: %v: %s", err, Clip(strings.TrimSpace(errb.String()), 200))
	}
	s := strings.TrimSpace(out.String())
	if s == "" {
		return "", errors.New("pi returned no answer")
	}
	return s, nil
}

// limitBuf stops growing at max (the rest is dropped, so a runaway answer cannot fill memory).
// It does not embed bytes.Buffer on purpose: the promoted ReadFrom would bypass the limit.
type limitBuf struct {
	b   bytes.Buffer
	max int
}

func (l *limitBuf) Write(p []byte) (int, error) {
	if room := l.max - l.b.Len(); room > 0 {
		l.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (l *limitBuf) String() string { return l.b.String() }
