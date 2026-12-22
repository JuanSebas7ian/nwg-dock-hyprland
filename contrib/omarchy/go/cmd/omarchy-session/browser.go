package main

import (
	"os"
	"path/filepath"
	"regexp"

	"omarchy/internal/session"
)

// browsers: window class -> profile folder under ~/.config and command.
var browsers = map[string][2]string{
	"google-chrome": {"google-chrome", "google-chrome-stable"},
	"chromium":      {"chromium", "chromium"},
}

// addBrowser saves the tabs of each browser window and the page each web app is on.
func addBrowser(windows []session.Window) {
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	addAppPages(windows, filepath.Join(cfg, "google-chrome"))
	for class, b := range browsers {
		var idx []int
		var titles []string
		for i, w := range windows {
			if w.Class == class {
				idx, titles = append(idx, i), append(titles, w.Title)
			}
		}
		if len(idx) == 0 {
			continue
		}
		for n, m := range session.MatchBrowser(titles, session.ChromeWindows(filepath.Join(cfg, b[0]), "Session")) {
			if m == nil {
				continue
			}
			windows[idx[n]].Browser = m
			windows[idx[n]].Launch = &session.Launch{Kind: "browser", Argv: session.BrowserArgs(b[1], *m)}
		}
	}
}

var crxClass = regexp.MustCompile(`^chrome-([a-p]{32})-(.+)$`)

// addAppPages reopens an installed web app on the page it was showing.
func addAppPages(windows []session.Window, dir string) {
	var all []session.BrowserWindow
	for i, w := range windows {
		m := crxClass.FindStringSubmatch(w.Class)
		if m == nil {
			continue
		}
		if all == nil {
			all = session.ChromeWindows(dir, "Apps")
		}
		for j := len(all) - 1; j >= 0; j-- { // the latest window of the app
			b := all[j]
			if b.App != "_crx_"+m[1] || b.Active >= len(b.Tabs) {
				continue
			}
			page := b.Tabs[b.Active]
			windows[i].Browser = &session.BrowserWindow{Profile: b.Profile, App: b.App, Tabs: []session.Tab{page}}
			windows[i].Launch = &session.Launch{Kind: "cmd", Argv: []string{"google-chrome-stable",
				"--profile-directory=" + b.Profile, "--app-id=" + m[1], "--app-launch-url-for-shortcuts-menu-item=" + page.URL}}
			break
		}
	}
}
