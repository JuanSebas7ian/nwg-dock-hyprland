// Package news summarizes the official Omarchy release notes for the Drivers
// tab: what each update brings, in a few lines. Read only; the text is shown
// as plain text and never acted on.
package news

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	api   = "https://api.github.com/repos/omacom/omarchy/releases?per_page=6"
	pages = "https://github.com/omacom/omarchy/releases/tag/"
	ttl   = 6 * time.Hour
)

type Release struct {
	Version    string   `json:"version"`
	Date       string   `json:"date"`
	URL        string   `json:"url"`
	New        bool     `json:"new"` // newer than the installed Omarchy
	Summary    string   `json:"summary"`
	Highlights []string `json:"highlights"`
}

type Result struct {
	OK        bool      `json:"ok"`
	Error     string    `json:"error,omitempty"`
	Installed string    `json:"installed"`
	Releases  []Release `json:"releases"`
}

type raw struct {
	Tag        string `json:"tag_name"`
	Published  string `json:"published_at"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

var (
	tagRe    = regexp.MustCompile(`^v\d+(\.\d+){1,3}$`)
	linkRe   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	creditRe = regexp.MustCompile(`,? by @.*$`)
)

func clean(s string, max int) string {
	s = linkRe.ReplaceAllString(s, "$1")
	s = creditRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(strings.NewReplacer("`", "", "**", "").Replace(s))
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return s
}

// parse keeps the opening paragraph and the first change of each section.
func parse(body string) (summary string, highlights []string) {
	highlights = []string{}
	section := ""
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			section = clean(line[3:], 40)
		case section == "" && summary == "" && line != "" && !strings.ContainsAny(line[:1], "#-*["):
			summary = clean(line, 420)
		case section != "" && strings.HasPrefix(line, "- ") && len(highlights) < 8:
			highlights = append(highlights, section+": "+clean(line[2:], 150))
			section = ""
		}
	}
	return summary, highlights
}

func numbers(v string) []int {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	var n []int
	for _, p := range strings.Split(v, ".") {
		i, _ := strconv.Atoi(p)
		n = append(n, i)
	}
	return n
}

func newer(a, b string) bool {
	x, y := numbers(a), numbers(b)
	for i := 0; i < len(x) || i < len(y); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

// pick returns the releases still to install and the installed one (at most 4).
func pick(all []raw, installed string) []Release {
	out := []Release{}
	for _, r := range all {
		if r.Draft || r.Prerelease || !tagRe.MatchString(r.Tag) || len(out) == 4 {
			continue
		}
		rel := Release{Version: r.Tag[1:], URL: pages + r.Tag, New: installed != "" && newer(r.Tag, installed)}
		if len(r.Published) >= 10 {
			rel.Date = r.Published[:10]
		}
		rel.Summary, rel.Highlights = parse(r.Body)
		out = append(out, rel)
		if !rel.New {
			break
		}
	}
	return out
}

func installedVersion() string {
	b, err := exec.Command("pacman", "-Q", "omarchy").Output()
	f := strings.Fields(string(b))
	if err != nil || len(f) != 2 {
		return ""
	}
	v, _, _ := strings.Cut(f[1], "-")
	return v
}

func download(url string) ([]byte, error) {
	res, err := (&http.Client{Timeout: 12 * time.Second}).Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 2<<20))
}

// load uses the cached notes while fresh, and when GitHub cannot be reached.
func load(cache, url string, force bool) ([]raw, error) {
	var all []raw
	old, oldErr := os.ReadFile(cache)
	if st, err := os.Stat(cache); !force && oldErr == nil && err == nil && time.Since(st.ModTime()) < ttl {
		if json.Unmarshal(old, &all) == nil {
			return all, nil
		}
	}
	b, err := download(url)
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		if oldErr == nil && json.Unmarshal(old, &all) == nil {
			return all, nil
		}
		return nil, err
	}
	if os.MkdirAll(filepath.Dir(cache), 0o700) == nil {
		_ = os.WriteFile(cache, b, 0o600)
	}
	return all, nil
}

// Get is what `omarchy-drivers news` prints.
func Get(force bool) Result {
	dir, _ := os.UserCacheDir()
	res := Result{Installed: installedVersion(), Releases: []Release{}}
	all, err := load(filepath.Join(dir, "omarchy-drivers", "news.json"), api, force)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.OK, res.Releases = true, pick(all, res.Installed)
	return res
}
