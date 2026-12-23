package spotify

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestEverySpotifyScreenHasGoodSuggestions(t *testing.T) {
	if bad := Suggested.Check(Views); len(bad) != 0 {
		t.Fatal(strings.Join(bad, "\n"))
	}
}

// The screens that have suggestions are the tabs of the panel (plus an opened playlist or album).
func TestSuggestionScreensAreTheTabsOfThePanel(t *testing.T) {
	b, err := os.ReadFile("../../../bar/plugins/juansebas7ian.spotify/Panel.qml")
	if err != nil {
		t.Skip("panel not in this checkout")
	}
	var tabs []string
	for _, m := range regexp.MustCompile(`Chip \{ label: "[^"]*"; on: root\.tab === "(\w+)"`).FindAllSubmatch(b, -1) {
		tabs = append(tabs, string(m[1]))
	}
	want := append([]string{"playlist"}, tabs...)
	got := append([]string(nil), Views...)
	sort.Strings(want)
	sort.Strings(got)
	if len(tabs) < 6 || strings.Join(want, ",") != strings.Join(got, ",") {
		t.Fatalf("panel tabs %v (+playlist), suggestion screens %v", tabs, Views)
	}
	if !strings.Contains(string(b), `"suggest"`) || !strings.Contains(string(b), "root.ask(") {
		t.Fatal("the panel does not show the suggestions")
	}
	if !strings.Contains(string(b), `"playlist/album "`) {
		t.Fatal("the open-list hint changed: update the 'playlist' screen")
	}
}

func TestEveryHintTheSpotifyPanelSendsHasSuggestions(t *testing.T) {
	for _, hint := range []string{"recent", "playlists", "albums", "liked", "top", "taste", "search", "playlist/album Mi lista"} {
		if len(Suggested.For(hint)) < 3 {
			t.Errorf("%q has no suggestions", hint)
		}
	}
}

// Clicking a chip is the same as typing it: the DJ gets the question and the screen, and a question alone neither
// plays anything nor touches the library.
func TestEverySuggestionReachesTheDJOnItsScreen(t *testing.T) {
	for _, v := range Views {
		hint := v
		if v == "playlist" {
			hint = "playlist/album Liked"
		}
		for _, s := range Suggested[v] {
			fx := newAgentFixture(t, `{"reply":"Claro.","actions":[]}`)
			a := fx.ag.Ask(context.Background(), s.Ask, hint)
			if !a.OK || a.Reply == "" {
				t.Fatalf("%s / %s: %+v", v, s.Label, a)
			}
			if len(fx.prompt) != 1 || !strings.Contains(fx.prompt[0], s.Ask) || !strings.Contains(fx.prompt[0], v) {
				t.Fatalf("%s / %s: the model must get the question and the screen:\n%v", v, s.Label, fx.prompt)
			}
			if len(a.Applied)+len(a.Proposals) != 0 || fx.f.count("PUT /me/player/play") != 0 || fx.f.count("PUT /me/library") != 0 {
				t.Fatalf("%s / %s: a question must change nothing: %+v", v, s.Label, a)
			}
		}
	}
}
