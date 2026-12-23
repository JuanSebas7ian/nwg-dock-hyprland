package agentkit

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Suggestion is one ready-made question shown as a chip under the Ask field of a widget screen. Label is what the chip
// says; Ask is the full request that goes to the agent when it is clicked (the user can still edit nothing: it is sent
// as is, through the same guardrails as anything typed by hand).
type Suggestion struct {
	Label string `json:"label"`
	Ask   string `json:"ask"`
}

// S builds a Suggestion (keeps the lists readable).
func S(label, ask string) Suggestion { return Suggestion{Label: label, Ask: ask} }

// Set maps a screen ("overview", "drive", "taste"…) to its suggestions.
type Set map[string][]Suggestion

// For returns the suggestions of a view. A hint such as "icloud:Folder" or "playlist/album Name" falls back to its
// first word (up to ':' or '/' or a space), so the screen the user is on decides, never the text of a folder.
func (s Set) For(view string) []Suggestion {
	if v, ok := s[view]; ok {
		return v
	}
	if i := strings.IndexAny(view, ":/ "); i > 0 {
		if v, ok := s[view[:i]]; ok {
			return v
		}
	}
	return nil
}

const (
	MinSuggestions = 3
	MaxSuggestions = 6
	MaxLabel       = 30
	MaxAsk         = 220
)

// A suggestion is a question to validate something; it must never be a push towards a change the agent cannot or must
// not do on its own (delete, upload, share, give passwords…).
var forbidden = regexp.MustCompile(`(?i)\b(borra\w*|elimina\w*|quita\w*|delete|remove|wipe|format\w*|sube|subir|upload|comparte|compartir|share|contrase[ñn]a\w*|password\w*|token\w*|clave\w*|secret\w*)\b`)

// Check returns what is wrong with a Set: every known view needs MinSuggestions..MaxSuggestions distinct, short,
// readable, harmless suggestions. Empty = fine. Widgets call it from their tests so a bad edit cannot ship.
func (s Set) Check(views []string) []string {
	var bad []string
	for _, v := range views {
		list, ok := s[v]
		if !ok {
			bad = append(bad, v+": no suggestions")
			continue
		}
		if len(list) < MinSuggestions || len(list) > MaxSuggestions {
			bad = append(bad, v+": needs "+itoa(MinSuggestions)+"-"+itoa(MaxSuggestions)+" suggestions")
		}
		labels, asks := map[string]bool{}, map[string]bool{}
		for _, x := range list {
			l, a := strings.TrimSpace(x.Label), strings.TrimSpace(x.Ask)
			switch {
			case l == "" || a == "":
				bad = append(bad, v+": empty label or ask")
			case utf8.RuneCountInString(l) > MaxLabel:
				bad = append(bad, v+": label too long: "+l)
			case utf8.RuneCountInString(a) > MaxAsk || utf8.RuneCountInString(a) < 12:
				bad = append(bad, v+": ask length out of range: "+l)
			case !strings.HasSuffix(a, "?") && !strings.HasSuffix(a, "."):
				bad = append(bad, v+": ask must be a full sentence: "+l)
			case forbidden.MatchString(a) || forbidden.MatchString(l):
				bad = append(bad, v+": pushes a change or a secret: "+l)
			case labels[strings.ToLower(l)] || asks[strings.ToLower(a)]:
				bad = append(bad, v+": duplicate: "+l)
			}
			labels[strings.ToLower(l)], asks[strings.ToLower(a)] = true, true
		}
	}
	for v := range s {
		known := false
		for _, k := range views {
			known = known || k == v
		}
		if !known {
			bad = append(bad, v+": suggestions for a view that does not exist")
		}
	}
	return bad
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	d := ""
	for ; n > 0; n /= 10 {
		d = string(rune('0'+n%10)) + d
	}
	return d
}

// Suggestions is For with a guaranteed non-nil list (so JSON shows [] and never null).
func Suggestions(s Set, view string) []Suggestion {
	if l := s.For(view); l != nil {
		return l
	}
	return []Suggestion{}
}
