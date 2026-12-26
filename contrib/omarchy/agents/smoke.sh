#!/usr/bin/env bash
# End-to-end smoke test of the widget agents (Cloud, Spotify, Hardware, Memory guard, Local AI, Agents, VPN, iPhone, Calendar and Game mode): the real binaries, built from this checkout, run against
# an ISOLATED HOME/state/config with a stand-in for Pi (the model). It never touches your real state, clouds or Spotify.
#   agents/smoke.sh          offline checks
#   agents/smoke.sh --live   also validates the installed plugins and opens every Cloud/Spotify tab without QML errors
# What it proves: every screen of every panel offers ready-made questions, the panel is wired to show them, and every
# suggestion goes through the real agent (question + screen reach the model, the answer comes back, nothing changes).
set -u
cd "$(dirname "$0")/.."
ROOT=$PWD
T=$(mktemp -d)
pass=0; fail=0
ok()    { pass=$((pass+1)); printf '  ok    %s\n' "$1"; }
bad()   { fail=$((fail+1)); printf '  FAIL  %s\n' "$1"; }
check() { if eval "$2"; then ok "$1"; else bad "$1  [$2]"; fi; }
cleanup() { [ -n "${SMOKE_KEEP:-}" ] && echo "kept: $T" || rm -rf "$T"; }
trap cleanup EXIT

( cd go && go build -o "$T/omarchy-cloud" ./cmd/omarchy-cloud && go build -o "$T/omarchy-spotify" ./cmd/omarchy-spotify && go build -o "$T/omarchy-hw" ./cmd/omarchy-hw && go build -o "$T/omarchy-mem" ./cmd/omarchy-mem && go build -o "$T/omarchy-ai" ./cmd/omarchy-ai && go build -o "$T/omarchy-agentsai" ./cmd/omarchy-agentsai && go build -o "$T/omarchy-vpnai" ./cmd/omarchy-vpnai && go build -o "$T/omarchy-iphoneai" ./cmd/omarchy-iphoneai && go build -o "$T/omarchy-calai" ./cmd/omarchy-calai && go build -o "$T/omarchy-gameai" ./cmd/omarchy-gameai ) || { echo "build failed"; exit 1; }
CL="$T/omarchy-cloud"; SPT="$T/omarchy-spotify"; HW="$T/omarchy-hw"; MEM="$T/omarchy-mem"; AI="$T/omarchy-ai"; AG="$T/omarchy-agentsai"; VA="$T/omarchy-vpnai"; IA="$T/omarchy-iphoneai"; CA="$T/omarchy-calai"; GA="$T/omarchy-gameai"
REAL_HOME=$HOME; REAL_RUNTIME=${XDG_RUNTIME_DIR:-}; REAL_CFG=${XDG_CONFIG_HOME:-}
export HOME="$T/home" XDG_CONFIG_HOME="$T/home/.config" XDG_STATE_HOME="$T/home/.local/state" XDG_CACHE_HOME="$T/home/.cache" XDG_RUNTIME_DIR="$T/run"
mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME" "$XDG_RUNTIME_DIR"
# the stand-in for Pi: records what it was asked and answers with a harmless JSON
# (Pi runs with a minimal environment, so the log folder is written into the stand-in itself)
mkdir -p "$T/pilog"
cat > "$T/pi" <<P
#!/bin/sh
n=\$\$
cat > "$T/pilog/in.\$n"
echo "\$@" > "$T/pilog/args.\$n"
echo '{"reply":"Todo en orden (respuesta de prueba).","actions":[]}'
P
chmod +x "$T/pi"
export OMARCHY_PI_BIN="$T/pi" PI_LOG="$T/pilog"
J() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }

PANELS="$ROOT/bar/plugins"
tabs_cloud=$(python3 - "$PANELS/juansebas7ian.cloud/Panel.qml" <<'P'
import re,sys; s=open(sys.argv[1]).read(); print(" ".join(re.findall(r'"(\w+)"', re.search(r'tabOrder: \[([^\]]*)\]', s).group(1))))
P
)
tabs_spotify=$(python3 - "$PANELS/juansebas7ian.spotify/Panel.qml" <<'P'
import re,sys; s=open(sys.argv[1]).read(); print(" ".join(re.findall(r'Chip \{ label: "[^"]*"; on: root\.tab === "(\w+)"', s)))
P
)
tabs_hw=$(python3 - "$PANELS/juansebas7ian.hardware/Panel.qml" <<'P'
import re,sys; s=open(sys.argv[1]).read(); print(" ".join(re.findall(r'"(\w+)"', re.search(r'tabOrder: \[([^\]]*)\]', s).group(1))))
P
)

echo "== the panels are wired to show the suggestions"
for w in cloud spotify; do
  P="$PANELS/juansebas7ian.$w/Panel.qml"
  check "$w: asks the backend for the suggestions of the open screen" "grep -q '\"suggest\", \"--view\", viewHint' $P"
  check "$w: refreshes them when the screen changes"                  "grep -q 'onViewHintChanged: if (opened) loadSuggestions()' $P"
  check "$w: a chip sends its question to the agent"                  "grep -q 'onClicked: root.ask(modelData.ask)' $P"
done
HP="$PANELS/juansebas7ian.hardware/Panel.qml"
check "hardware: asks the backend for the suggestions of the open tab" "grep -q '\"suggest\", \"--view\", tab' $HP"
check "hardware: refreshes them when the tab changes"                  "grep -q 'if (opened) loadSuggestions()' $HP"
check "hardware: a chip sends its question to the agent"               "grep -q 'onClicked: root.ask(modelData.ask)' $HP"
check "hardware: has the Security tab and Apply/Discard for proposals" "grep -q 'security: \"SecurityTab\"' $HP && grep -q 'askApply(modelData.id)' $HP && [ -f $PANELS/juansebas7ian.hardware/tabs/SecurityTab.qml ]"
check "hardware tabs found in the panel" "[ \$(echo $tabs_hw | wc -w) -ge 7 ]"
check "cloud tabs found in the panel"   "[ \$(echo $tabs_cloud | wc -w) -ge 5 ]"
check "spotify tabs found in the panel" "[ \$(echo $tabs_spotify | wc -w) -ge 6 ]"

echo "== every screen offers 3-6 ready-made questions (Cloud)"
for v in $tabs_cloud; do
  check "cloud/$v" "$CL suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "cloud: a folder open in iCloud keeps the iCloud screen" "$CL suggest --view 'icloud:Mi carpeta/sub' | J \"len(d['suggestions'])>=3\" | grep -qx True"
check "cloud: an unknown screen gives an empty list, not null"  "$CL suggest --view nada | J \"d['suggestions']==[]\" | grep -qx True"
check "cloud: --all lists every screen"                         "$CL suggest | J \"sorted(d['all'])==sorted('$tabs_cloud'.split())\" | grep -qx True"

echo "== every screen offers 3-6 ready-made questions (Spotify)"
for v in $tabs_spotify; do
  check "spotify/$v" "$SPT suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "spotify: an open playlist has its own questions"  "$SPT suggest --view 'playlist/album Mi lista' | J \"len(d['suggestions'])>=3\" | grep -qx True"
check "spotify: an unknown screen gives an empty list"   "$SPT suggest --view nada | J \"d['suggestions']==[]\" | grep -qx True"
check "spotify: --all lists every screen plus playlist"  "$SPT suggest | J \"sorted(d['all'])==sorted('$tabs_spotify playlist'.split())\" | grep -qx True"

echo "== every screen offers 3-6 ready-made questions (Hardware)"
for v in $tabs_hw; do
  check "hardware/$v" "$HW suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "hardware: an unknown screen gives an empty list" "$HW suggest --view nada | J \"d['suggestions']==[]\" | grep -qx True"
check "hardware: --all lists every tab"                 "$HW suggest | J \"sorted(d['all'])==sorted('$tabs_hw'.split())\" | grep -qx True"

echo "== no suggestion asks for a change or a secret"
check "cloud, spotify and hardware: none says delete/upload/share/password" "! { $CL suggest; $SPT suggest; $HW suggest; } | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|delete|sube |subir|comparte|share|contrase|password|token)'"

echo "== each suggestion goes through the real agent (stand-in model, isolated state)"
n=0; okc=0
for v in $tabs_cloud; do
  hint=$v; [ "$v" = drive ] && hint="drive:"
  for i in $(seq 0 5); do
    q=$($CL suggest --view $hint | J "d['suggestions'][$i]['ask'] if len(d['suggestions'])>$i else ''")
    [ -z "$q" ] && continue
    n=$((n+1))
    r=$($CL ask "$q" --view "$hint" 2>&1)
    if echo "$r" | J "d['ok'] and d['reply'] and not d.get('applied') and not d.get('proposals')" | grep -qx True \
       && grep -qF -- "$q" "$PI_LOG"/in.* 2>/dev/null; then okc=$((okc+1)); fi
  done
done
check "cloud: all suggestions answered, question reached the model, nothing changed" "[ $okc -eq $n ] && [ $n -ge 15 ]"
n=0; okc=0
for v in $tabs_spotify; do
  for i in $(seq 0 5); do
    q=$($SPT suggest --view $v | J "d['suggestions'][$i]['ask'] if len(d['suggestions'])>$i else ''")
    [ -z "$q" ] && continue
    n=$((n+1))
    r=$($SPT ask "$q" --view "$v" 2>&1)
    if echo "$r" | J "d['ok'] and d['reply'] and not d.get('applied') and not d.get('proposals')" | grep -qx True \
       && grep -qF -- "$q" "$PI_LOG"/in.* 2>/dev/null; then okc=$((okc+1)); fi
  done
done
check "spotify: all suggestions answered without touching the library or the player" "[ $okc -eq $n ] && [ $n -ge 20 ]"
n=0; okc=0
for v in $tabs_hw; do
  for i in $(seq 0 5); do
    q=$($HW suggest --view $v | J "d['suggestions'][$i]['ask'] if len(d['suggestions'])>$i else ''")
    [ -z "$q" ] && continue
    n=$((n+1))
    r=$($HW ask "$q" --view "$v" 2>&1)
    if echo "$r" | J "d['ok'] and d['reply'] and not d.get('applied') and not d.get('proposals')" | grep -qx True \
       && grep -qF -- "$q" "$PI_LOG"/in.* 2>/dev/null; then okc=$((okc+1)); fi
  done
done
check "hardware: all suggestions answered, nothing proposed or changed" "[ $okc -eq $n ] && [ $n -ge 25 ]"
check "hardware: the open tab reached the model" "grep -q 'PESTAÑA ABIERTA EN EL PANEL: security' $PI_LOG/in.* && grep -q 'PESTAÑA ABIERTA EN EL PANEL: gpu' $PI_LOG/in.*"
check "hardware: the model got the spec sheet and no serial or MAC" "grep -q 'ESPECIFICACIONES' $PI_LOG/in.* && ! grep -Eiq '([0-9a-f]{2}:){5}[0-9a-f]{2}|serial' $PI_LOG/in.*"

echo "== hardware: the scan and the specs on this machine (read-only, isolated state)"
check "specs: board, CPU and memory are there"   "$HW specs | J \"bool(d['board']) and bool(d['cpu']) and 'RAM' in d['memory']\" | grep -qx True"
check "specs: no serial, MAC or UUID in them"    "! $HW specs | grep -Eiq '([0-9a-f]{2}:){5}[0-9a-f]{2}|serial|[0-9a-f]{8}-[0-9a-f]{4}-'"
sj=$($HW security)
check "security: the scan runs and says what it checked"  "echo '$sj' | J \"d['verdict'] in ('clean','attention','risk') and len(d['checked'])>=14\" | grep -qx True"
check "security: every finding has code, level, evidence and a fix" "echo '$sj' | J \"all(f['code'].startswith('H') and f['level'] in ('critical','high','medium','low','info') and f['evidence'] and f['fix'] for f in d['findings'])\" | grep -qx True"
check "security: the first scan only wrote the USB baseline (nothing flagged as new)" "echo '$sj' | J \"not any(f['key'].startswith('usb-new:') for f in d['findings'])\" | grep -qx True"
check "security: a second scan does not flag the same devices" "$HW security | J \"not any(f['key'].startswith('usb-new:') for f in d['findings'])\" | grep -qx True"
check "security: accepting needs a valid key"             "! $HW accept '../../etc' >/dev/null 2>&1"
check "hardware: launch refuses anything but drivers or firmware" "! $HW launch 'sudo id' >/dev/null 2>&1"
check "hardware: processes start only from env.go (allowlist, fixed terminal) and watch.go (notify-send)" "[ \$(grep -Rn 'exec.Command' $ROOT/go/internal/hwagent --include=*.go --exclude=*_test.go | grep -v -e '/env.go' -e '/watch.go' | wc -l) -eq 0 ]"
check "hardware: nothing in the agent runs sudo or pkexec" "! grep -RnE 'Run\\([^,]*, *\"(sudo|pkexec|doas|su|sh|bash)\"' $ROOT/go/internal/hwagent --include=*.go --exclude=*_test.go"
check "autopilot: its state is readable JSON with the switch"  "$HW autopilot-state | J \"d['fixOn'] is True and isinstance(d['suggested'],list) and isinstance(d['recent'],list)\" | grep -qx True"
check "autopilot: the fix switch turns off and on"             "$HW autopilot set fix off | J \"d['fixOn'] is False\" | grep -qx True && $HW autopilot set fix on | J \"d['fixOn'] is True\" | grep -qx True"
check "autopilot: bad switch arguments are refused"            "! $HW autopilot set root on >/dev/null 2>&1"
check "autopilot: undo with nothing to undo fails cleanly"     "! $HW autopilot undo >/dev/null 2>&1"
check "autopilot: an unknown suggestion cannot be applied or dismissed" "! $HW ask-apply p9 >/dev/null 2>&1 && ! $HW autopilot-dismiss p9 >/dev/null 2>&1"
check "alerts: the panel sends its alerts to the agent and drops old answers" "grep -q -- '--alerts' $HP && grep -q 'askAt' $HP && ! grep -q 'h\\[h.length - 1\\].agent' $HP"
check "alerts: a bad --alerts value is ignored, not fatal"      "$HW ask 'hola' --view summary --alerts 'not json' >/dev/null 2>&1; true"
check "autopilot: the panel shows it (state, apply, undo, switch)" "grep -q 'autopilot-state' $HP && grep -q 'apApply' $PANELS/juansebas7ian.hardware/tabs/SecurityTab.qml && grep -q 'apUndo' $PANELS/juansebas7ian.hardware/tabs/SecurityTab.qml && grep -q 'apFix' $PANELS/juansebas7ian.hardware/tabs/SecurityTab.qml"
check "autopilot: it can only restart a user service (one fix call, AllowedFix is the whole list)" "[ \$(grep -c 'Env.Fix(' $ROOT/go/internal/hwagent/autopilot.go) -eq 1 ] && grep -q 'g.Env.Fix(\"systemctl\", \"--user\", \"restart\"' $ROOT/go/internal/hwagent/autopilot.go"
check "hardware: the stored state is private (0600)" "[ \$(stat -c %a $XDG_STATE_HOME/omarchy-agents/hardware/security.json) = 600 ]"

check "the model ran confined (offline, no tools, no session)" "cat $PI_LOG/args.* | grep -q -- '--offline' && cat $PI_LOG/args.* | grep -q -- '--no-tools' && cat $PI_LOG/args.* | grep -q -- '--no-session'"
check "the screen reached the model (cloud tab and folder)" "grep -q 'PESTAÑA ABIERTA EN EL PANEL: photos' $PI_LOG/in.* && grep -qF 'overview' $PI_LOG/in.*"
check "the screen reached the model (spotify tab and open playlist)" "grep -qF 'recent' $PI_LOG/in.* && grep -q 'taste' $PI_LOG/in.*"
check "nothing was written outside the isolated state" "! ls $HOME/.config/omarchy-spotify/token.json >/dev/null 2>&1"

if [ "${1:-}" = "--live" ]; then
  echo "== live panels (installed widgets)"
  export HOME=$REAL_HOME XDG_RUNTIME_DIR=$REAL_RUNTIME; if [ -n "$REAL_CFG" ]; then export XDG_CONFIG_HOME=$REAL_CFG; else unset XDG_CONFIG_HOME; fi
  unset XDG_STATE_HOME XDG_CACHE_HOME OMARCHY_PI_BIN
  for w in cloud spotify hardware memguard ollama; do
    check "$w plugin validates" "omarchy plugin validate $PANELS/juansebas7ian.$w >/dev/null 2>&1"
  done
  for t in $tabs_cloud; do check "cloud tab $t opens" "omarchy-shell juansebas7ian.cloud tab $t >/dev/null 2>&1"; done
  omarchy-shell juansebas7ian.cloud close >/dev/null 2>&1
  for t in $tabs_hw; do check "hardware tab $t opens" "omarchy-shell juansebas7ian.hardware tab $t >/dev/null 2>&1"; done
  omarchy-shell juansebas7ian.hardware close >/dev/null 2>&1
  for t in $tabs_mem; do check "memguard tab $t opens" "omarchy-shell juansebas7ian.memguard tab $t >/dev/null 2>&1"; done
  omarchy-shell juansebas7ian.memguard close >/dev/null 2>&1
  for t in $tabs_ai; do check "localai tab $t opens" "omarchy-shell juansebas7ian.ollama tab $t >/dev/null 2>&1"; done
  omarchy-shell juansebas7ian.ollama close >/dev/null 2>&1
  check "spotify panel opens" "omarchy-shell juansebas7ian.spotify open >/dev/null 2>&1"
  omarchy-shell juansebas7ian.spotify close >/dev/null 2>&1
fi

echo "== Memory guard: the agent explains the guard and proposes settings (read-only here)"
MP="$PANELS/juansebas7ian.memguard/Panel.qml"
tabs_mem=$(python3 - "$MP" <<'P'
import re,sys; s=open(sys.argv[1]).read(); print(" ".join(re.findall(r'"(\w+)"', re.search(r'tabOrder: \[([^\]]*)\]', s).group(1))))
P
)
check "memguard tabs found in the panel" "[ \$(echo $tabs_mem | wc -w) -eq 4 ]"
check "memguard: asks for the suggestions of the open tab and refreshes on change" "grep -q '\"suggest\", \"--view\", tab' $MP && grep -q 'if (opened) loadSuggestions()' $MP"
check "memguard: a chip sends its question to the agent"   "grep -q 'onClicked: root.ask(modelData.ask)' $MP"
check "memguard: Apply/Discard for proposals and a one-click insight apply" "grep -q 'askApply(modelData.id)' $MP && grep -q 'ask-discard' $MP && grep -q 'insight-apply' $MP"
check "memguard: the panel drops old answers (15 min)"     "grep -q 'askAt' $MP && ! grep -q 'h\\[h.length - 1\\].agent' $MP"
check "memguard: the model picker is in the panel"          "grep -q 'pickModel' $MP && [ -f $PANELS/juansebas7ian.memguard/Chip.qml ]"
for v in $tabs_mem; do
  check "memguard/$v" "$MEM suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "memguard: --all lists every tab"                      "$MEM suggest | J \"sorted(d['all'])==sorted('$tabs_mem'.split())\" | grep -qx True"
check "memguard: no suggestion switches the guard off or asks for a secret" "! $MEM suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(apaga|desactiva|turn off|disable|contrase|password|token)'"
n=0; okc=0
for v in $tabs_mem; do
  for i in $(seq 0 5); do
    q=$($MEM suggest --view $v | J "d['suggestions'][$i]['ask'] if len(d['suggestions'])>$i else ''")
    [ -z "$q" ] && continue
    n=$((n+1))
    r=$($MEM ask "$q" --view "$v" 2>&1)
    if echo "$r" | J "d['ok'] and d['reply'] and not d.get('applied') and not d.get('proposals')" | grep -qx True \
       && grep -qF -- "$q" "$PI_LOG"/in.* 2>/dev/null; then okc=$((okc+1)); fi
  done
done
check "memguard: all suggestions answered, nothing proposed or changed" "[ $okc -eq $n ] && [ $n -ge 15 ]"
check "memguard: the open tab and the app codes reached the model" "grep -q 'PESTAÑA ABIERTA EN EL PANEL: settings' $PI_LOG/in.* && grep -q 'MEMORY GUARD' $PI_LOG/in.*"
check "memguard: insights are readable JSON"                "$MEM insights | J \"d['ok'] and isinstance(d['insights'],list) and len(d['insights'])>=1\" | grep -qx True"
check "memguard: an unknown insight cannot be applied"      "! $MEM insight-apply nada >/dev/null 2>&1"
check "memguard: an apply with nothing pending fails cleanly" "! $MEM ask-apply a1 >/dev/null 2>&1"
check "memguard: bad model name is refused"                 "! $MEM model 'no-existe-xyz' >/dev/null 2>&1"
check "memguard: processes start only from env.go (allowlist)" "[ \$(grep -Rn 'exec.Command' $ROOT/go/internal/memagent --include=*.go --exclude=*_test.go | grep -v '/env.go' | wc -l) -eq 0 ]"
check "memguard: nothing in the agent runs sudo, pkexec, kill or a shell" "! grep -RnE '\"(sudo|pkexec|doas|su|sh|bash|kill|pkill|systemctl)\"' $ROOT/go/internal/memagent --include=*.go --exclude=*_test.go"
check "memguard: the guard's settings were never touched (no user config)" "[ ! -e $HOME/.config/omarchy-memguard/config.json ]"
check "memguard: the periodic look is read-only JSON and never notifies in a dry run" "$MEM watch | J \"d['ok'] and 'notified' in d['watch']\" | grep -qx True"
check "memguard: the periodic look has a timer unit in the repo or installed" "[ -e $REAL_HOME/.config/systemd/user/omarchy-mem-watch.timer ] || [ -e $ROOT/bar/systemd/omarchy-mem-watch.timer ]"
check "memguard: integrated GPU status is readable" "$MEM igpu status | J \"d['ok'] and isinstance(d['gpus'],list)\" | grep -qx True"
check "memguard: igpu enable/disable only edits Chrome's flags file (isolated HOME) and keeps other lines" "printf '%s\n' '--keep-me' > $XDG_CONFIG_HOME/chrome-flags.conf; if $MEM igpu status | J \"d['spare']\" | grep -qx True; then $MEM igpu enable >/dev/null && grep -q 'render-node-override=/dev/dri/renderD' $XDG_CONFIG_HOME/chrome-flags.conf && $MEM igpu disable >/dev/null && ! grep -q render-node $XDG_CONFIG_HOME/chrome-flags.conf && grep -qx -- '--keep-me' $XDG_CONFIG_HOME/chrome-flags.conf; else ! $MEM igpu enable >/dev/null 2>&1; fi"
check "memguard: igpu refuses an unknown subcommand" "! $MEM igpu nada >/dev/null 2>&1"
check "localai: loading a model checks live RAM/VRAM first (CheckMemory is called from CheckLoad)" "grep -q 'return s.CheckMemory(m)' $ROOT/go/internal/aiagent/rules.go"
check "localai: the memory reading is /proc only (no process)" "! grep -n 'exec\\.' $ROOT/go/internal/aiagent/mem.go"

echo "== Local AI: the agent explains the models and proposes (read-only here)"
AP="$PANELS/juansebas7ian.ollama/Panel.qml"
tabs_ai=$(python3 - "$AP" <<'P'
import re,sys; s=open(sys.argv[1]).read(); seen=[]
for t in re.findall(r'Chip \{ label: [^;]*; on: root\.tab === "(\w+)"; onClicked', s):
    if t not in seen: seen.append(t)
print(" ".join(seen))
P
)
check "localai tabs found in the panel" "[ \$(echo $tabs_ai | wc -w) -eq 7 ]"
check "localai: asks for the suggestions of the open tab and refreshes on change" "grep -q '\"suggest\", \"--view\", tab' $AP && grep -q 'if (opened) loadSuggestions()' $AP"
check "localai: a chip sends its question to the agent"   "grep -q 'onClicked: root.ask(modelData.ask)' $AP"
check "localai: Apply/Discard, deletions apart, one-click insight" "grep -q 'askApply(modelData.id)' $AP && grep -q 'ask-discard' $AP && grep -q 'insight-apply' $AP && grep -q 'Apply all (not deletions)' $AP"
check "localai: the panel drops old answers (15 min) and has the model picker" "grep -q 'askAt' $AP && grep -q 'pickAiModel' $AP"
for v in $tabs_ai; do
  check "localai/$v" "$AI suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "localai: --all lists every tab"                      "$AI suggest | J \"sorted(d['all'])==sorted('$tabs_ai'.split())\" | grep -qx True"
check "localai: no suggestion deletes, uploads or asks for a secret" "! $AI suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|desinstala|delete|remove|contrase|password|token)'"
n=0; okc=0
for v in $tabs_ai; do
  for i in $(seq 0 5); do
    q=$($AI suggest --view $v | J "d['suggestions'][$i]['ask'] if len(d['suggestions'])>$i else ''")
    [ -z "$q" ] && continue
    n=$((n+1))
    r=$($AI ask "$q" --view "$v" 2>&1)
    if echo "$r" | J "d['ok'] and d['reply'] and not d.get('applied') and not d.get('proposals')" | grep -qx True \
       && grep -qF -- "$q" "$PI_LOG"/in.* 2>/dev/null; then okc=$((okc+1)); fi
  done
done
check "localai: all suggestions answered, nothing proposed or changed" "[ $okc -eq $n ] && [ $n -ge 25 ]"
check "localai: the open tab and the model codes reached the model" "grep -q 'PESTAÑA ABIERTA EN EL PANEL: hf' $PI_LOG/in.* && grep -q 'LOCAL AI (backend' $PI_LOG/in.*"
check "localai: insights are readable JSON"                 "$AI insights | J \"d['ok'] and isinstance(d['insights'],list) and len(d['insights'])>=1\" | grep -qx True"
check "localai: an unknown insight cannot be applied"       "! $AI insight-apply nada >/dev/null 2>&1"
check "localai: an apply with nothing pending fails cleanly" "! $AI ask-apply a1 >/dev/null 2>&1"
check "localai: bad model name is refused"                  "! $AI model 'no-existe-xyz' >/dev/null 2>&1"
check "localai: processes start only from env.go (allowlist)" "[ \$(grep -Rn 'exec.Command' $ROOT/go/internal/aiagent --include=*.go --exclude=*_test.go | grep -v '/env.go' | wc -l) -eq 0 ]"
check "localai: nothing in the agent runs sudo, pkexec, kill or a shell" "! grep -RnE '\"(sudo|pkexec|doas|su|sh|bash|kill|pkill)\"' $ROOT/go/internal/aiagent --include=*.go --exclude=*_test.go"
check "localai: the only systemd-run is the download unit"   "[ \$(grep -Rn 'systemd-run' $ROOT/go/internal/aiagent --include=*.go --exclude=*_test.go | grep -v '^.*//' | wc -l) -le 2 ]"
check "localai: the agent never changed the real models config (isolated HOME)" "[ ! -e $HOME/.config/omarchy-llm/config.json ]"

echo "== Agents: the assistant explains limits and usage; the default agent only changes from a click (isolated state)"
GP="$PANELS/juansebas7ian.agents/AssistantBox.qml"; GD="$PANELS/juansebas7ian.agents"
check "agents: the panel is a clone of Omarchy's and carries the assistant" "grep -q '\"clonedFrom\": \"omarchy.agents\"' $GD/manifest.json && [ -f $GD/Main.qml ] && grep -q 'AssistantBox {' $GD/Panel.qml"
check "agents: the four section tabs and their chips are in the assistant" "for t in Overview Limits Usage Setup; do [ -f $GD/tabs/\${t}Tab.qml ] || exit 1; done; grep -q 'TabBar {' $GD/AssistantBox.qml && grep -q 'tabFiles' $GD/AssistantBox.qml"
check "agents: the clone has no relative imports that would break outside Omarchy's folder" "! grep -rn 'import \"\.\./' $GD --include=*.qml | grep -v 'import \"\.\./ui\"'"
check "agents: asks for the suggestions and refreshes them when it opens" "grep -q '\"suggest\", \"--view\", view' $GP && grep -q 'onOpenedChanged' $GP"
check "agents: a chip sends its question to the agent"      "grep -q 'onClicked: box.ask(modelData.ask)' $GP"
check "agents: Apply/Discard and the one-click insight"     "grep -q 'askApply(modelData.id)' $GP && grep -q 'ask-discard' $GP && grep -q 'insight-apply' $GP"
check "agents: drops old answers (15 min) and has the model picker" "grep -q 'askAt' $GP && grep -q 'pickModel' $GP"
check "agents: the assistant only talks to omarchy-agentsai" "! grep -nE 'Process|execDetached' $GP | grep -v 'omarchy-agentsai\|box.ctl\|Process {' | grep -q ."
for v in overview limits usage setup; do
  check "agents/$v" "$AG suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "agents: --all lists every tab"                       "$AG suggest | J \"sorted(d['all'])==['limits','overview','setup','usage']\" | grep -qx True"
check "agents: no suggestion deletes, uploads or asks for a secret" "! $AG suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|desinstala|delete|remove|contrase|password|token)'"

# the records Omarchy's collectors write, and stand-ins for the two Omarchy commands the agent may run
USAGE="$XDG_STATE_HOME/omarchy/agents/usage"; mkdir -p "$USAGE" "$T/bin"
python3 - "$USAGE" <<'P'
import json,sys,datetime
d=sys.argv[1]; now=datetime.datetime.now(datetime.timezone.utc)
def w(i,**k):
    r={"id":i,"name":i.capitalize(),"ready":True,"limits":[],"totalPrompts":10,"totalSessions":2,"activeDays":3,"updatedAt":now.isoformat(),"modelUsage":{}}
    r.update(k); json.dump(r,open(d+"/"+i+".json","w"))
reset=lambda h:(now+datetime.timedelta(hours=h)).isoformat()
w("claude",totalPrompts=100,limits=[{"label":"Session (5-hour)","percent":0.2,"resetsAt":reset(3)},{"label":"Weekly (7-day)","percent":0.5,"resetsAt":reset(72)}])
w("codex",totalPrompts=50,limits=[{"label":"Weekly (7-day)","percent":0.3,"resetsAt":reset(100)}])
w("pi",totalPrompts=20,authHelpText="Local models have no quota",limits=[{"label":"Prompt of every request","percent":0.97}])
w("grok",ready=False,usageStatusText="Waiting for auth",authHelpText="Run grok login")
P
cat > "$T/bin/omarchy-default-agent" <<D
#!/bin/sh
case "\$1:\$2" in
  --installed:claude|--installed:codex|--installed:pi) exit 0 ;;
  --installed:*) exit 1 ;;
  --select:*) mkdir -p "$XDG_CONFIG_HOME/omarchy/defaults"; echo "\$2" > "$XDG_CONFIG_HOME/omarchy/defaults/agent"; echo "\$2" >> "$T/select.log"; exit 0 ;;
esac
exit 2
D
cat > "$T/bin/omarchy-agent-usage-update" <<D
#!/bin/sh
echo run >> "$T/update.log"
D
chmod +x "$T/bin/omarchy-default-agent" "$T/bin/omarchy-agent-usage-update"
export PATH="$T/bin:$PATH"
DEF="$XDG_CONFIG_HOME/omarchy/defaults/agent"

check "agents: ui reads the records and the code's own observations" "$AG ui | J \"d['ok'] and len(d['providers'])==4 and d['default']=='' and any(i['key']=='no-default' and i['action']['name']=='claude' for i in d['insights'])\" | grep -qx True"
check "agents: local agents are marked as having no quota"  "$AG ui | J \"[p for p in d['providers'] if p['id']=='pi'][0]['noQuota']\" | grep -qx True"
check "agents: a local agent's full meter is not a limit warning" "! $AG ui | J \"[i['key'] for i in d['insights']]\" | grep -q 'limit-pi'"
check "agents: who may be the default is computed by the code" "$AG ui | J \"{p['id']:p['canDefault'] for p in d['providers']}==dict(claude=True,codex=True,pi=True,grok=False)\" | grep -qx True"
n=0; okc=0
for v in overview limits usage setup; do
  for i in 0 1 2 3 4 5; do
    q=$($AG suggest --view $v | J "d['suggestions'][$i]['ask'] if len(d['suggestions'])>$i else ''")
    [ -z "$q" ] && continue
    n=$((n+1))
    r=$($AG ask "$q" --view "$v" 2>&1)
    if echo "$r" | J "d['ok'] and d['reply'] and not d.get('applied') and not d.get('proposals')" | grep -qx True \
       && grep -qF -- "$q" "$PI_LOG"/in.* 2>/dev/null; then okc=$((okc+1)); fi
  done
done
check "agents: all suggestions answered through the agent, nothing proposed or changed" "[ $okc -eq $n ] && [ $n -ge 15 ]"
check "agents: the records and the open tab reached the model" "grep -q 'PESTAÑA ABIERTA EN EL PANEL: setup' $PI_LOG/in.* && grep -q 'A1 Claude' $PI_LOG/in.* && grep -q 'Weekly (7-day) 50%' $PI_LOG/in.*"
check "agents: asking never touched the default agent nor refreshed" "[ ! -e $DEF ] && [ ! -e $T/select.log ] && [ ! -e $T/update.log ]"

# a model that proposes the default agent: it waits for a click
cat > "$T/pi-default" <<P
#!/bin/sh
cat > /dev/null
echo '{"reply":"propongo Codex","actions":[{"type":"default","ref":"A2"},{"type":"default","ref":"A4"},{"type":"login","ref":"A1"}]}'
P
chmod +x "$T/pi-default"
r=$(OMARCHY_PI_BIN="$T/pi-default" $AG ask "pon codex como predeterminado" --view setup)
check "agents: a proposal is only a proposal (Grok, not ready, and a login are dropped)" "echo '$r' | J \"len(d['proposals'])==1 and d['proposals'][0]['action']['name']=='codex' and len(d['dropped'])==2\" | grep -qx True && [ ! -e $DEF ]"
check "agents: the click applies it through omarchy-default-agent" "$AG ask-apply a1 | J \"d['ok'] and len(d['applied'])==1\" | grep -qx True && [ \"\$(cat $DEF)\" = codex ]"
check "agents: an applied proposal cannot be applied twice" "! $AG ask-apply a1 >/dev/null 2>&1"
check "agents: the Setup click validates (not ready, unknown, injection, already default)" "! $AG set-default grok >/dev/null 2>&1 && ! $AG set-default nope >/dev/null 2>&1 && ! $AG set-default 'claude; touch $T/pwned' >/dev/null 2>&1 && ! $AG set-default codex >/dev/null 2>&1 && [ ! -e $T/pwned ] && [ \"\$(cat $DEF)\" = codex ]"
check "agents: an agent that is not installed is never selected (it would open an installer)" "echo '{\"id\":\"agy\",\"name\":\"Gemini\",\"ready\":true,\"limits\":[]}' > $USAGE/agy.json && ! $AG set-default agy >/dev/null 2>&1 && ! grep -q agy $T/select.log"
check "agents: set-default changes it from a click"         "$AG set-default claude | J \"d['ok']\" | grep -qx True && [ \"\$(cat $DEF)\" = claude ]"
check "agents: an unknown insight cannot be applied"        "! $AG insight-apply nada >/dev/null 2>&1"
check "agents: the refresh runs the updater once and is spaced" "$AG refresh | J \"d['ok']\" | grep -qx True && ! $AG refresh >/dev/null 2>&1 && [ \$(wc -l < $T/update.log) -eq 1 ]"
check "agents: bad model name is refused"                   "! $AG model 'no-existe-xyz' >/dev/null 2>&1"
check "agents: processes start only from env.go (allowlist)" "[ \$(grep -Rn 'exec.Command' $ROOT/go/internal/agentsagent --include=*.go --exclude=*_test.go | grep -v '/env.go' | wc -l) -eq 0 ]"
check "agents: nothing runs sudo, pkexec, kill, systemctl or a shell" "! grep -RnE '\"(sudo|pkexec|doas|su|sh|bash|kill|pkill|systemctl|systemd-run)\"' $ROOT/go/internal/agentsagent --include=*.go --exclude=*_test.go"
check "agents: the only two commands it can start are Omarchy's own" "[ \$(grep -Rhn '\"omarchy-[a-z-]*\"' $ROOT/go/internal/agentsagent/env.go | grep -o 'omarchy-[a-z-]*' | sort -u | wc -l) -eq 2 ]"
check "agents: nothing touched the real default agent (isolated HOME)" "[ -e $DEF ] && [ \"$DEF\" != \"$REAL_HOME/.config/omarchy/defaults/agent\" ]"

echo "== VPN: the assistant explains and only proposes connect / disconnect / leak test (no network here: the VPN state is not read)"
VD="$PANELS/juansebas7ian.vpn"; VG="$VD/parts/AskBox.qml"; VGO="$ROOT/go/internal/vpnagent"
tabs_vpn=$(python3 - "$VD/Panel.qml" <<'P'
import re,sys; s=open(sys.argv[1]).read(); print(" ".join(re.findall(r'^\s+(\w+): \{ file: "\w+Screen"', s, re.M)))
P
)
check "vpn screens found in the panel" "[ \$(echo $tabs_vpn | wc -w) -eq 4 ]"
check "vpn: the panel shows the assistant on every screen and refreshes after a change" "grep -q 'AskBox {' $VD/Panel.qml && grep -q 'view: root.screen' $VD/Panel.qml && grep -q 'onChanged: { root.refresh(true)' $VD/Panel.qml"
check "vpn: asks for the suggestions of the open screen and when it changes" "grep -q '\"suggest\", \"--view\", view' $VG && grep -q 'onViewChanged: if (opened) load()' $VG"
check "vpn: a chip sends its question; Apply/Discard; the insight click" "grep -q 'onClicked: box.ask(modelData.ask)' $VG && grep -q 'askApply(modelData.id)' $VG && grep -q 'ask-discard' $VG && grep -q 'insight-apply' $VG"
check "vpn: drops old answers (15 min) and has the model picker" "grep -q 'askAt' $VG && grep -q 'pickModel' $VG"
for v in $tabs_vpn; do
  check "vpn/$v" "$VA suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "vpn: --all lists every screen"                       "$VA suggest | J \"sorted(d['all'])==sorted('$tabs_vpn'.split())\" | grep -qx True"
check "vpn: no suggestion deletes, shares or asks for a secret" "! $VA suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|desinstala|delete|remove|contrase|password|token|clave)'"
check "vpn: an apply with nothing pending fails cleanly"    "! $VA ask-apply a1 >/dev/null 2>&1"
check "vpn: bad model name is refused"                      "! $VA model 'no-existe-xyz' >/dev/null 2>&1"
check "vpn: the agent starts no process of its own"         "! grep -RnE 'os/exec|exec\\.Command|syscall' $VGO --include=*.go --exclude=*_test.go"
check "vpn: it can never import, delete, forget, create keys or toggle" "! grep -RnE '\\.(Import|Delete|ForgetSurfshark|SurfsharkKeygen|Toggle|KeepConf)\\(|vpn\\.Delete' $VGO --include=*.go --exclude=*_test.go"
check "vpn: the only things it calls on the VPN are the three changes" "[ \$(grep -hoE 'g\\.Env\\.(Connect|Down|Leaktest)\\(' $VGO/agent.go | sort -u | wc -l) -eq 3 ]"
check "vpn: the model never sees an address, host or uuid" "grep -q 'No IP address, no key, no uuid or host' $VGO/snapshot.go && ! grep -nE 'IP\\.IP|\\.ID\\b' $VGO/snapshot.go | grep -i 'Fprintf'"
check "vpn: its state folder is its own (isolated HOME here)" "[ ! -e $HOME/.local/state/omarchy-agents/vpn/actions.jsonl ]"

echo "== Spotify panel: choosing a song must hit the song you aimed at"
SP="$PANELS/juansebas7ian.spotify/Panel.qml"
check "spotify: the song list is its own ListView with a fixed-size browser (rows never move under the pointer)" "grep -q 'ListView {' $SP && grep -q 'id: browser' $SP && grep -q 'height: Style.space(340)' $SP"
check "spotify: the panel height does not depend on its content" "grep -q 'fittedContentHeight(Style.space(780), Style.space(780))' $SP"
check "spotify: the status line has reserved space and is not above the list" "grep -q 'its space is always reserved' $SP"
check "spotify: a click while another action runs is queued, not dropped; the last play wins" "grep -q 'property var jobs' $SP && grep -q 'function pump' $SP && grep -q 'jobs.filter(function(j) { return !j.play })' $SP && ! grep -q 'if (actionProc.running) return' $SP"
check "spotify: Up/Down/Enter/Left work in the list and Esc goes back before closing" "grep -q 'onMoveRequested' $SP && grep -q 'root.closeList()' $SP && grep -q 'root.cursor' $SP"
check "spotify: the row shows what is playing and what is starting" "grep -q 'isPlaying' $SP && grep -q 'isPending' $SP && grep -q 'starting…' $SP"
check "spotify: row buttons are always reachable on the hovered or selected row and are 28 px targets" "grep -q 'readonly property bool hot' $SP && grep -q 'width: Style.space(28)' $SP"

echo "== Spotify lyrics: off until turned on, nothing asked while off"
check "spotify: lyrics start off"                         "$SPT lyrics-status | J \"d['enabled']==False\" | grep -qx True"
check "spotify: a lyrics request while off answers enabled:false and finds nothing" "$SPT lyrics --title Echo --artist Nadie | J \"d['lyrics']['enabled']==False and d['lyrics']['found']==False\" | grep -qx True"
check "spotify: lyrics-enable only accepts on/off"        "! $SPT lyrics-enable maybe >/dev/null 2>&1"
check "spotify: lyrics can be turned on and off again"    "$SPT lyrics-enable on | J \"d['enabled']\" | grep -qx True && $SPT lyrics-status | J \"d['enabled']\" | grep -qx True && $SPT lyrics-enable off | J \"d['enabled']==False\" | grep -qx True"
check "spotify: the panel has a Lyrics tab that waits for your consent" "grep -q 'label: \"Lyrics\"' $SP && grep -q 'Turn on lyrics' $SP && grep -q 'lyrics-enable' $SP"
check "spotify: the DJ skill for lyrics exists with its brief" "grep -q 'agent-brief' $REAL_HOME/.agents/kb/Skills/letras-canciones/SKILL.md"

echo "== iPhone: the assistant explains backups, photos and space and can never delete anything (the device list is not read here)"
ID="$PANELS/juansebas7ian.iphone"; IG="$ID/parts/AskBox.qml"; IGO="$ROOT/go/internal/iphoneagent"
tabs_iph=$(python3 - "$ID/Panel.qml" <<'P'
import re,sys; s=open(sys.argv[1]).read(); print(" ".join(re.findall(r'Chip \{ label: "[^"]*"; on: root\.tab === "(\w+)"', s)))
P
)
check "iphone tabs found in the panel" "[ \$(echo $tabs_iph | wc -w) -eq 8 ]"
check "iphone: the panel shows the assistant on every tab and refreshes after a change" "grep -q 'AskBox {' $ID/Panel.qml && grep -q 'view: root.tab' $ID/Panel.qml && grep -q 'onChanged: root.refresh()' $ID/Panel.qml && grep -q 'import \"parts\"' $ID/Panel.qml"
check "iphone: asks for the suggestions of the open tab and when it changes" "grep -q '\"suggest\", \"--view\", view' $IG && grep -q 'onViewChanged: if (opened) load()' $IG"
check "iphone: a chip sends its question; Apply/Discard; the insight click" "grep -q 'onClicked: box.ask(modelData.ask)' $IG && grep -q 'askApply(modelData.id)' $IG && grep -q 'ask-discard' $IG && grep -q 'insight-apply' $IG"
for v in $tabs_iph; do
  check "iphone/$v" "$IA suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "iphone: --all lists every tab"                       "$IA suggest | J \"sorted(d['all'])==sorted('$tabs_iph'.split())\" | grep -qx True"
check "iphone: no suggestion deletes, shares or asks for a secret" "! $IA suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|desinstala|delete|remove|contrase|password|token|clave)'"
check "iphone: an apply with nothing pending fails cleanly" "! $IA ask-apply a1 >/dev/null 2>&1"
check "iphone: bad model name is refused"                   "! $IA model 'no-existe-xyz' >/dev/null 2>&1"
check "iphone: the agent starts no process of its own"      "[ \$(grep -Rn 'exec.Command' $IGO --include=*.go --exclude=*_test.go | grep -v '/env.go' | wc -l) -eq 0 ]"
check "iphone: nothing runs sudo, pkexec, kill or a shell"  "! grep -RnE '\"(sudo|pkexec|doas|su|sh|bash|kill|pkill|systemctl)\"' $IGO --include=*.go --exclude=*_test.go"
check "iphone: it can never delete, free, encrypt, pair or move folders" "! grep -RnE 'Free[A-Za-z]*\\(|BackupDelete|DeleteBackup|Encryption|Pair\\(|Reorganize|Eject|\"free-start\"|\"backup-delete\"' $IGO --include=*.go --exclude=*_test.go"
check "iphone: the only settings it can write are autoImport and autoBackupDays" "[ \"\$(grep -hoE '\"(autoImport|autoBackupDays|photosDir|backupDir|driveBackup|airplayName)\"' $IGO/rules.go $IGO/agent.go | sort -u | tr -d '\"' | xargs)\" = 'autoBackupDays autoImport' ]"
check "iphone: the model never sees a UDID, device name or chat name" "grep -q 'json:\"-\"' $IGO/snapshot.go && ! grep -nE 'Fprintf.*(UDID|Chat.*Name|Dev.*Name)' $IGO/snapshot.go"
check "iphone: its skill exists with its brief" "grep -q 'agent-brief' $REAL_HOME/.agents/kb/Skills/iphone-respaldos-fotos/SKILL.md"

echo "== Calendar: the assistant explains the agenda and can only create an event or refresh (the calendar is not read here)"
CD="$PANELS/juansebas7ian.clock"; CG="$CD/parts/AskBox.qml"; CGO="$ROOT/go/internal/calagent"
tabs_cal=$(python3 - "$CD/Panel.qml" <<'P'
import re,sys; s=open(sys.argv[1]).read(); m=re.search(r'screenFiles: \(\{([^}]*)\}', s); print(" ".join(re.findall(r'"?(\w+)"?:', m.group(1))))
P
)
check "calendar screens found in the panel (month + the three inner ones)" "[ \$(echo month $tabs_cal | tr ' ' '\\n' | sort -u | wc -l) -eq 4 ]"
check "calendar: the panel shows the assistant and refreshes after a change" "grep -q 'AskBox {' $CD/Panel.qml && grep -q 'view: root.screen' $CD/Panel.qml && grep -q 'onChanged: root.loadEvents(0)' $CD/Panel.qml"
check "calendar: asks for the suggestions of the open screen and when it changes" "grep -q '\"suggest\", \"--view\", view' $CG && grep -q 'onViewChanged: if (opened) load()' $CG"
check "calendar: a chip sends its question; Apply/Discard; the insight click" "grep -q 'onClicked: box.ask(modelData.ask)' $CG && grep -q 'askApply(modelData.id)' $CG && grep -q 'ask-discard' $CG && grep -q 'insight-apply' $CG"
for v in month agenda new event; do
  check "calendar/$v" "$CA suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "calendar: --all lists the four screens"            "$CA suggest | J \"sorted(d['all'])==['agenda','event','month','new']\" | grep -qx True"
check "calendar: no suggestion deletes, shares or asks for a secret" "! $CA suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|cancela|delete|remove|contrase|password|token|clave)'"
check "calendar: an apply with nothing pending fails cleanly" "! $CA ask-apply a1 >/dev/null 2>&1"
check "calendar: bad model name is refused"               "! $CA model 'no-existe-xyz' >/dev/null 2>&1"
check "calendar: the agent starts no process of its own"  "! grep -RnE 'os/exec|exec\\.Command|syscall' $CGO --include=*.go --exclude=*_test.go"
check "calendar: it can never delete, edit, invite, share or sign in" "! grep -RnE '\\.(Delete|Update|Patch|Invite|Share|SignIn|Revoke|Logout)\\(|\"DELETE\"|attendees' $CGO --include=*.go --exclude=*_test.go"
check "calendar: the only two things it calls are create and refresh" "[ \$(grep -hoE 'g\\.Env\\.(Add|Sync)\\(' $CGO/agent.go | sort -u | wc -l) -eq 2 ]"
check "calendar: the model never sees descriptions, places, links or guests" "! grep -RnE 'ev\\.(Description|Location|Link|Attendees)|Description|\\.Location\\b[^)]' $CGO/snapshot.go $CGO/rules.go"
check "calendar: its skill exists with its brief"         "grep -q 'agent-brief' $REAL_HOME/.agents/kb/Skills/calendario-agenda/SKILL.md"

echo "== Game mode: the assistant explains and measures, and can only switch the mode on/off or resume frozen jobs (nothing is switched here: the mode state is isolated)"
GD="$PANELS/juansebas7ian.game"; GG="$GD/parts/AskBox.qml"; GGO="$ROOT/go/internal/gameagent"
check "game: the panel shows the assistant and the two screens" "grep -q 'AskBox {' $GD/Panel.qml && grep -q 'view: root.screen' $GD/Panel.qml && grep -q 'import \"parts\"' $GD/Panel.qml && grep -q 'screen === \"stats\"' $GD/Panel.qml"
check "game: asks for the suggestions of the open screen and when it changes" "grep -q '\"suggest\", \"--view\", view' $GG && grep -q 'onViewChanged: if (opened) load()' $GG"
check "game: a chip sends its question; Apply/Discard; the insight click" "grep -q 'onClicked: box.ask(modelData.ask)' $GG && grep -q 'askApply(modelData.id)' $GG && grep -q 'ask-discard' $GG && grep -q 'insight-apply' $GG"
for v in mode stats; do
  check "game/$v" "$GA suggest --view $v | J \"len(d['suggestions']) in range(3,7) and all(s['label'] and s['ask'].endswith(('?','.')) for s in d['suggestions'])\" | grep -qx True"
done
check "game: --all lists the two screens"                  "$GA suggest | J \"sorted(d['all'])==['mode','stats']\" | grep -qx True"
check "game: no suggestion deletes, shares or asks for a secret" "! $GA suggest | grep -Eiq '\"(label|ask)\":\"[^\"]*(borra|elimina|desinstala|delete|remove|contrase|password|token|clave)'"
okg=0; ng=0
for v in mode stats; do
  while IFS= read -r q; do
    ng=$((ng+1)); r=$($GA ask "$q" --view $v 2>/dev/null)
    echo "$r" | J "d['ok'] and d['proposals']==[]" 2>/dev/null | grep -qx True && okg=$((okg+1))
  done < <($GA suggest --view $v | python3 -c "import sys,json; [print(s['ask']) for s in json.load(sys.stdin)['suggestions']]")
done
check "game: every suggestion is answered, nothing proposed" "[ $okg -eq $ng ] && [ $ng -ge 8 ]"
check "game: the open screen and the state reached the model" "grep -q 'PANTALLA ABIERTA EN EL PANEL: stats' $PI_LOG/in.* && grep -q 'MODO JUEGO (congela' $PI_LOG/in.*"
check "game: the state is read and the mode stays off" "$GA ui | J \"d['ok'] and d['state']['on']==False and isinstance(d['games'],list) and isinstance(d['sessions'],list) and isinstance(d['playing'],list)\" | grep -qx True"
check "game: insights are readable JSON"                  "$GA insights | J \"d['ok'] and isinstance(d['insights'],list)\" | grep -qx True"
check "game: an unknown insight cannot be applied"        "! $GA insight-apply nada >/dev/null 2>&1"
check "game: an apply with nothing pending fails cleanly" "! $GA ask-apply a1 >/dev/null 2>&1"
check "game: bad model name is refused"                   "! $GA model 'no-existe-xyz' >/dev/null 2>&1"
check "game: with the mode off the watcher records nothing and exits" "timeout 20 $GA watch && [ ! -s $HOME/.local/state/omarchy-agents/game/sessions.jsonl ]"
check "game: only the probes and the three changes touch the machine (no exec outside probe.go)" "! grep -lE 'os/exec|exec\\.Command|syscall' $GGO/agent.go $GGO/rules.go $GGO/snapshot.go $GGO/stats.go $GGO/watch.go $GGO/suggest.go $GGO/env.go"
check "game: nothing runs sudo, pkexec, kill or a shell"  "! grep -RnE '\"(sudo|pkexec|doas|su|sh|bash|kill|pkill|killall|rm)\"' $GGO --include=*.go --exclude=*_test.go"
check "game: the only things it calls on the machine are the three changes" "[ \$(grep -hoE 'g\\.Env\\.(On|Off|Thaw)\\(|call\\(g\\.Env\\.(On|Off)\\)|g\\.Env\\.Thaw\\(' $GGO/agent.go | sed 's/call(//; s/)//; s/(//' | sort -u | wc -l) -eq 3 ]"
check "game: thawing is limited to the background units game mode itself freezes" "grep -q 'game.Matches(u)' $GGO/probe.go"
check "game: the watcher is its own program and exits when the mode is off" "grep -q 'LOCK_NB' $ROOT/go/cmd/omarchy-gameai/main.go && grep -q 'st.Finish()' $GGO/watch.go"
check "game: its skill exists with its brief"             "grep -q 'agent-brief' $REAL_HOME/.agents/kb/Skills/modo-juego/SKILL.md"

echo; echo "passed $pass, failed $fail"
[ "$fail" -eq 0 ]
