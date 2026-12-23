package agentkit

import (
	"encoding/json"
	"strings"
	"testing"
)

func okList() []Suggestion {
	return []Suggestion{S("Uno", "¿Cómo va todo esto de la nube?"), S("Dos", "¿Qué hay en esta carpeta de ahora?"), S("Tres", "Dime qué pesa más en este servicio.")}
}

func TestForFallsBackToTheScreenNotToTheFolderText(t *testing.T) {
	s := Set{"icloud": okList(), "playlist": okList()[:3], "drive": okList()}
	for hint, want := range map[string]string{"icloud": "icloud", "icloud:Tesis": "icloud", "icloud:": "icloud", "playlist/album Mi lista": "playlist", "drive:": "drive"} {
		if got := s.For(hint); got == nil || &got[0] != &s[want][0] {
			t.Errorf("%q should use %q", hint, want)
		}
	}
	for _, hint := range []string{"", "nada", ":icloud", "/drive", "otra:cosa"} {
		if s.For(hint) != nil {
			t.Errorf("%q has no screen", hint)
		}
	}
	// an exact screen name wins over its prefix rule
	s["a:b"] = okList()[:1]
	if len(s.For("a:b")) != 1 {
		t.Fatal("exact match first")
	}
}

func TestSuggestionsNeverMarshalAsNull(t *testing.T) {
	b, _ := json.Marshal(Suggestions(Set{}, "nada"))
	if string(b) != "[]" {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(Suggestions(Set{"x": okList()}, "x"))
	if !strings.Contains(string(b), `"label":"Uno"`) || !strings.Contains(string(b), `"ask":"¿Cómo`) {
		t.Fatalf("%s", b)
	}
}

func TestCheckAcceptsAGoodSet(t *testing.T) {
	if bad := (Set{"a": okList(), "b": okList()}).Check([]string{"a", "b"}); len(bad) != 0 {
		t.Fatalf("%v", bad)
	}
}

func TestCheckFindsEveryKindOfDefect(t *testing.T) {
	long := strings.Repeat("x", MaxLabel+1)
	huge := "¿" + strings.Repeat("a", MaxAsk) + "?"
	with := func(i int, f func(*Suggestion)) []Suggestion {
		l := okList()
		f(&l[i])
		return l
	}
	cases := map[string][]Suggestion{
		"empty label":       with(0, func(x *Suggestion) { x.Label = "  " }),
		"empty ask":         with(0, func(x *Suggestion) { x.Ask = "" }),
		"label too long":    with(1, func(x *Suggestion) { x.Label = long }),
		"ask too long":      with(1, func(x *Suggestion) { x.Ask = huge }),
		"ask too short":     with(2, func(x *Suggestion) { x.Ask = "¿Qué?" }),
		"not a sentence":    with(2, func(x *Suggestion) { x.Ask = "dime que pasa con todo esto ahora mismo" }),
		"duplicate label":   with(1, func(x *Suggestion) { x.Label = "UNO" }),
		"duplicate ask":     with(1, func(x *Suggestion) { x.Ask = okList()[0].Ask }),
		"too few":           okList()[:2],
		"too many":          append(okList(), S("Cuatro", "¿Cuarta pregunta de prueba aquí?"), S("Cinco", "¿Quinta pregunta de prueba aquí?"), S("Seis", "¿Sexta pregunta de prueba aquí?"), S("Siete", "¿Séptima pregunta de prueba aquí?")),
		"asks to delete":    with(0, func(x *Suggestion) { x.Ask = "Borra todo lo que esté repetido en mi nube." }),
		"asks to share":     with(0, func(x *Suggestion) { x.Ask = "¿Puedes compartir esta carpeta con mi equipo?" }),
		"asks for password": with(0, func(x *Suggestion) { x.Ask = "¿Cuál es la contraseña que dejé en mis notas?" }),
		"label pushes":      with(0, func(x *Suggestion) { x.Label = "Delete duplicates" }),
	}
	for name, list := range cases {
		if bad := (Set{"a": list}).Check([]string{"a"}); len(bad) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
	if bad := (Set{}).Check([]string{"a"}); len(bad) != 1 || !strings.Contains(bad[0], "no suggestions") {
		t.Fatalf("a screen without suggestions: %v", bad)
	}
	if bad := (Set{"a": okList(), "fantasma": okList()}).Check([]string{"a"}); len(bad) != 1 || !strings.Contains(bad[0], "does not exist") {
		t.Fatalf("a screen that does not exist: %v", bad)
	}
}

func TestLengthsAreCountedInCharactersNotBytes(t *testing.T) {
	l := okList()
	l[0].Label = strings.Repeat("ñ", MaxLabel) // 30 characters, 60 bytes
	if bad := (Set{"a": l}).Check([]string{"a"}); len(bad) != 0 {
		t.Fatalf("%v", bad)
	}
	l[0].Ask = "¿" + strings.Repeat("ñ", MaxAsk-2) + "?" // exactly MaxAsk characters
	if bad := (Set{"a": l}).Check([]string{"a"}); len(bad) != 0 {
		t.Fatalf("%v", bad)
	}
}

func TestItoa(t *testing.T) {
	for n, w := range map[int]string{0: "0", 3: "3", 6: "6", 30: "30", 220: "220"} {
		if itoa(n) != w {
			t.Errorf("%d -> %s", n, itoa(n))
		}
	}
}
