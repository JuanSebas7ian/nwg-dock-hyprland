package hwagent

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestEveryHardwareScreenHasGoodSuggestions(t *testing.T) {
	if bad := Suggested.Check(Views); len(bad) != 0 {
		t.Fatal(strings.Join(bad, "\n"))
	}
}

func TestSuggestionScreensAreTheTabsOfThePanel(t *testing.T) {
	b, err := os.ReadFile("../../../bar/plugins/juansebas7ian.hardware/Panel.qml")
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
	for _, need := range []string{`"suggest"`, "root.ask(", "omarchy-hw", "ask-apply", "SecurityTab", "autopilot-state", "autopilot", "undo"} {
		if !strings.Contains(string(b), need) {
			t.Fatalf("the panel is not wired: missing %s", need)
		}
	}
}

func TestEverySuggestionReachesTheAgentAndChangesNothing(t *testing.T) {
	for _, v := range Views {
		for _, s := range Suggested[v] {
			x := newFx(t, `{"reply":"Todo bien.","actions":[]}`)
			a := x.ag.Ask(t.Context(), s.Ask, v)
			if !a.OK || a.Reply == "" || len(x.prompts) != 1 || !strings.Contains(x.prompts[0], s.Ask) || !strings.Contains(x.prompts[0], "PESTAÑA ABIERTA EN EL PANEL: "+v) {
				t.Fatalf("%s / %s: %+v", v, s.Label, a)
			}
			if len(a.Proposals) != 0 || len(x.termRun) != 0 {
				t.Fatalf("%s / %s: asking must not change anything", v, s.Label)
			}
			for _, r := range x.ran {
				if strings.HasPrefix(r, "REFUSED") {
					t.Fatalf("%s: tried a forbidden command %s", s.Label, r)
				}
			}
		}
	}
}
