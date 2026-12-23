package memagent

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// Guardrails on what a settings change may be. They sit on top of the guard's own validation (range, names) and the
// schema comes from the guard itself, so there is one source of truth.

// order: each row must stay strictly increasing (or non-decreasing where marked) after a change, so a setting can
// never invert the levels of the guard ("emergency" firing before "warning").
var order = [][]string{
	{"ramPanicAvailPct", "ramCritAvailPct", "ramWarnAvailPct"},
	{"ttePanic", "tteCrit", "tteWarn"},
	{"vramCritFreeMB", "vramWarnFreeMB", "voxtypeReloadFreeMB"},
	{"psiWarn", "psiCrit"},
}

const maxFactor = 2.0 // one proposal may at most halve or double a value; bigger moves are done by hand in Settings

// offWords: the user asked to stop the guard acting. Only then may `enabled` go to 0.
var offRe = regexp.MustCompile(`(?i)\b(apag\w*|desactiv\w*|deten\w*|pausa\w*|det[eé]n\w*|sin actuar|solo\s+(mira\w*|observ\w*|vigil\w*)|que\s+no\s+act[uú]e)\b`)

// CheckSet validates one numeric change against the live schema and the other settings.
func (s Snapshot) CheckSet(key string, v float64, userText string) error {
	sc, ok := s.schema(key)
	if !ok {
		return fmt.Errorf("«%s» is not a setting of the guard", clip(key))
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s: not a number", key)
	}
	if v < sc.Min || v > sc.Max {
		return fmt.Errorf("%s: %v is outside %v–%v", key, trim(v), trim(sc.Min), trim(sc.Max))
	}
	cur := s.num(key)
	if v == cur {
		return fmt.Errorf("%s is already %v", key, trim(v))
	}
	if sc.Unit == "bool" {
		if v != 0 && v != 1 {
			return fmt.Errorf("%s is on (1) or off (0)", key)
		}
		if key == "enabled" && v == 0 && !offRe.MatchString(userText) {
			return fmt.Errorf("switching the guard off needs you to ask for it (e.g. «apaga el guardián»)")
		}
		return nil
	}
	if cur > 0 && (v > cur*maxFactor || v < cur/maxFactor) {
		return fmt.Errorf("%s: %v is more than %vx away from %v; make bigger moves by hand in Settings", key, trim(v), trim(maxFactor), trim(cur))
	}
	for _, row := range order {
		idx := -1
		for i, k := range row {
			if k == key {
				idx = i
			}
		}
		if idx < 0 {
			continue
		}
		get := func(k string) float64 {
			if k == key {
				return v
			}
			return s.num(k)
		}
		for i := 0; i+1 < len(row); i++ {
			if get(row[i]) >= get(row[i+1]) {
				return fmt.Errorf("%s: %v would break the order %s", key, trim(v), strings.Join(row, " < "))
			}
		}
	}
	if key == "psiConfirm" && v > s.num("psiWarn") {
		return fmt.Errorf("psiConfirm must stay at or below psiWarn")
	}
	if key == "psiWarn" && v < s.num("psiConfirm") {
		return fmt.Errorf("psiWarn must stay at or above psiConfirm")
	}
	return nil
}

// neverFreeze mirrors the guard: mounts and audio are never paused.
func neverFreeze(unit string) bool {
	for _, w := range []string{"rclone", "fuse", "sshfs", "gvfs", "dropbox", "pipewire", "wireplumber"} {
		if strings.Contains(unit, w) {
			return true
		}
	}
	return false
}

func clip(s string) string {
	if len(s) > 30 {
		return s[:30]
	}
	return s
}

func inList(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
