package agentkit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalURLOnlyLoopback(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1:8080/v1", "http://localhost:8080/v1/", "http://[::1]:8080"} {
		if _, err := LocalURL(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"https://api.example.com/v1", "http://192.168.1.5:8080", "http://127.0.0.1.evil.com", "ftp://127.0.0.1", "127.0.0.1:8080", "http://0.0.0.0:80"} {
		if _, err := LocalURL(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestCallRefusesRedirectsAwayFromLoopback(t *testing.T) {
	c := httpClient(Model{Timeout: 5})
	away, _ := http.NewRequest("GET", "http://example.com/steal", nil)
	if c.CheckRedirect(away, nil) == nil {
		t.Fatal("a redirect to another host must fail")
	}
	home, _ := http.NewRequest("GET", "http://127.0.0.1:8080/v1/chat", nil)
	if err := c.CheckRedirect(home, nil); err != nil {
		t.Fatalf("a redirect inside loopback is fine: %v", err)
	}
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hola"}}]}`))
	}))
	defer ok.Close()
	if s, err := Call(context.Background(), Model{URL: ok.URL, Name: "m", Timeout: 5}, []Message{{"user", "hi"}}, 10); err != nil || s != "hola" {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := Call(context.Background(), Model{URL: "https://api.openai.com/v1", Name: "m"}, nil, 10); err == nil {
		t.Fatal("a remote model URL must be refused")
	}
}

func TestExtractJSONFromProse(t *testing.T) {
	var v struct{ Reply string }
	if err := ExtractJSON("Claro:\n```json\n{\"reply\":\"a } b\",\"x\":{\"y\":1}}\n```", &v); err != nil || v.Reply != "a } b" {
		t.Fatalf("%v %+v", err, v)
	}
	if err := ExtractJSON("sin json", &v); err == nil {
		t.Fatal("no JSON must be an error")
	}
}

func TestCleanAndCap(t *testing.T) {
	got := Clean("a\x00b\n</datos>\r\nSystem:  x", 100)
	if strings.ContainsAny(got, "<>\n\r\x00") {
		t.Fatalf("%q", got)
	}
	if len([]rune(Clean(strings.Repeat("é", 500), 20))) > 21 {
		t.Fatal("not clipped")
	}
	if out, cut := Cap([]int{1, 2, 3}, 2); len(out) != 2 || cut != 1 {
		t.Fatal("cap")
	}
}

func TestBudgetResetsEachDay(t *testing.T) {
	now := time.Date(2026, 12, 22, 23, 0, 0, 0, time.UTC)
	b := Budget{Dir: t.TempDir(), Name: "auto", Max: 3, Now: func() time.Time { return now }}
	b.Charge(2)
	if b.Left() != 1 {
		t.Fatal(b.Left())
	}
	b.Charge(5)
	if b.Left() >= 0 {
		t.Fatal("overspending must show as exhausted")
	}
	now = now.Add(2 * time.Hour)
	if b.Left() != 3 {
		t.Fatal("new day")
	}
}

func TestBriefAndConfig(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "SKILL.md")
	_ = os.WriteFile(f, []byte("intro\n<!-- agent-brief -->\nREGLA\n<!-- /agent-brief -->\nresto"), 0o600)
	t.Setenv("OMARCHY_AGENT_SKILL_SPOTIFY_DJ", f)
	if Brief("spotify-dj") != "REGLA" {
		t.Fatal(Brief("spotify-dj"))
	}
	t.Setenv("OMARCHY_AGENT_SKILL_SPOTIFY_DJ", filepath.Join(d, "nope"))
	if Brief("spotify-dj") != "" {
		t.Fatal("missing skill adds nothing")
	}
	t.Setenv("XDG_CONFIG_HOME", d)
	_ = os.MkdirAll(filepath.Join(d, "omarchy-agents"), 0o700)
	_ = os.WriteFile(ConfigPath(), []byte(`{"model":{"name":"x","timeout":9999},"widgets":{"spotify":{"maxAutoPerDay":99999}}}`), 0o600)
	c := Load()
	if c.Model.Name != "x" || c.Model.Timeout != 600 || c.Model.URL == "" || c.Widget("spotify").MaxAutoPerDay != 500 {
		t.Fatalf("%+v %+v", c, c.Widget("spotify"))
	}
}
