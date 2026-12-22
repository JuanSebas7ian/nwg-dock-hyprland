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

## Rules every widget agent follows
1. The model never sees or writes ids/URIs/paths: it gets short codes for what is on screen (or what a search it asked for returned) and only those resolve.
2. Reversible things (play, queue, …) apply at once within the daily budget; changes to what you own (likes, lists, …) wait for a click and expire at 15 min.
3. What the request itself says wins over the model ("no reproduzcas" turns playback into an offer).
4. Hard caps in code, not in the prompt; every decision is audited; prose instead of JSON is shown and does nothing.

Widgets done: **Spotify** (`internal/spotify/agent.go`, `taste.go`; skills `spotify-dj` and `generos-y-recomendaciones`: genre families, your listening profile `omarchy-spotify taste` classified by the local model, 70/20/10 recommendations).
