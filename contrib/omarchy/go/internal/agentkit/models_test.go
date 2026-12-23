package agentkit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func router(t *testing.T, ids ...string) Model {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		var d []map[string]string
		for _, id := range ids {
			d = append(d, map[string]string{"id": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
	}))
	t.Cleanup(srv.Close)
	return Model{URL: srv.URL + "/v1", Name: "gemma4-12b", Timeout: 5, Runner: "pi"}
}

func cfgWith(m Model, pin string) Config {
	return Config{Model: m, Widgets: map[string]WidgetCfg{"spotify": {Model: pin}}}
}

func TestListModelsSkipsEmbeddingsAndBadNames(t *testing.T) {
	m := router(t, "gemma4-12b", "nomic-embed-text", "qwen3.6-35b", "bad name!", "x/../y")
	got, err := ListModels(context.Background(), m)
	if err != nil || strings.Join(got, ",") != "gemma4-12b,qwen3.6-35b" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := ListModels(context.Background(), Model{URL: "https://api.example.com/v1"}); err == nil {
		t.Fatal("a remote server must be refused")
	}
}

func TestPickFollowsThePinAndFallsBackWhenItIsGone(t *testing.T) {
	m := router(t, "gemma4-12b", "qwen3.6-35b")
	ch := Pick(context.Background(), cfgWith(m, "qwen3.6-35b"), "spotify")
	if ch.Name != "qwen3.6-35b" || ch.Note != "" || ch.Model.Name != "qwen3.6-35b" {
		t.Fatalf("%+v", ch)
	}
	ch = Pick(context.Background(), cfgWith(m, "deleted-model"), "spotify")
	if ch.Name != "gemma4-12b" || !strings.Contains(ch.Note, "deleted-model") || ch.Pinned != "deleted-model" {
		t.Fatalf("a deleted pin must fall back and say so: %+v", ch)
	}
	// the shared model is gone too: use the built-in default, then anything that exists
	m2 := router(t, "gemma4-12b")
	m2.Name = "old-shared"
	if ch = Pick(context.Background(), cfgWith(m2, ""), "spotify"); ch.Name != "gemma4-12b" || ch.Note == "" {
		t.Fatalf("%+v", ch)
	}
	m3 := router(t, "only-one")
	if ch = Pick(context.Background(), cfgWith(m3, ""), "spotify"); ch.Name != "only-one" || ch.Note == "" {
		t.Fatalf("%+v", ch)
	}
	m4 := router(t)
	if ch = Pick(context.Background(), cfgWith(m4, ""), "spotify"); ch.Err == "" {
		t.Fatalf("an empty server must be reported: %+v", ch)
	}
}

func TestPickWithTheServerDownKeepsTheConfiguredModel(t *testing.T) {
	ch := Pick(context.Background(), cfgWith(Model{URL: "http://127.0.0.1:1/v1", Name: "gemma4-12b"}, "qwen3.6-35b"), "spotify")
	if ch.Err == "" || ch.Name != "qwen3.6-35b" {
		t.Fatalf("%+v", ch)
	}
}

func TestSetWidgetModel(t *testing.T) {
	m := router(t, "gemma4-12b", "qwen3.6-35b")
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.MkdirAll(dir+"/omarchy-agents", 0o700)
	_ = os.WriteFile(ConfigPath(), []byte(`{"model":{"url":"`+m.URL+`","name":"gemma4-12b"},"widgets":{"spotify":{"maxAutoPerDay":7},"cloud":{"off":true}},"extra":1}`), 0o600)
	ctx := context.Background()
	if err := SetWidgetModel(ctx, "spotify", "qwen3.6-35b"); err != nil {
		t.Fatal(err)
	}
	c := Load()
	if c.Widget("spotify").Model != "qwen3.6-35b" || c.Widget("spotify").MaxAutoPerDay != 7 || !c.Widget("cloud").Off {
		t.Fatalf("other settings must survive: %+v", c.Widgets)
	}
	if b, _ := os.ReadFile(ConfigPath()); !strings.Contains(string(b), `"extra"`) {
		t.Fatal("unknown keys must survive")
	}
	for _, bad := range []string{"not-served", "bad name", "../x", strings.Repeat("a", 90)} {
		if err := SetWidgetModel(ctx, "spotify", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := SetWidgetModel(ctx, "Bad Widget", "qwen3.6-35b"); err == nil {
		t.Error("bad widget name accepted")
	}
	if Load().Widget("spotify").Model != "qwen3.6-35b" {
		t.Fatal("a refused change must not touch the file")
	}
	if err := SetWidgetModel(ctx, "spotify", "default"); err != nil || Load().Widget("spotify").Model != "" {
		t.Fatalf("default clears the pin: %v", err)
	}
}

func TestFallbackPrefersTheKnownDefaultOverAnyModel(t *testing.T) {
	m := router(t, "aaa-tiny", "gemma4-12b")
	m.Name = "gone-shared"
	if ch := Pick(context.Background(), cfgWith(m, "gone-pin"), "spotify"); ch.Name != "gemma4-12b" {
		t.Fatalf("%+v", ch)
	}
}
