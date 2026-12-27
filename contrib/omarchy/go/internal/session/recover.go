package session

// Recovery limits: restoring after a Hyprland crash must not become a crash
// loop, nor fill the memory.

import (
	"strconv"
	"strings"
)

const (
	restoreWindow = 600     // seconds
	maxRestores   = 2       // within restoreWindow: one login plus one recovery
	MinFreeKB     = 3 << 20 // 3 GB
)

// AllowRestore takes the times (unix seconds, one per line) of earlier restores
// and returns whether another may run now, with the history to store.
func AllowRestore(history string, now int64) (bool, string) {
	var recent []string
	for _, f := range strings.Fields(history) {
		if t, err := strconv.ParseInt(f, 10, 64); err == nil && now >= t && now-t < restoreWindow {
			recent = append(recent, f)
		}
	}
	if len(recent) >= maxRestores {
		return false, strings.Join(recent, "\n")
	}
	return true, strings.Join(append(recent, strconv.FormatInt(now, 10)), "\n")
}

// AvailableKB reads MemAvailable from /proc/meminfo text (-1 if absent).
func AvailableKB(meminfo string) int {
	for _, line := range strings.Split(meminfo, "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "MemAvailable:" {
			if n, err := strconv.Atoi(f[1]); err == nil {
				return n
			}
		}
	}
	return -1
}
