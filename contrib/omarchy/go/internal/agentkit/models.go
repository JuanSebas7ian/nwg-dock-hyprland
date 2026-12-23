package agentkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Model choice, shared by every widget agent. The list is what the local router serves right now
// (GET /models on loopback; it does not load anything). A widget may pin its own model; if the pinned
// or configured model no longer exists (deleted, renamed) the agent falls back and says so, instead of breaking.

const fallbackModel = "gemma4-12b"

// ListModels asks the local server which chat models it serves (embedding models are left out).
func ListModels(ctx context.Context, m Model) ([]string, error) {
	base, err := LocalURL(m.URL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/models", nil)
	resp, err := httpClient(Model{Timeout: 4}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("local model server unreachable (%s): %w", base, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(data, &r) != nil {
		return nil, errors.New("the model server did not list its models")
	}
	var out []string
	for _, d := range r.Data {
		if validModelName.MatchString(d.ID) && !strings.Contains(strings.ToLower(d.ID), "embed") {
			out = append(out, d.ID)
		}
	}
	sort.Strings(out)
	return out, nil
}

var validModelName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)

// Choice is the model a widget will use now.
type Choice struct {
	Model     Model    `json:"-"`
	Name      string   `json:"name"`
	Pinned    string   `json:"pinned"`         // what this widget asked for ("" = the shared default)
	Note      string   `json:"note,omitempty"` // set when it had to fall back
	Available []string `json:"available"`
	Err       string   `json:"error,omitempty"` // the server could not be asked
}

// Pick chooses the model for a widget: its own pin, else the shared one, else gemma4-12b, else any that exists.
func Pick(ctx context.Context, c Config, widget string) Choice {
	pinned := c.Widget(widget).Model
	want := pinned
	if want == "" {
		want = c.Model.Name
	}
	ch := Choice{Model: c.Model, Pinned: pinned, Available: []string{}}
	avail, err := ListModels(ctx, c.Model)
	if err != nil {
		ch.Err = err.Error() // cannot verify: keep what is configured, the run will report the real problem
		ch.Name, ch.Model.Name = want, want
		return ch
	}
	ch.Available = avail
	has := func(n string) bool {
		for _, a := range avail {
			if a == n {
				return true
			}
		}
		return false
	}
	switch {
	case has(want):
		ch.Name = want
	default:
		for _, alt := range []string{c.Model.Name, fallbackModel} {
			if alt != want && has(alt) {
				ch.Name = alt
				break
			}
		}
		if ch.Name == "" && len(avail) > 0 {
			ch.Name = avail[0]
		}
		if ch.Name == "" {
			ch.Err = "the model server has no chat models"
			ch.Name = want
		} else {
			ch.Note = fmt.Sprintf("model %q is not available any more; using %q", want, ch.Name)
		}
	}
	ch.Model.Name = ch.Name
	return ch
}

// SetWidgetModel pins a model for one widget ("default" or "" clears the pin). The name must exist on the server.
func SetWidgetModel(ctx context.Context, widget, name string) error {
	c := Load()
	if name != "" && name != "default" {
		if !validModelName.MatchString(name) {
			return fmt.Errorf("%q is not a model name", name)
		}
		avail, err := ListModels(ctx, c.Model)
		if err != nil {
			return err
		}
		found := false
		for _, a := range avail {
			found = found || a == name
		}
		if !found {
			return fmt.Errorf("the server does not serve %q (available: %s)", name, strings.Join(avail, ", "))
		}
	} else {
		name = ""
	}
	if !validWidget.MatchString(widget) {
		return fmt.Errorf("bad widget name %q", widget)
	}
	raw := map[string]any{}
	if b, err := os.ReadFile(ConfigPath()); err == nil {
		_ = json.Unmarshal(b, &raw) // keeps whatever else the file holds
	}
	ws, _ := raw["widgets"].(map[string]any)
	if ws == nil {
		ws = map[string]any{}
	}
	w, _ := ws[widget].(map[string]any)
	if w == nil {
		w = map[string]any{}
	}
	if name == "" {
		delete(w, "model")
	} else {
		w["model"] = name
	}
	ws[widget] = w
	raw["widgets"] = ws
	b, _ := json.MarshalIndent(raw, "", "  ")
	if err := os.MkdirAll(filepath.Dir(ConfigPath()), 0o700); err != nil {
		return err
	}
	WriteFile(ConfigPath(), b)
	return nil
}

var validWidget = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
