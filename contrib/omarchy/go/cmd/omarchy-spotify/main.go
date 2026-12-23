// omarchy-spotify is the backend of the Spotify bar widget. Every command
// prints one JSON line (watch prints a log). Playback on this PC is spotifyd
// (Spotify Connect device "Omarchy"); everything else is the Web API with the
// user's own Spotify app token, refreshed here (no spotify-player daemon).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"omarchy/internal/agentkit"
	"omarchy/internal/jsonout"
	"omarchy/internal/spotify"
)

const usage = `usage: omarchy-spotify <command>
  setup-state                     connected? own client id? spotifyd running?
  library [--force]               recent, playlists, albums, top, liked (cached 10 min)
  tracks <playlist|album uri>     songs of a list
  search <text>                   tracks, albums, playlists, artists (10 each)
  devices                         Spotify Connect devices
  local-play                      play on this PC with whatever there is
  play-uri <uri>                  play a list or a song on this PC
  play <context|-> <track|-> [ms] play a song inside a list, optionally from a position
  pause
  device <id|name>                move playback to another device
  queue <track uri> | queue-list
  like|unlike|liked <uri>...
  playlist-add <playlist> <track>...  playlist-remove <playlist> <track>...
  playlist-create <name>
  remember <uri>                  last song seen (cold start)
  heal                            fix playback now if spotifyd broke
  lyrics --title T --artist A [--album B] [--seconds N]   lyrics of a song (only when turned on)
  lyrics-enable on|off | lyrics-status                      turn lyrics on/off (they ask lrclib.net which song plays)
  taste [--force]                 what you listen to most: genre families, rising genres, top artists (cached 6 h)
  models | model <name|default>   local models you can pick for the DJ; "default" follows the shared choice
  ask <text> [--view v]           talk to the DJ (local model): plays right away, library changes wait for a click
  suggest [--view <screen>]   ready-made questions for a screen
  ask-state | ask-apply <id|all> | ask-discard | ask-clear
  watch                           follow spotifyd's log and heal automatically (service)`

type app struct {
	catalog *spotify.Catalog
	player  *spotify.Player
	healer  *spotify.Healer
	tokens  *spotify.TokenStore
	last    spotify.LastURI
	spdConf string
	agent   *spotify.Agent
	lyrics  *spotify.LyricsStore
}

func newApp() *app {
	home, _ := os.UserHomeDir()
	cache := os.Getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(home, ".cache")
	}
	barCache := filepath.Join(cache, "spotify-bar")
	_ = os.MkdirAll(barCache, 0o700)
	tokens := &spotify.TokenStore{
		Path:     filepath.Join(home, ".config", "omarchy-spotify", "token.json"),
		Seed:     filepath.Join(home, ".cache", "spotify-player", "user_client_token.json"),
		ClientID: spotify.ClientIDFromToml(filepath.Join(home, ".config", "spotify-player", "app.toml")),
	}
	api := &spotify.Client{Tokens: tokens}
	sys := spotify.UserSystemd{}
	player := &spotify.Player{API: api, Sys: sys, Device: "Omarchy", Unit: "spotifyd.service"}
	cfg := agentkit.Load()
	ag := &spotify.Agent{Cat: nil, Pick: func(ctx context.Context) agentkit.Choice { return agentkit.Pick(ctx, agentkit.Load(), "spotify") }, Player: player, Model: cfg.Model, Cfg: cfg.Widget("spotify"), Dir: agentkit.StateDir("spotify"),
		Last: spotify.LastURI(filepath.Join(barCache, "last-uri")), TasteFile: filepath.Join(barCache, "taste.json"), Brief: strings.TrimSpace(agentkit.Brief("spotify-dj") + "\n\n" + agentkit.Brief("generos-y-recomendaciones") + "\n\n" + agentkit.Brief("letras-canciones"))}
	lyr := &spotify.LyricsStore{ConfigFile: filepath.Join(home, ".config", "omarchy-spotify", "lyrics.json"), CacheDir: filepath.Join(barCache, "lyrics")}
	ag.Lyrics = lyr
	a := &app{
		lyrics:  lyr,
		catalog: &spotify.Catalog{API: api, CacheFile: filepath.Join(barCache, "library.json")},
		player:  player,
		healer: &spotify.Healer{Player: player, Sys: sys, CacheDir: filepath.Join(cache, "spotifyd"),
			Window: 10 * time.Minute, Max: 3, Log: os.Stderr},
		tokens:  tokens,
		last:    spotify.LastURI(filepath.Join(barCache, "last-uri")),
		spdConf: filepath.Join(home, ".config", "spotifyd", "spotifyd.conf"),
		agent:   ag,
	}
	ag.Cat = a.catalog
	ag.PlayFn = a.playHealing
	return a
}

// playHealing plays and, when spotifyd took the order but is stuck, restarts it with a clean cache and tries once more.
func (a *app) playHealing(ctx context.Context, req spotify.PlayRequest) error {
	err := a.player.Play(ctx, req)
	if errors.Is(err, spotify.ErrNotStarted) {
		_, _ = a.healer.CleanRecentCache()
		_ = a.player.Sys.RestartUnit(a.player.Unit)
		err = a.player.Play(ctx, req)
	}
	return err
}

func dash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

func fail(err error) int {
	jsonout.Err(err.Error())
	return 1
}

func (a *app) run(ctx context.Context, cmd string, args []string) int {
	switch cmd {
	case "setup-state":
		_, spdErr := exec.LookPath("spotifyd")
		active := exec.Command("systemctl", "--user", "is-active", "-q", "spotifyd.service").Run() == nil
		_, confErr := os.Stat(a.spdConf)
		jsonout.Print(map[string]any{"installed": spdErr == nil && confErr == nil, "authenticated": a.tokens.Connected(),
			"ownClientId": a.tokens.ClientID != "", "daemon": active, "device": a.player.Device})
	case "library":
		force := len(args) > 0 && args[0] == "--force"
		jsonout.Print(a.catalog.Library(ctx, force))
	case "tracks":
		if len(args) < 1 {
			return fail(errors.New("tracks needs a playlist or album"))
		}
		tracks, err := a.catalog.Tracks(ctx, args[0])
		if err != nil {
			jsonout.Print(map[string]any{"ok": false, "error": err.Error(), "uri": args[0], "tracks": []any{}})
			return 1
		}
		jsonout.Print(map[string]any{"ok": true, "uri": args[0], "tracks": tracks})
	case "lyrics-status":
		jsonout.Print(map[string]any{"ok": true, "enabled": a.lyrics.Enabled()})
	case "lyrics-enable":
		if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
			return fail(errors.New("lyrics-enable needs on or off"))
		}
		if err := a.lyrics.SetEnabled(args[0] == "on"); err != nil {
			return fail(err)
		}
		jsonout.Print(map[string]any{"ok": true, "enabled": args[0] == "on"})
	case "lyrics":
		q := spotify.LyricQuery{}
		for i := 0; i+1 < len(args); i += 2 {
			switch args[i] {
			case "--title":
				q.Title = args[i+1]
			case "--artist":
				q.Artist = args[i+1]
			case "--album":
				q.Album = args[i+1]
			case "--seconds":
				q.DurationSec, _ = strconv.Atoi(args[i+1])
			}
		}
		l, err := a.lyrics.Get(ctx, q)
		if err != nil {
			jsonout.Print(map[string]any{"ok": false, "enabled": l.Enabled, "error": err.Error(), "lines": []any{}})
			return 1
		}
		jsonout.Print(map[string]any{"ok": true, "lyrics": l})
	case "search":
		if len(args) < 1 {
			return fail(errors.New("search needs text"))
		}
		res, err := a.catalog.Search(ctx, args[0])
		if err != nil {
			return fail(err)
		}
		jsonout.Print(map[string]any{"ok": true, "query": args[0], "results": res})
	case "devices":
		devs, err := a.player.Devices(ctx)
		if err != nil {
			jsonout.Print(map[string]any{"devices": []any{}, "error": err.Error()})
			return 1
		}
		jsonout.Print(map[string]any{"devices": devs, "error": ""})
	case "local-play":
		via, err := a.player.Resume(ctx, a.last)
		if errors.Is(err, spotify.ErrNotStarted) {
			if res, herr := a.healer.Heal(ctx, spotify.SigStopped); herr == nil && res == "resumed" {
				err, via = nil, "healed"
			}
		}
		if err != nil {
			return fail(err)
		}
		jsonout.OK(map[string]any{"via": via})
	case "play-uri", "play":
		var req spotify.PlayRequest
		if cmd == "play-uri" {
			if len(args) < 1 {
				return fail(errors.New("play-uri needs a URI"))
			}
			kind, _, ok := spotify.ParseURI(args[0])
			if !ok {
				return fail(fmt.Errorf("not a Spotify URI: %q", args[0]))
			}
			if kind == "track" || kind == "episode" {
				req.Track = args[0]
			} else {
				req.Context = args[0]
			}
		} else {
			if len(args) < 2 {
				return fail(errors.New("play needs <context|-> <track|->"))
			}
			req.Context, req.Track = dash(args[0]), dash(args[1])
			if len(args) > 2 {
				req.PositionMs, _ = strconv.Atoi(args[2])
			}
		}
		if err := a.playHealing(ctx, req); err != nil {
			return fail(err)
		}
		if req.Track != "" {
			a.last.Write(req.Track)
		}
		jsonout.OK(nil)
	case "pause":
		if err := a.player.Pause(ctx); err != nil {
			return fail(err)
		}
		jsonout.OK(nil)
	case "device":
		if len(args) < 1 {
			return fail(errors.New("device needs a name"))
		}
		if err := a.player.Transfer(ctx, args[0], true); err != nil {
			return fail(err)
		}
		jsonout.OK(nil)
	case "queue":
		if len(args) < 1 {
			return fail(errors.New("queue needs a song"))
		}
		if err := a.player.Queue(ctx, args[0]); err != nil {
			return fail(err)
		}
		jsonout.OK(nil)
	case "queue-list":
		q, err := a.player.QueueList(ctx)
		if err != nil {
			return fail(err)
		}
		jsonout.OK(map[string]any{"queue": q})
	case "like", "unlike":
		if err := a.catalog.Like(ctx, args, cmd == "like"); err != nil {
			return fail(err)
		}
		jsonout.OK(nil)
	case "liked":
		m, err := a.catalog.Liked(ctx, args)
		if err != nil {
			return fail(err)
		}
		jsonout.OK(map[string]any{"liked": m})
	case "playlist-add", "playlist-remove":
		if len(args) < 2 {
			return fail(errors.New(cmd + " needs <playlist> <track>..."))
		}
		var err error
		if cmd == "playlist-add" {
			err = a.catalog.PlaylistAdd(ctx, args[0], args[1:])
		} else {
			err = a.catalog.PlaylistRemove(ctx, args[0], args[1:])
		}
		if err != nil {
			return fail(err)
		}
		jsonout.OK(nil)
	case "playlist-create":
		if len(args) < 1 {
			return fail(errors.New("playlist-create needs a name"))
		}
		e, err := a.catalog.PlaylistCreate(ctx, args[0])
		if err != nil {
			return fail(err)
		}
		jsonout.OK(map[string]any{"playlist": e})
	case "taste":
		force := len(args) > 0 && args[0] == "--force"
		jsonout.Print(a.agent.Taste(ctx, force))
	case "ask":
		if len(args) < 1 {
			return fail(errors.New("ask needs text"))
		}
		view := ""
		if len(args) >= 3 && args[1] == "--view" {
			view = args[2]
		}
		jsonout.Print(a.agent.Ask(ctx, args[0], view))
	case "suggest":
		// suggest [--view <hint>]: the ready-made questions for a screen (no model, no state, instant)
		if len(args) >= 2 && args[0] == "--view" {
			jsonout.Print(map[string]any{"ok": true, "view": args[1], "suggestions": agentkit.Suggestions(spotify.Suggested, args[1])})
		} else {
			jsonout.Print(map[string]any{"ok": true, "all": spotify.Suggested})
		}
	case "ask-state":
		jsonout.Print(a.agent.State(ctx))
	case "models":
		jsonout.Print(a.agent.State(ctx))
	case "model":
		if len(args) < 1 {
			return fail(errors.New("model needs a name or default"))
		}
		if err := agentkit.SetWidgetModel(ctx, "spotify", args[0]); err != nil {
			return fail(err)
		}
		a.agent.Cfg = agentkit.Load().Widget("spotify")
		jsonout.Print(a.agent.State(ctx))
	case "ask-apply":
		if len(args) < 1 {
			return fail(errors.New("ask-apply needs an id or all"))
		}
		done, err := a.agent.Apply(ctx, args[0])
		if err != nil {
			jsonout.Print(map[string]any{"ok": false, "error": err.Error(), "applied": done})
			return 1
		}
		jsonout.OK(map[string]any{"applied": done})
	case "ask-discard":
		a.agent.Discard()
		jsonout.OK(nil)
	case "ask-clear":
		a.agent.Clear()
		jsonout.OK(nil)
	case "remember":
		if len(args) > 0 {
			a.last.Write(spotify.NormalizeTrackRef(args[0]))
		}
		jsonout.OK(nil)
	case "heal":
		res, err := a.healer.Heal(ctx, spotify.SigStopped)
		if err != nil {
			jsonout.Print(map[string]any{"ok": false, "result": res, "error": err.Error()})
			return 1
		}
		jsonout.OK(map[string]any{"result": res})
	default:
		fmt.Fprintln(os.Stderr, usage)
		jsonout.Err("unknown command")
		return 2
	}
	return 0
}

func (a *app) watch(ctx context.Context) int {
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, "journalctl", "--user", "-u", "spotifyd.service", "-f", "-n", "0", "-o", "cat")
		out, err := cmd.StdoutPipe()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Fprintln(os.Stderr, "watching spotifyd")
		_ = a.healer.Watch(ctx, out, 4*time.Second)
		_ = cmd.Wait()
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
	return 0
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	a := newApp()
	cmd, args := os.Args[1], os.Args[2:]
	if cmd == "watch" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		os.Exit(a.watch(ctx))
	}
	limit := 60 * time.Second
	if cmd == "ask" || cmd == "taste" { // up to three rounds with a local model that may have to load first
		limit = 170 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	os.Exit(a.run(ctx, cmd, args))
}
