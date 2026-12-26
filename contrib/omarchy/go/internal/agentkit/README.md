# agentkit: the agent of every widget

Each widget gets a chat field ("✦ Ask…"), a local model that **proposes** and widget code that **decides**.
Go for the backends (Rust stays for long-running services); no Python, no LangGraph: the loop is short
(ask → validate → apply, at most 3 rounds) and the human-in-the-loop is a pending-proposals list.

| Piece | What it does |
|---|---|
| `RunPi` | Runs the model through `pi -p` as a thinking box: no tools, extensions, MCP, skills, templates or context files; offline; its own agent dir with ONE provider (the local model, URL must be loopback); empty temp dir; minimal env (no tokens/keys/SSH agent); no session; 1 MB output cap; whole process group killed at the deadline. Thinking is switched off through the chat template. |
| `Call` | Same rules over plain HTTP (`"runner":"http"` in the config). Redirects away from loopback fail. |
| `Budget` | Per-day counters: questions (`maxAsksPerDay`, 200) and automatic changes (`maxAutoPerDay`, 60). |
| `Cap`, `Clean` | Action caps in code; text from outside is stripped of control characters and `<>` so it cannot close the data block. |
| `History`, `Audit` | Last 12 turns; one JSON line per decision in `~/.local/state/omarchy-agents/<widget>/actions.jsonl`. |
| `Brief` | The `<!-- agent-brief -->` block of `~/.agents/kb/Skills/<widget-skill>/SKILL.md` goes into the prompt. |

Config: `~/.config/omarchy-agents/config.json` (`model.{url,name,timeout,runner}`, `widgets.<name>.{maxAutoPerDay,maxAsksPerDay,autoLibraryWrites,off}`).

## Choosing the model (every widget has it)
- `ListModels` asks the local router what it serves now (loopback, loads nothing; embedding models are left out).
- `Pick(widget)`: the widget's own pin (`widgets.<name>.model`) → the shared `model.name` → `gemma4-12b` → any chat model.
  If what was asked for no longer exists (deleted, renamed) the agent **falls back and says so** (`modelNote`, shown in the panel); it never breaks.
- `SetWidgetModel(widget, name|"default")` validates the name against the server before writing the config (atomic, keeps every other key).
- Every widget backend exposes `models` and `model <name|default>`, and its panel a model chip next to the chat field.

## Rules every widget agent follows
1. The model never sees or writes ids/URIs/paths: it gets short codes for what is on screen (or what a search it asked for returned) and only those resolve.
2. Reversible things (play, queue, …) apply at once within the daily budget; changes to what you own (likes, lists, …) wait for a click and expire at 15 min.
3. What the request itself says wins over the model ("no reproduzcas" turns playback into an offer).
4. Hard caps in code, not in the prompt; every decision is audited; prose instead of JSON is shown and does nothing.

Widgets done: **Spotify** (`internal/spotify/agent.go`, `taste.go`; skills `spotify-dj`, `generos-y-recomendaciones`) and **Cloud** (`internal/cloud/agent.go`, `inventory.go`, `doctor.go`, `content.go`; skills `nube-archivos`, `nube-inventario-seguridad`, `nube-cuentas-diagnostico`, `nube-busqueda-respuestas`: search/list/refresh at once, offline copies and mounts only by click, no delete/move/upload/sign-in at all).

**Hardware** (`internal/hwagent`, CLI `omarchy-hw`; skill `hardware-firmware-seguridad`): answers spec questions, scans security
(findings are computed by code: CPU vulnerabilities, Secure Boot, encryption, firewall, ports, SSH, new USB devices, SMART,
overdue security updates, fwupd HSI), tracks and validates drivers/firmware/BIOS, and proposes updates. It can only run an
allowlist of **read-only** commands (`Allowed` in `env.go`; no sudo, shell, package install, service restart, `hwcheck baseline`);
the only things it can ever launch are `omarchy-drivers update` / `omarchy-drivers firmware` in a terminal, by click, after the
compatibility check, hardware validation, pending list, lock, rate limit (20 min) and budget (3/day) are checked again. Firmware is
proposed only if fwupd's remote is LVFS with trusted payload and metadata and it is not system firmware: **the BIOS is never
flashed from here**. Accepting a risk is a click and a critical finding can never be accepted. `omarchy-hw-watch.timer` (6 h) runs
`omarchy-hw autopilot --notify` every 2 h: the proactive part. It scans, tracks and validates without the model, and
fixes by itself only two small, reversible things that need no root: lowering a credentials file / `~/.ssh` that others can read
(old mode logged, `autopilot undo` restores it; never follows links or reads content) and restarting one failed user service
(not mounts/sign-ins/syncs/guards; once per 6 h per unit; `AllowedFix` is the whole command list). Everything else (driver or
firmware update, trusting a new USB device) is a one-click suggestion that expires in 24 h and is re-validated on click.
Budgets: 20 fixes and 4 restarts a day. `autopilot set fix off` makes it look only.

## Suggested questions per screen

Every widget screen with an Ask field offers 3-6 ready-made questions as chips (`✦ label`), the same idea as the study
widget's starters. They live in Go (`internal/<widget>/suggest.go`, type `agentkit.Set`), the panel asks
`omarchy-<widget> suggest --view <screen>` whenever the screen changes, and a click sends the full question through the
same agent and guardrails as typing it. `Set.Check` (run by each widget's tests) rejects missing screens, too few/many,
duplicates, long labels, questions that are not sentences, and any that push a change or a secret (delete, upload, share,
passwords, tokens). Add a screen to the panel = add its suggestions, or the tests (and `agents/smoke.sh`) fail.
Smoke test (real binaries, isolated state, stand-in for Pi): `contrib/omarchy/agents/smoke.sh [--live]`.

## Memory guard (`internal/memagent`, CLI `omarchy-mem`)

The agent of the Memory guard widget. `omarchy-memguard` (Rust) decides *when* to act on RAM and VRAM; the agent only
explains what it sees and proposes changes to the guard's own **settings**, which a click applies.

- **Read-only commands from a closed list** (`Allowed`): `omarchy-memguard status|ui|explain|smoke`, `ps` without command
  lines, `nvidia-smi` compute apps, `free -b`. No sudo, no shell, no kill, no `systemctl`, no cache dropping.
- **Changes** go through `omarchy-memguard set|add|remove|reset` only (`AllowedEdit`: key/list/name shapes checked), always as
  a proposal with Apply, validated again at click time against a fresh snapshot (a forged `pending.json` is refused).
- **Rules in code** (`CheckSet`): schema range, at most ×2 per proposal, level order kept (panic < crit < warn; VRAM likewise),
  `psiConfirm <= psiWarn`; `enabled -> 0` only if the user's own request asked to stop the guard.
- **Lists**: apps are referred to by code A1…A25 (never by free text); the desktop can't be made «ordinary», mounts/audio/the
  desktop/the AI stack are never made pausable; only names in the user's list can be removed from it.
- **Insights** are computed by code (`Insights`), shown on Overview, and carry a one-click change only when it passes the same
  checks (`omarchy-mem insight-apply <key>`).
- Budgets: questions per day (shared), 60 lookups, 20 changes; proposals expire after 15 minutes; audit in `actions.jsonl`.
- Skill: `~/.agents/kb/Skills/memoria-vram-guardian/`. Tests: `internal/memagent` (+ `agents/smoke.sh`, 21 Memory checks).

## Local AI (`internal/aiagent`, CLI `omarchy-ai`)

The agent of the Local AI widget (llama.cpp router, Ollama, Hugging Face). `omarchy-llm` does the work; the agent explains what is
installed, what fits the 12 GB GPU and proposes changes. Everything that changes something is a **click-only** proposal,
validated again against the live state when clicked.

- **Read-only commands from a closed list** (`Allowed`): `omarchy-llm status|config|hf-search|hf-files|ollama-search` (query and repo shapes
  checked) and the list of running download units. **Changes** (`AllowedAct`) are a closed set of verbs with strict argument patterns:
  `load`, `unload`, `set defaultModel|idleSeconds|maxLoaded|autoTune`, `set --model <id> ctx`, `backend`, `restart`, `hf-rm`, `ollama-rm`,
  `pull-hf`, `pull-ollama`. No ports, hosts, extra flags, `run`, `stop`, `sync`, no shell or sudo.
- **Rules in code**: idle 60-7200 s (never «never»), maxLoaded 1-2, ctx ≤ the model's native context, no load of a model that would run on
  the CPU, restart only with settings pending. Models are referred to by code (M1…), search results by R1…/O1… **from the same
  question** (or a repo/tag the user typed verbatim).
- **Downloads**: one quantization of a repository from the agent's own search, re-checked against the real file list at click time; ≤ 30 GB,
  must keep 10 GB free, one at a time, 3 a day; run as a transient `omarchy-llm-pull-*` user unit.
- **Deleting** only when the user's own words ask for it; never the default model, the model that runs the agent, or a loaded one;
  «Apply all» never includes a deletion.
- Insights (router down, pending restart with a one-click restart, default model missing, low disk, models that do not fit, downloads) are
  computed by code. Skill: `~/.agents/kb/Skills/modelos-locales-llm/`. Tests: `internal/aiagent` + 24 Local AI checks in `agents/smoke.sh`.

## Memory: check before loading, periodic look, spare integrated GPU

- **Local AI refuses a load that would saturate the machine** (`aiagent/mem.go`, `CheckMemory`, called from `CheckLoad` so it runs when the
  proposal is made and again at click time): reads `/proc/meminfo` and `/proc/pressure/memory` (no process). Refuses when the system already waits for
  memory (≥ 5 % full, 10 s), swap is ≥ 70 % full, the VRAM that can be freed (free + the loaded model) is short of weights + KV + 1 GB, or the
  RAM a partial model spills into would leave < 3 GB available (< 1.5 GB for a model that sits on the GPU).
- **`omarchy-mem watch [--notify]`** (timer `omarchy-mem-watch`, every 30 min): no model, changes nothing, closes nothing. Notifies about the guard down/off (24 h),
  memory pressure naming the heaviest *closable* apps (6 h) and the integrated-GPU hint (7 days). A dry run (no `--notify`) never consumes a notice.
- **`omarchy-mem igpu status|enable|disable`**: detects a spare integrated GPU (drives no monitor while an NVIDIA card does, ≤ 2 GB dedicated memory,
  has a `renderD*` node) and sends Chrome's graphics to it through `~/.config/chrome-flags.conf` (`--render-node-override=`), keeping other lines
  and a dated backup. It never restarts Chrome; it applies at its next start.


## Agents (`internal/agentsagent`, CLI `omarchy-agentsai`, plugin `juansebas7ian.agents`)

The plugin is a **clone** of Omarchy's own Agents panel (one bar icon; `omarchy plugin disable juansebas7ian.agents` brings the
original back; upstream panel improvements don't arrive on their own) with the assistant added under its header. It reads
the same usage records (`~/.local/state/omarchy/agents/usage/*.json`, written by `omarchy-agent-usage-*`) and adds an
assistant (`AssistantBox.qml`).

- The assistant explains limits, **pace** (used vs. elapsed time of the window), usage, and which agent to use now. Local
  agents (`local`, `pi`, `opencode`) have no quota: their meters are resources and never raise a limit warning.
- **Only two things can change, both closed lists:** `omarchy-default-agent --select <agent>` (a click; the agent must be
  ready, with room < 95 %, not already the default, and **installed**: `--installed` is checked first because `--select`
  would otherwise open an installer terminal) and `omarchy-agent-usage-update` (re-reads the records: runs on its own, at
  most every 2 min and 12 times a day). Read-only: `omarchy-default-agent --installed <agent>`.
- It never signs in, switches or removes accounts, installs or edits anything (`omarchy agent account …` stays manual).
  Records of agents never set up nor used are summarised in one line for the model (`Dormant`).
- Insights are computed by code (`rules.go`): full/near-full meters, pace ahead, sign-in needed (only if used before), stale
  limits, no default agent, default agent full (with a safe alternative), data older than 3 h. Proposals reference `A1…`
  codes; forged `pending.json` entries are rejected because every click revalidates against the live records.
- Skill: `~/.agents/kb/Skills/agentes-uso-limites/` (its `agent-brief` block goes into the prompt).
- Tests: `go test ./internal/agentsagent` (closed lists with injection cases, parsing of hostile/oversized files, pace,
  every insight and boundary, `CheckDefault`, ask/refresh rounds, hold phrases, forged pending, budgets) + 58 mutations,
  and `agents/smoke.sh` (the real binary against an isolated HOME with stand-ins for Pi and the two Omarchy commands).

## VPN (`internal/vpnagent`, CLI `omarchy-vpnai`, in the `juansebas7ian.vpn` panel)

Assistant under the header of every VPN screen (home, locations, details, accounts). It reads the live state through the
`vpn` package (the same JSON the panel shows) and explains where the traffic goes, leaks and which location fits.

- **Only three changes, all behind a click and revalidated against the live state:** `connect{L#}`, `disconnect`,
  `leaktest` (it contacts bash.ws, so it never runs by itself and only with the VPN up). Budgets per day: 20 connects,
  20 disconnects, 5 leak tests. Only one location per proposal set. A forged `pending.json` is refused: the location must
  be in the current list for its provider and `CheckConnect` passes again (Surfshark must be set up, not already there).
- **It starts no process** (`Env` is a set of functions, no «run a command»), never imports/deletes profiles, never touches
  keys, passwords or accounts (Accounts screen / provider website stay manual).
- The model sees countries, cities, loads and `L#` codes; **never an IP address, host or uuid**. Names are cleaned so they
  cannot close the `<datos>` fence.
- Insights by code (`rules.go`): IPv6 leak, an official app open at the same time (two kill switches), server load ≥ 80 %
  with a lighter server of the same country (≥ 15 points) as a one-click switch, no public IP while connected, key not
  verified, nothing set up, and a one-click reconnect to the last location when disconnected.
- Skill: `~/.agents/kb/Skills/vpn-privacidad/`. Tests: `go test ./internal/vpnagent` + 44 mutations + `agents/smoke.sh`.

## iPhone (`internal/iphoneagent`, CLI `omarchy-iphoneai`, in the `juansebas7ian.iphone` panel)

Assistant under the tabs of the iPhone panel (overview, photos, free up space, space, files, backup, mirror, connect). It
reads the live state through the `iphone` package and explains backups (local and Google Drive), pending photos, free
space, what is safe to free and AirPlay.

- **It can never delete anything.** There is no action to delete photos on the device, delete backups, free space over PTP,
  encrypt backups (needs a password), pair/unpair, move folders or rename things. For "free space" it explains the manual
  ways and offers only the read-only `safe` check.
- Closed list of changes, all by click and revalidated against a fresh state: `import`, `backup`, `drive`, `safe`,
  `airplay_on|off`, `set_auto_import`, `set_auto_backup` (0–30). A job needs a connected, trusted, awake device with no other
  job running; a backup is refused under 15 % battery unless charging; the Drive upload needs a good local backup.
  Daily budgets: 6 imports, 3 backups, 3 uploads, 6 checks, 10 AirPlay and 10 settings changes. One job per answer.
- The model sees device codes D1… and sizes/dates only: never a UDID, device name, chat name or file name (WhatsApp chats
  are reduced to anonymous sizes).
- Insights by code: untrusted/asleep device, backup older than 14 days or never, failed backup/upload, unencrypted
  backups, new photos waiting, Drive behind the local backup, low space (< 10 %), copies that do not match (crit), heavy
  WhatsApp, automatic backup off.
- Skill: `~/.agents/kb/Skills/iphone-respaldos-fotos/`. Tests: `go test ./internal/iphoneagent` + mutations + `agents/smoke.sh`.

## Calendar (`internal/calagent`, CLI `omarchy-calai`, in the `juansebas7ian.clock` panel)

Assistant above the calendar of the clock panel (month, agenda, new event, event). It reads the cached Google Calendar
(no network) and explains the agenda, finds free time (computed by code, 09:00–18:00, gaps of 30 min or more) and spots clashes.

- Two proposals only, both by click and revalidated against the live calendar: `add_event` (one event, editable calendar,
  one day, 5 min–12 h, not in the past, ≤ 365 days ahead, no guests, no description/place/link, no duplicates; a clash is
  noted in the label but not blocked) and `sync`. Daily budgets: 12 events, 12 refreshes; at most 2 events per answer.
- **No delete, move, edit, invite, share or sign-in exists.** The form it sends has no attendees or description fields.
- The model sees titles and times (cleaned, fenced as `<datos>`) and calendar codes `C1…`: never descriptions, places,
  links, guests, account or calendar names.
- Insights by code: not connected, never/over an hour since the last sync (one-click refresh), clashes, next event within
  the hour, heavy day (6+ timed events or more than 8 h), no writable calendar.
- Skill: `~/.agents/kb/Skills/calendario-agenda/`. Tests: `go test ./internal/calagent` + mutations + `agents/smoke.sh`.

## Game mode (`internal/gameagent`, CLI `omarchy-gameai`, in the `juansebas7ian.game` panel)

Assistant with two screens (Mode, Statistics). It explains whether game mode works (what is paused, what still eats the
machine while you play) and keeps the statistics of the games used. **The numbers are measured by code**: while the mode
is on, `omarchy-gameai watch` (started by `omarchy-game` as the transient unit `omarchy-game-watch`, one instance by lock
file, exits by itself) samples every 10 s (CPU pressure and busy, RAM/swap, GPU use/VRAM/temperature, CPU temperature,
upload, the games GameMode is optimizing, named from `steamapps/common/<dir>` or the `.exe`) and saves a session
(`sessions.jsonl`, ≥ 1 min, newest 300; a dead watcher's `current.json` is recovered at the next start). Verdicts per
session by code (`good|warn|bad|short`, limits in `stats.go`); per-game totals and the 1 % lows from MangoHud logs.

- Three proposals only, by click and revalidated against the live state: `game_on`, `game_off`, `thaw` (background jobs
  left frozen with the mode off; only units game mode itself freezes). Daily budgets 20/20/10.
- **No kill, no config edits, no touching games/Steam/Proton, no deleting statistics.** The model sees names of games and
  programs and numbers: no paths, command lines or pids.
- Insights by code: frozen jobs left behind (crit), mode on with no game (30 min auto / 2 h manual), a game running
  without the mode (offer to switch on), gamemode.ini hooks missing, CPU pressure ≥ 25/50 %, upload ≥ 500 KB/s, low RAM/swap,
  low VRAM, GPU ≥ 83/90 °C, CPU ≥ 88/95 °C, nothing to pause, last session bad (24 h).
- Skill: `~/.agents/kb/Skills/modo-juego/`. Tests: `go test ./internal/gameagent` + mutations + `agents/smoke.sh`.
