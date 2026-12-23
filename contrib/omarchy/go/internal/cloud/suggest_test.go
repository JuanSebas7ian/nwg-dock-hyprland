package cloud

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestEveryCloudScreenHasGoodSuggestions(t *testing.T) {
	if bad := Suggested.Check(Views); len(bad) != 0 {
		t.Fatal(strings.Join(bad, "\n"))
	}
}

// The screens that have suggestions are exactly the tabs of the panel: nothing is missing and nothing is stale.
func TestSuggestionScreensAreTheTabsOfThePanel(t *testing.T) {
	b, err := os.ReadFile("../../../bar/plugins/juansebas7ian.cloud/Panel.qml")
	if err != nil {
		t.Skip("panel not in this checkout")
	}
	m := regexp.MustCompile(`tabOrder: \[([^\]]*)\]`).FindSubmatch(b)
	if m == nil {
		t.Fatal("tabOrder not found in the panel")
	}
	var tabs []string
	for _, x := range strings.Split(string(m[1]), ",") {
		tabs = append(tabs, strings.Trim(strings.TrimSpace(x), `"`))
	}
	if strings.Join(tabs, ",") != strings.Join(Views, ",") {
		t.Fatalf("panel tabs %v, suggestion screens %v", tabs, Views)
	}
	if !strings.Contains(string(b), `"suggest"`) || !strings.Contains(string(b), "root.ask(") {
		t.Fatal("the panel does not show the suggestions")
	}
}

// Clicking a chip sends its full question, with the screen as context, through the same agent as typing it: the model
// is told the question and the view, and nothing changes by itself.
func TestEverySuggestionReachesTheAgentOnItsScreen(t *testing.T) {
	hints := map[string]string{"overview": "overview", "drive": "drive:", "icloud": "icloud:", "photos": "photos", "dropbox": "dropbox:"}
	for _, v := range Views {
		for _, s := range Suggested[v] {
			x := newFx(t, `{"reply":"Todo bien.","actions":[]}`)
			a := x.ag.Ask(t.Context(), s.Ask, hints[v])
			if !a.OK || a.Reply == "" {
				t.Fatalf("%s / %s: %+v", v, s.Label, a)
			}
			if len(x.prompts) != 1 || !strings.Contains(x.prompts[0], s.Ask) {
				t.Fatalf("%s / %s: the model must get the question", v, s.Label)
			}
			want := "PESTAÑA ABIERTA EN EL PANEL: " + hints[v]
			if strings.Contains(hints[v], ":") {
				want = "CARPETA ABIERTA EN EL PANEL"
			}
			if !strings.Contains(x.prompts[0], want) {
				t.Errorf("%s: the model must know which screen the user is on (%q)", v, want)
			}
			if len(a.Applied)+len(a.Proposals) != 0 || len(x.keep)+len(x.refresh)+len(x.units) != 0 {
				t.Fatalf("%s / %s: a question must change nothing: %+v", v, s.Label, a)
			}
		}
	}
}

func TestEveryHintTheCloudPanelSendsHasSuggestions(t *testing.T) {
	for _, hint := range []string{"overview", "drive:", "icloud:", "icloud:Mi carpeta/sub", "photos", "dropbox:"} {
		if len(Suggested.For(hint)) < 3 {
			t.Errorf("%q has no suggestions", hint)
		}
	}
}
