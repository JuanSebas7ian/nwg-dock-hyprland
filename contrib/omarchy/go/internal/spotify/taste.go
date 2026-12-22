package spotify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Taste is what you listen to most, read-only, from your own top artists in three time ranges
// (about 4 weeks, 6 months, all time). Genres come from Spotify's artist data; the families group them
// ("bossa nova" and "cool jazz" both count as jazz) so the DJ and the skill can talk about tendencies.
type Taste struct {
	GenresKnown bool                `json:"genresKnown"` // false when Spotify gave no genre data at all
	Families    []Share             `json:"families"`    // share of your listening by family, biggest first
	Genres      []Share             `json:"genres"`      // top specific genres
	Recent      []Share             `json:"recent"`      // families in the last ~4 weeks only
	Rising      []string            `json:"rising"`      // families that are bigger lately than in the long run
	Steady      []string            `json:"steady"`      // families present in all three ranges
	Artists     map[string][]string `json:"artists"`     // "short"|"medium"|"long" -> artist names
	UpdatedAt   int64               `json:"updatedAt"`
	Error       string              `json:"error,omitempty"`
}

type Share struct {
	Name string `json:"name"`
	Pct  int    `json:"pct"`
}

type tasteArtist struct {
	Name   string   `json:"name"`
	Genres []string `json:"genres"`
}

var ranges = []struct {
	api, key string
	weight   float64
}{{"short_term", "short", 3}, {"medium_term", "medium", 2}, {"long_term", "long", 1}}

// families: the first keyword found in a genre decides its family (order matters: specific before general).
var families = []struct{ name, words string }{
	{"christian / gospel", "christian|gospel|worship|ccm|alabanza|cristian"},
	{"latin", "latin|reggaeton|salsa|bachata|cumbia|vallenato|merengue|urbano|trap latino|corrido|regional mexican|tango|bossa|mpb|samba|colombian"},
	{"hip hop / rap", "hip hop|rap|trap|drill|grime"},
	{"r&b / soul", "r&b|soul|funk|neo soul|motown|quiet storm"},
	{"jazz / blues", "jazz|blues|swing|bebop|big band|lounge"},
	{"classical / soundtrack", "classical|orchestra|opera|baroque|piano|score|soundtrack|film|neoclassical|chamber"},
	{"electronic / dance", "electro|edm|house|techno|trance|dubstep|drum and bass|dance|synth|downtempo|idm|ambient|chillwave|lo-fi|lofi|chillhop"},
	{"metal / hard rock", "metal|hard rock|hardcore|grunge|punk|emo|screamo"},
	{"rock / alternative", "rock|alternative|indie|shoegaze|britpop|new wave|post-|garage"},
	{"folk / country", "folk|country|bluegrass|americana|singer-songwriter|acoustic"},
	{"reggae / world", "reggae|ska|dub|afro|world|celtic|flamenco|k-pop|j-pop|bollywood|arab"},
	{"pop", "pop|adult standards|easy listening|boy band|girl group|idol"},
}

// Family names the family of one genre ("other" when no keyword matches).
func Family(genre string) string {
	g := strings.ToLower(genre)
	for _, f := range families {
		for _, w := range strings.Split(f.words, "|") {
			if strings.Contains(g, w) {
				return f.name
			}
		}
	}
	return "other"
}

func shares(m map[string]float64, top int) []Share {
	total := 0.0
	for _, v := range m {
		total += v
	}
	out := []Share{}
	if total == 0 {
		return out
	}
	type kv struct {
		k string
		v float64
	}
	var l []kv
	for k, v := range m {
		l = append(l, kv{k, v})
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].v != l[j].v {
			return l[i].v > l[j].v
		}
		return l[i].k < l[j].k
	})
	for i, e := range l {
		if i >= top {
			break
		}
		if p := int(e.v/total*100 + 0.5); p > 0 {
			out = append(out, Share{e.k, p})
		}
	}
	return out
}

// BuildTaste turns top artists per range into the profile. Rank counts: the first artist weighs 50, the 50th weighs 1.
func BuildTaste(byRange map[string][]tasteArtist) Taste {
	t := Taste{Artists: map[string][]string{}, Families: []Share{}, Genres: []Share{}, Recent: []Share{}, Rising: []string{}, Steady: []string{}}
	fam, gen, short := map[string]float64{}, map[string]float64{}, map[string]float64{}
	famBy := map[string]map[string]float64{"short": {}, "medium": {}, "long": {}}
	for _, r := range ranges {
		for i, a := range byRange[r.key] {
			if i < 12 {
				t.Artists[r.key] = append(t.Artists[r.key], a.Name)
			}
			w := float64(len(byRange[r.key])-i) * r.weight
			if len(a.Genres) == 0 {
				continue
			}
			t.GenresKnown = true
			for _, g := range a.Genres {
				f := Family(g)
				share := w / float64(len(a.Genres)) // an artist with 5 genres is not 5 artists
				fam[f] += share
				gen[g] += share
				famBy[r.key][f] += share
				if r.key == "short" {
					short[f] += share
				}
			}
		}
	}
	delete(fam, "other")
	delete(short, "other")
	t.Families, t.Genres, t.Recent = shares(fam, 8), shares(gen, 12), shares(short, 6)
	pct := func(key string) map[string]int {
		m := map[string]int{}
		cp := map[string]float64{}
		for k, v := range famBy[key] {
			if k != "other" {
				cp[k] = v
			}
		}
		for _, s := range shares(cp, 20) {
			m[s.Name] = s.Pct
		}
		return m
	}
	sp, lp := pct("short"), pct("long")
	for f, p := range sp {
		if p >= 8 && p >= lp[f]+8 {
			t.Rising = append(t.Rising, f)
		}
	}
	for f, p := range sp {
		if p >= 5 && lp[f] >= 5 && pct("medium")[f] >= 5 {
			t.Steady = append(t.Steady, f)
		}
	}
	sort.Strings(t.Rising)
	sort.Strings(t.Steady)
	return t
}

// Classifier fills in genres for artists Spotify gave none for (it stopped sending them in 2026).
type Classifier func(ctx context.Context, names []string) map[string][]string

// LoadTaste reads the cached profile without touching the network (the DJ uses it as context).
func LoadTaste(file string) (Taste, bool) {
	var t Taste
	b, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(b, &t) != nil || t.Error != "" {
		return Taste{}, false
	}
	return t, true
}

// Taste reads your top artists (cached for 6 hours in file) and builds the profile.
func (c *Catalog) Taste(ctx context.Context, file string, force bool, classify Classifier) Taste {
	if !force && file != "" {
		if st, err := os.Stat(file); err == nil && c.now().Sub(st.ModTime()) < 6*time.Hour {
			var t Taste
			if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &t) == nil && t.Error == "" {
				return t
			}
		}
	}
	by := map[string][]tasteArtist{}
	var firstErr error
	for _, r := range ranges {
		var res struct {
			Items []tasteArtist `json:"items"`
		}
		if err := c.API.Do(ctx, http.MethodGet, "/me/top/artists", url.Values{"limit": {"50"}, "time_range": {r.api}}, nil, &res); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		by[r.key] = res.Items
	}
	if classify != nil {
		var need []string
		seen := map[string]bool{}
		for _, as := range by {
			for _, a := range as {
				if len(a.Genres) == 0 && !seen[a.Name] {
					seen[a.Name] = true
					need = append(need, a.Name)
				}
			}
		}
		if len(need) > 0 {
			got := classify(ctx, need)
			for k, as := range by {
				for i := range as {
					if len(as[i].Genres) == 0 {
						as[i].Genres = got[as[i].Name]
					}
				}
				by[k] = as
			}
		}
	}
	t := BuildTaste(by)
	t.UpdatedAt = c.now().Unix()
	if firstErr != nil && len(by) == 0 {
		t.Error = firstErr.Error()
		return t
	}
	if file != "" {
		_ = os.MkdirAll(filepath.Dir(file), 0o700)
		if b, err := json.Marshal(t); err == nil {
			_ = os.WriteFile(file, b, 0o600)
		}
	}
	return t
}

// Summary is the text the DJ gets: tendencies only (no listening history), a few lines.
func (t Taste) Summary() string {
	if t.Error != "" || (!t.GenresKnown && len(t.Artists["short"]) == 0) {
		return ""
	}
	var b strings.Builder
	join := func(s []Share, n int) string {
		var p []string
		for i, e := range s {
			if i >= n {
				break
			}
			p = append(p, e.Name+" "+itoa(e.Pct)+"%")
		}
		return strings.Join(p, ", ")
	}
	if t.GenresKnown {
		b.WriteString("TUS GÉNEROS (lo que más escuchas): " + join(t.Families, 6) + "\n")
		if len(t.Rising) > 0 {
			b.WriteString("  últimamente subiendo: " + strings.Join(t.Rising, ", ") + "\n")
		}
		if len(t.Genres) > 0 {
			b.WriteString("  estilos concretos: " + join(t.Genres, 6) + "\n")
		}
	}
	if a := t.Artists["short"]; len(a) > 0 {
		b.WriteString("  artistas de las últimas semanas: " + strings.Join(a[:min(len(a), 6)], ", ") + "\n")
	}
	return b.String()
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
