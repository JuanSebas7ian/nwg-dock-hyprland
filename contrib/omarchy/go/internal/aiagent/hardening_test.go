package aiagent

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestForgedPendingAgainstEveryCheck(t *testing.T) {
	x := newFx(t)
	x.ag.savePending([]Proposal{
		{ID: "a1", Action: Action{Type: "unload", Name: "flint-v1.1-ud-q3_k_xl"}},                // not loaded
		{ID: "a2", Action: Action{Type: "default", Name: "flint-v1.1-ud-q3_k_xl"}},               // already the default
		{ID: "a3", Action: Action{Type: "backend", Value: "llama"}},                              // already llama
		{ID: "a4", Action: Action{Type: "set", Key: "idleSeconds", Value: "30"}},                 // under the minimum
		{ID: "a5", Action: Action{Type: "set", Key: "maxLoaded", Value: "9"}},                    // over the maximum
		{ID: "a6", Action: Action{Type: "set", Key: "ctx", Name: "gemma4-12b", Value: "999999"}}, // over the model's limit
		{ID: "a7", Action: Action{Type: "set", Key: "autoTune", Value: "on"}},                    // already on
		{ID: "a8", Action: Action{Type: "pull_ollama", Name: "embeddinggemma:latest"}},           // already installed
		{ID: "a9", Action: Action{Type: "load", Name: "gemma4-12b"}},                             // already loaded
	}, "hola")
	for _, id := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9"} {
		if _, err := x.ag.Apply(context.Background(), id); err == nil {
			t.Errorf("%s must be refused", id)
		}
	}
	if len(x.acts) != 0 {
		t.Fatalf("%v", x.acts)
	}
}

func TestLiteralLimits(t *testing.T) {
	var acts []string
	for i := 0; i < 8; i++ {
		acts = append(acts, `{"type":"set","key":"idleSeconds","value":"600"}`)
	}
	x := newFx(t, `{"reply":"x","actions":[`+strings.Join(acts, ",")+`]}`)
	if ans := ask(x, "cambia"); !strings.Contains(strings.Join(ans.Dropped, "|"), "beyond the limit of 5") {
		t.Fatalf("%v", ans.Dropped)
	}
	z := newFx(t)
	for i := 0; i < 60; i++ {
		z.ag.budget("looks", 60).Charge(1)
	}
	if !strings.Contains(z.ag.lookup(Action{Type: "search_hf", Value: "x", Label: "x"}), "daily limit") {
		t.Fatal("60 lookups a day")
	}
	w := newFx(t)
	for i := 0; i < 20; i++ {
		w.ag.budget("edits", 20).Charge(1)
	}
	if err := w.ag.Exec(Action{Type: "load", Name: "qwen2.5-coder-7b"}, ""); err == nil || len(w.acts) != 0 {
		t.Fatal("20 changes a day")
	}
	p := newFx(t)
	for i := 0; i < 3; i++ {
		p.ag.budget("pulls", 3).Charge(1)
	}
	if err := p.ag.Exec(Action{Type: "pull_hf", Repo: "acme/Coder-7B-GGUF", Quant: "Q4_K_M"}, ""); err == nil || len(p.acts) != 0 {
		t.Fatal("3 downloads a day")
	}
}

func TestSearchCodesDoNotSurviveToTheNextQuestion(t *testing.T) {
	x := newFx(t,
		`{"reply":"busco","actions":[{"type":"search_hf","query":"coder"}]}`,
		`{"reply":"ok","actions":[]}`,
		`{"reply":"ok","actions":[{"type":"pull_hf","ref":"R1","quant":"Q4_K_M"}]}`)
	ask(x, "busca")
	if ans := ask(x, "baja el primero"); len(ans.Proposals) != 0 {
		t.Fatalf("codes of a previous question must not work: %+v", ans)
	}
}

func TestRestartInsightNeedsARunningServer(t *testing.T) {
	x := newFx(t)
	x.llama()["pendingRestart"] = true
	x.llama()["running"] = false
	for _, i := range Insights(x.snap()) {
		if i.Key == "pending-restart" {
			t.Fatal("a stopped server has nothing to restart")
		}
	}
}

func TestOnlyThirtyModelsGetCodes(t *testing.T) {
	x := newFx(t)
	ms := x.llama()["models"].([]any)
	for i := 0; i < 35; i++ {
		ms = append(ms, mdl(fmt.Sprintf("zz-extra-%02d", i), "hf", GiB, "unloaded", "gpu", 4096, 8192))
	}
	x.llama()["models"] = ms
	if n := len(x.snap().ModelsView()); n != 30 {
		t.Fatalf("%d", n)
	}
	if _, why := x.ag.resolve(x.snap(), modelAction{Type: "load", Ref: "M31"}, ""); why == "" {
		t.Fatal("M31 does not exist")
	}
}
