package spotify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Lyrics come from LRCLIB (lrclib.net: free, no account, no key, synced and plain lyrics).
//
// They are OFF until you turn them on, because asking for lyrics tells that service which song is playing
// (title, artist, album and length: nothing about you). Hard limits in code: one fixed https host, 6 s timeout,
// 1 MB of response, 400 lines of at most 200 characters, results cached on disk (misses for a week), and the
// request carries no cookie, token, name or account.

const (
	lrclibBase    = "https://lrclib.net"
	maxLyricBytes = 1 << 20
	maxLyricLines = 400
	maxLyricChars = 200
	missTTL       = 7 * 24 * time.Hour
)

// LyricLine is one line; T is when it starts (ms). Plain lyrics have T = -1.
type LyricLine struct {
	T    int    `json:"t"`
	Text string `json:"text"`
}

// Lyrics is what the panel and the DJ get.
type Lyrics struct {
	Enabled      bool        `json:"enabled"`
	Found        bool        `json:"found"`
	Synced       bool        `json:"synced"`
	Instrumental bool        `json:"instrumental,omitempty"`
	Title        string      `json:"title,omitempty"`
	Artist       string      `json:"artist,omitempty"`
	Lines        []LyricLine `json:"lines"`
	Source       string      `json:"source,omitempty"`
}

// LyricQuery names a song. Only these four values ever leave the PC.
type LyricQuery struct {
	Title, Artist, Album string
	DurationSec          int
}

type LyricsStore struct {
	ConfigFile string // {"enabled": true|false}
	CacheDir   string
	Base       string // tests only; empty = lrclib.net
	HTTP       *http.Client
	Now        func() time.Time
}

func (s *LyricsStore) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *LyricsStore) Enabled() bool {
	b, err := os.ReadFile(s.ConfigFile)
	if err != nil {
		return false
	}
	var c struct {
		Enabled bool `json:"enabled"`
	}
	return json.Unmarshal(b, &c) == nil && c.Enabled
}

func (s *LyricsStore) SetEnabled(on bool) error {
	if err := os.MkdirAll(filepath.Dir(s.ConfigFile), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]bool{"enabled": on})
	tmp := s.ConfigFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.ConfigFile)
}

// cleanText drops control characters and markup-looking angle brackets and cuts to n characters.
func cleanText(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '<' || r == '>':
			b.WriteRune(' ')
		case unicode.IsControl(r) && r != '\t':
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if rs := []rune(out); len(rs) > n {
		out = string(rs[:n])
	}
	return out
}

var lrcStamp = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)

// ParseLRC reads "[mm:ss.xx] text" lines (a line may carry several stamps). Lines are sorted by time.
func ParseLRC(s string) []LyricLine {
	var out []LyricLine
	for _, raw := range strings.Split(s, "\n") {
		raw = strings.TrimSpace(raw)
		ms := lrcStamp.FindAllStringSubmatchIndex(raw, -1)
		if len(ms) == 0 {
			continue
		}
		text := cleanText(lrcStamp.ReplaceAllString(raw, ""), maxLyricChars)
		for _, m := range ms {
			mi, _ := strconv.Atoi(raw[m[2]:m[3]])
			se, _ := strconv.Atoi(raw[m[4]:m[5]])
			frac := 0
			if m[6] >= 0 {
				f := raw[m[6]:m[7]]
				frac, _ = strconv.Atoi((f + "00")[:3])
			}
			out = append(out, LyricLine{T: (mi*60+se)*1000 + frac, Text: text})
			if len(out) >= maxLyricLines {
				break
			}
		}
		if len(out) >= maxLyricLines {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

func plainLines(s string) []LyricLine {
	var out []LyricLine
	for _, raw := range strings.Split(s, "\n") {
		out = append(out, LyricLine{T: -1, Text: cleanText(raw, maxLyricChars)})
		if len(out) >= maxLyricLines {
			break
		}
	}
	for len(out) > 0 && out[len(out)-1].Text == "" {
		out = out[:len(out)-1]
	}
	return out
}

type lrcRecord struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	Plain        string  `json:"plainLyrics"`
	Synced       string  `json:"syncedLyrics"`
}

func (r lrcRecord) lyrics(q LyricQuery) Lyrics {
	l := Lyrics{Enabled: true, Title: cleanText(q.Title, 100), Artist: cleanText(q.Artist, 100), Lines: []LyricLine{}, Source: "lrclib.net"}
	switch {
	case r.Instrumental:
		l.Found, l.Instrumental = true, true
	case strings.TrimSpace(r.Synced) != "":
		if ls := ParseLRC(r.Synced); len(ls) > 0 {
			l.Found, l.Synced, l.Lines = true, true, ls
		}
	}
	if !l.Found && strings.TrimSpace(r.Plain) != "" {
		if ls := plainLines(r.Plain); len(ls) > 0 {
			l.Found, l.Lines = true, ls
		}
	}
	return l
}

func (s *LyricsStore) key(q LyricQuery) string {
	h := sha256.Sum256([]byte(strings.ToLower(q.Artist + "\x00" + q.Title + "\x00" + q.Album + "\x00" + strconv.Itoa(q.DurationSec))))
	return hex.EncodeToString(h[:12])
}

func (s *LyricsStore) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 6 * time.Second}
}

func (s *LyricsStore) fetch(ctx context.Context, path string, q url.Values, out any) (int, error) {
	base := s.Base
	if base == "" {
		base = lrclibBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path+"?"+q.Encode(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "omarchy-spotify-widget")
	resp, err := s.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return 404, nil
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, fmt.Errorf("lyrics service answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxLyricBytes))
	if err != nil {
		return 200, err
	}
	return 200, json.Unmarshal(b, out)
}

// Get returns the lyrics of a song, or Enabled:false (without touching the network) while they are off.
func (s *LyricsStore) Get(ctx context.Context, q LyricQuery) (Lyrics, error) {
	q = LyricQuery{Title: cleanText(q.Title, 150), Artist: cleanText(q.Artist, 150), Album: cleanText(q.Album, 150), DurationSec: q.DurationSec}
	if !s.Enabled() {
		return Lyrics{Enabled: false, Lines: []LyricLine{}}, nil
	}
	if q.Title == "" || q.Artist == "" {
		return Lyrics{Enabled: true, Lines: []LyricLine{}}, errors.New("a title and an artist are needed")
	}
	cf := filepath.Join(s.CacheDir, s.key(q)+".json")
	if b, err := os.ReadFile(cf); err == nil {
		var l Lyrics
		if json.Unmarshal(b, &l) == nil {
			if l.Found {
				l.Enabled = true
				return l, nil
			}
			if st, err := os.Stat(cf); err == nil && s.now().Sub(st.ModTime()) < missTTL {
				l.Enabled = true
				return l, nil
			}
		}
	}
	var rec *lrcRecord
	if q.Album != "" && q.DurationSec > 0 {
		var r lrcRecord
		v := url.Values{"track_name": {q.Title}, "artist_name": {q.Artist}, "album_name": {q.Album}, "duration": {strconv.Itoa(q.DurationSec)}}
		code, err := s.fetch(ctx, "/api/get", v, &r)
		if err != nil {
			return Lyrics{Enabled: true, Lines: []LyricLine{}}, err
		}
		if code == 200 {
			rec = &r
		}
	}
	if rec == nil {
		var rs []lrcRecord
		v := url.Values{"track_name": {q.Title}, "artist_name": {q.Artist}}
		if _, err := s.fetch(ctx, "/api/search", v, &rs); err != nil {
			return Lyrics{Enabled: true, Lines: []LyricLine{}}, err
		}
		best, bestGap := -1, 1<<30
		for i, r := range rs {
			if r.Synced == "" && r.Plain == "" && !r.Instrumental {
				continue
			}
			gap := 0
			if q.DurationSec > 0 {
				gap = int(r.Duration) - q.DurationSec
				if gap < 0 {
					gap = -gap
				}
				if gap > 4 {
					continue // another version of the song
				}
			}
			if r.Synced == "" {
				gap += 5 // a synced version within the tolerance beats a plain one
			}
			if gap < bestGap {
				best, bestGap = i, gap
			}
		}
		if best >= 0 {
			rec = &rs[best]
		}
	}
	l := Lyrics{Enabled: true, Title: q.Title, Artist: q.Artist, Lines: []LyricLine{}}
	if rec != nil {
		l = rec.lyrics(q)
	}
	if b, err := json.Marshal(l); err == nil && os.MkdirAll(s.CacheDir, 0o700) == nil {
		_ = os.WriteFile(cf, b, 0o600)
	}
	return l, nil
}

// Text is the lyrics as plain text for the DJ (no timestamps), cut to n characters.
func (l Lyrics) Text(n int) string {
	var parts []string
	size := 0
	for _, ln := range l.Lines {
		if ln.Text == "" {
			continue
		}
		parts = append(parts, ln.Text)
		if size += len(ln.Text) + 3; size >= n {
			break
		}
	}
	return cleanText(strings.Join(parts, " / "), n)
}

// firstArtist is the main artist of "A, B".
func firstArtist(sub string) string {
	if i := strings.Index(sub, ","); i >= 0 {
		sub = sub[:i]
	}
	return strings.TrimSpace(sub)
}
