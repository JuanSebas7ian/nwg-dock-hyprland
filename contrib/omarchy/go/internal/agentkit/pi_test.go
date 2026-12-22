package agentkit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// standIn writes a fake `pi` that records how it was run and answers with the given shell snippet.
func standIn(t *testing.T, body string) (bin, log string) {
	d := t.TempDir()
	bin, log = filepath.Join(d, "pi"), filepath.Join(d, "log")
	script := "#!/bin/sh\n{ echo \"ARGS: $*\"; echo \"CWD: $(pwd)\"; echo \"LS: $(ls -A | wc -l)\"; env | sed 's/^/ENV: /'; echo \"STDIN: $(cat)\"; } > " + log + "\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMARCHY_PI_BIN", bin)
	return
}

var local = Model{URL: "http://127.0.0.1:8080/v1", Name: "gemma4-12b", Timeout: 5}

func msgs() []Message {
	return []Message{{"system", "REGLAS"}, {"user", "PREGUNTA HOLA"}}
}

func TestPiRunsConfined(t *testing.T) {
	_, log := standIn(t, `echo '{"reply":"ok"}'`)
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	t.Setenv("GITHUB_TOKEN", "ghp-secret")
	t.Setenv("SSH_AUTH_SOCK", "/run/ssh")
	state := t.TempDir()
	out, err := RunPi(context.Background(), local, state, msgs())
	if err != nil || out != `{"reply":"ok"}` {
		t.Fatalf("%q %v", out, err)
	}
	b, _ := os.ReadFile(log)
	l := string(b)
	for _, must := range []string{"-p", "--no-session", "--no-tools", "--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates",
		"--no-themes", "--no-context-files", "--offline", "--thinking off", "--provider omarchy-local", "--model gemma4-12b", "--agent-dir " + filepath.Join(state, "pi-agent")} {
		if !strings.Contains(l, must) {
			t.Errorf("flag %q missing:\n%s", must, l)
		}
	}
	for _, leak := range []string{"sk-secret", "ghp-secret", "/run/ssh", "ANTHROPIC", "GITHUB", "SSH_AUTH"} {
		if strings.Contains(l, leak) {
			t.Errorf("%s leaked into pi's environment", leak)
		}
	}
	home, _ := os.UserHomeDir()
	if strings.Contains(l, "CWD: "+home+"\n") || !strings.Contains(l, "LS: 0") {
		t.Errorf("pi must start in an empty temporary directory:\n%s", l)
	}
	if !strings.Contains(l, "STDIN: PREGUNTA HOLA") || !strings.Contains(l, "--system-prompt REGLAS") {
		t.Errorf("prompt not delivered:\n%s", l)
	}
	var cfg piModels
	mb, _ := os.ReadFile(filepath.Join(state, "pi-agent", "models.json"))
	if !strings.Contains(string(mb), `"thinkingFormat": "chat-template"`) || !strings.Contains(string(mb), `"enable_thinking": false`) {
		t.Fatalf("thinking must be switched off through the chat template: %s", mb)
	}
	if json.Unmarshal(mb, &cfg) != nil || len(cfg.Providers) != 1 || cfg.Providers[piProviderName].BaseURL != "http://127.0.0.1:8080/v1" {
		t.Fatalf("pi must know exactly one provider, the local one: %s", mb)
	}
}

func TestPiRefusesRemoteModelsWithoutRunningAnything(t *testing.T) {
	_, log := standIn(t, `echo hi`)
	for _, u := range []string{"https://api.openai.com/v1", "http://10.0.0.5:8080/v1", "http://127.0.0.1.evil.com/v1"} {
		m := local
		m.URL = u
		if _, err := RunPi(context.Background(), m, t.TempDir(), msgs()); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("pi was started for a non-local model")
	}
}

func TestPiIsKilledAtTheDeadlineWithItsChildren(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "child.pid")
	standIn(t, "sleep 30 & echo $! > "+pidfile+"\nsleep 30")
	m := local
	m.Timeout = 1
	start := time.Now()
	_, err := RunPi(context.Background(), m, t.TempDir(), msgs())
	if err == nil || time.Since(start) > 6*time.Second {
		t.Fatalf("not stopped in time: %v after %s", err, time.Since(start))
	}
	time.Sleep(200 * time.Millisecond)
	b, _ := os.ReadFile(pidfile)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid == 0 || syscall.Kill(pid, 0) == nil {
		t.Fatalf("the child process %d of pi survived the deadline", pid)
	}
}

func TestPiOutputIsCapped(t *testing.T) {
	standIn(t, `head -c 3000000 /dev/zero | tr '\0' 'a'`)
	out, err := RunPi(context.Background(), local, t.TempDir(), msgs())
	if err != nil || len(out) > maxPiOutput {
		t.Fatalf("%d %v", len(out), err)
	}
}

func TestPiFailureAndEmptyAnswer(t *testing.T) {
	standIn(t, `echo boom >&2; exit 3`)
	if _, err := RunPi(context.Background(), local, t.TempDir(), msgs()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("%v", err)
	}
	standIn(t, `true`)
	if _, err := RunPi(context.Background(), local, t.TempDir(), msgs()); err == nil {
		t.Fatal("an empty answer is an error")
	}
	if _, err := RunPi(context.Background(), local, t.TempDir(), msgs()[:1]); err == nil {
		t.Fatal("needs a user message")
	}
}

func TestRunnerDefaultsToPi(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if Load().Model.Runner != "pi" {
		t.Fatal("pi must be the default runner")
	}
	_ = os.MkdirAll(filepath.Dir(ConfigPath()), 0o700)
	_ = os.WriteFile(ConfigPath(), []byte(`{"model":{"runner":"whatever"}}`), 0o600)
	if Load().Model.Runner != "pi" {
		t.Fatal("an unknown runner must not switch the guard off")
	}
}
