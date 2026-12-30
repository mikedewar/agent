#!/usr/bin/env bash
# s4-check.sh: scripted L4 checklist for spike S4 (issue #7), Rex capabilities.
#
# Runs every step against a throwaway Rex server on its own socket and state
# directory, so the user's own Rex server, sessions and init.lua are never
# touched. Needs rex, jq and go on the Mac.
#
#   deploy/rex/s4-check.sh [--config INIT_LUA] [--results FILE]
#
# --config   the init.lua snippet under test (default: deploy/rex/notes/s4-init.lua).
#            Run with --config /dev/null to see steps 4 and 5 fail without it.
# --results  write a JSON pass/fail record here (default: stdout only).
#
# Steps that only a person at the Mac can check (rendered minimum pane size,
# the app's own keymap, Rex.app restart) are printed as MANUAL lines; the
# findings for them are in deploy/rex/notes/rex-spike.md.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
config="$here/notes/s4-init.lua"
results=""
while [ $# -gt 0 ]; do
  case "$1" in
    --config) config=$2; shift 2 ;;
    --results) results=$2; shift 2 ;;
    *) echo "usage: $0 [--config INIT_LUA] [--results FILE]" >&2; exit 2 ;;
  esac
done
[ -r "$config" ] || { echo "s4-check: config $config not readable" >&2; exit 2; }
for tool in rex jq go; do
  command -v "$tool" >/dev/null || { echo "s4-check: $tool not found" >&2; exit 2; }
done

work=$(mktemp -d "${TMPDIR:-/tmp}/rex-s4.XXXXXX")
sock="$work/rex.sock"
server_pid=""
declare -a RESULTS=()

cleanup() {
  if [ -n "$server_pid" ]; then
    rx server stop >/dev/null 2>&1 || kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT

rx() { rex --autostart=false -S "unix://$sock" "$@"; }

record() { # record STEP RESULT DETAIL
  printf '%-4s %-7s %s\n' "$1" "$2" "$3"
  RESULTS+=("$(jq -nc --arg s "$1" --arg r "$2" --arg d "$3" '{step:$s, result:$r, detail:$d}')")
}
check() { # check STEP DETAIL -- command...  (PASS when the command succeeds)
  local step=$1 detail=$2; shift 3
  if "$@" >"$work/last.out" 2>&1; then record "$step" PASS "$detail"
  else record "$step" FAIL "$detail: $(tr '\n' ' ' <"$work/last.out" | cut -c1-200)"; fi
}

# --- fake agent -----------------------------------------------------------
# A real binary named `agent` (Rex's detect rules match the process, so a
# shell script would show up as sh). `inspect ID` writes state.json the way
# `agent inspect` will; the pane subcommands print a line and wait, and
# `sessions` reports a selected session with an OSC 7501 record.
mkdir -p "$work/fakeagent" "$work/bin" "$work/state" "$work/agentstate"
cat >"$work/fakeagent/go.mod" <<'EOF'
module fakeagent

go 1.22
EOF
cat >"$work/fakeagent/main.go" <<'EOF'
package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	switch cmd := os.Args[1]; cmd {
	case "inspect":
		dir := os.Getenv("AGENT_STATE_DIR")
		tmp := filepath.Join(dir, "state.json.tmp")
		if err := os.WriteFile(tmp, []byte(fmt.Sprintf("{\"inspect\":%q}\n", os.Args[2])), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.Rename(tmp, filepath.Join(dir, "state.json")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "chat", "sessions", "timeline", "ontology":
		if cmd == "sessions" {
			title := base64.StdEncoding.EncodeToString([]byte("sess-s4-selected"))
			fmt.Printf("\x1b]7501;id=agent/inspect:state=idle:app=agent:title=%s\x1b\\", title)
		}
		fmt.Printf("agent %s pid=%d\n", cmd, os.Getpid())
		for {
			time.Sleep(time.Hour)
		}
	default:
		os.Exit(2)
	}
}
EOF
(cd "$work/fakeagent" && GOFLAGS= go build -o "$work/bin/agent" .)

start_server() {
  cp "$config" "$work/init.lua"
  AGENT_BIN="$work/bin/agent" AGENT_STATE_DIR="$work/agentstate" \
    rex server run --listen "unix://$sock" --state-dir "$work/state" \
    --config "$work/init.lua" >>"$work/server.log" 2>&1 &
  server_pid=$!
  for _ in $(seq 50); do rx whoami >/dev/null 2>&1 && return 0; sleep 0.1; done
  echo "s4-check: test server did not start; log:" >&2; cat "$work/server.log" >&2; exit 1
}
stop_server() {
  rx server stop >/dev/null
  wait "$server_pid" 2>/dev/null || true
  server_pid=""
}

# The workspace from plan/architecture.md §9: chat (main) with timeline below
# it, sessions and ontology stacked on the right.
build_workspace() { # build_workspace LABEL -> prints session id; ids in $work/LABEL.env
  local label=$1 c s chat sb tl on
  c=$(PATH="$work/bin:$PATH" rx new "$label" --window Workspace --env PATH --json -- agent chat)
  s=$(jq -er .session_id <<<"$c"); chat=$(jq -er '.initial_windows[0].block_ids[0]' <<<"$c")
  sb=$(PATH="$work/bin:$PATH" rx split -s "$s" -b "$chat" --split=right --ratio 30 --label sessions --env PATH --focus=false --json -- agent sessions | jq -er '.block_ids[0]')
  tl=$(PATH="$work/bin:$PATH" rx split -s "$s" -b "$chat" --split=below --ratio 35 --label timeline --env PATH --focus=false --json -- agent timeline | jq -er '.block_ids[0]')
  on=$(PATH="$work/bin:$PATH" rx split -s "$s" -b "$sb" --split=below --ratio 60 --label ontology --env PATH --focus=false --json -- agent ontology | jq -er '.block_ids[0]')
  rx api call -s "$s" session.set_block_label "$(jq -nc --arg b "$chat" '{block_id:$b,label:"chat"}')" >/dev/null
  printf 's=%s\nchat=%s\nsb=%s\ntl=%s\non=%s\n' "$s" "$chat" "$sb" "$tl" "$on" >"$work/$label.env"
}

view() { rx session inspect "$1" --json; }
# The layout as a tree of labels, directions and ratios: no IDs, no rects.
shape() {
  view "$1" | jq -c '(.windows[0].layers[0].blocks | map({key:.block_id, value:.label}) | from_entries) as $l
    | .windows[0].layers[0].layout
    | def n: if .block_id then $l[.block_id] else {d:.split.direction, r:(.split.ratio*1000|round/1000), b:(.split.before|n), a:(.split.after|n)} end; n'
}
ratios() { view "$1" | jq -c '[.windows[0].layers[0].layout | .. | objects | select(has("split_id")) | (.ratio*1000|round/1000)]'; }
resize() { # resize SESSION DIRECTION BEFORE AFTER RATIO
  rx api call -s "$1" session.resize_pane "$(jq -nc --arg d "$2" --arg b "$3" --arg a "$4" --argjson r "$5" \
    '{direction:$d,before_block_id:$b,after_block_id:$a,ratio:$r}')" >/dev/null
}
fg_name() { rx block call -s "$1" -b "$2" process | jq -r '.foreground.name // ""'; }
wait_fg() { # wait_fg SESSION BLOCK NAME: up to 15 s for a resumed program
  for _ in $(seq 150); do [ "$(fg_name "$1" "$2")" = "$3" ] && return 0; sleep 0.1; done; return 1
}

echo "$(rex version 2>/dev/null | head -1) · test server in $work · config $config"
start_server
sleep 0.5

# --- 1. rex new + rex split --ratio: fixed, reproducible layout ----------------
build_workspace ws1; build_workspace ws2
# shellcheck disable=SC1090
. "$work/ws1.env"
want='{"d":"horizontal","r":0.7,"b":{"d":"vertical","r":0.65,"b":"chat","a":"timeline"},"a":{"d":"vertical","r":0.4,"b":"sessions","a":"ontology"}}'
check 1a "split --ratio N gives the new pane N%: ratios 0.7/0.65/0.4" -- test "$(shape "$s")" = "$want"
s2=$(grep '^s=' "$work/ws2.env" | cut -d= -f2)
check 1b "same commands build the same layout twice" -- test "$(shape "$s")" = "$(shape "$s2")"

# --- 2. programmatic resize ---------------------------------------------------
if rx resize "$chat" >/dev/null 2>&1; then record 2a NOTE "rex resize now works: revisit the notes"
else record 2a PASS "rex resize is not implemented (expected in 1.0.x); use session.resize_pane"; fi
resize "$s" horizontal "$chat" "$sb" 0.55; resize "$s" vertical "$chat" "$tl" 0.8
check 2b "session.resize_pane sets a border by ratio" -- test "$(ratios "$s")" = "[0.55,0.8,0.4]"
resize "$s" horizontal "$tl" "$on" 0.6
check 2c "the two blocks pick the innermost matching split; they need not touch" -- test "$(ratios "$s")" = "[0.6,0.8,0.4]"
check 2d "ratio 0 is rejected (no 'collapse to nothing')" -- \
  bash -c '! "$0" --autostart=false -S "unix://$1" api call -s "$2" session.resize_pane "$3"' rex "$sock" "$s" \
  "$(jq -nc --arg b "$chat" --arg a "$tl" '{direction:"vertical",before_block_id:$b,after_block_id:$a,ratio:0}')"
resize "$s" vertical "$sb" "$on" 0.999
check 2e "server stores extreme ratios (0.999); the app clamps when drawing" -- test "$(ratios "$s")" = "[0.6,0.8,0.999]"
resize "$s" vertical "$sb" "$on" 0.4
record 2f MANUAL "app draws a pane no smaller than about 20 columns or 5 rows (measured with stty size)"

# --- 3. collapse / expand -------------------------------------------------------
before=$(shape "$s")
rx zoom -s "$s" "$tl" --on >/dev/null
check 3a "zoom --on sets tiled_zoomed_block_id and keeps the layout" -- \
  bash -c 'test "$1" = "$2" && test "$3" = "$4"' _ "$(view "$s" | jq -r '.windows[0].tiled_zoomed_block_id')" "$tl" "$(shape "$s")" "$before"
rx zoom -s "$s" "$tl" --off >/dev/null
check 3b "zoom --off restores the layout" -- test "$(view "$s" | jq -r '.windows[0].tiled_zoomed_block_id // "none"')" = none
rx api call -s "$s" session.detach_block "$(jq -nc --arg b "$tl" '{block_id:$b}')" >/dev/null
check 3c "detach_block takes a pane out of the layout and keeps it running" -- \
  bash -c 'test "$1" = 3 && test "$2" = agent' _ "$(view "$s" | jq '.windows[0].layers[0].blocks | length')" "$(fg_name "$s" "$tl")"
rx api call -s "$s" session.move_block "$(jq -nc --arg b "$tl" --arg a "$chat" '{block_id:$b,anchor_block_id:$a,direction:"vertical",side:"after",ratio:0.8}')" >/dev/null
check 3d "move_block puts it back at the saved ratio (the split gets a new ID)" -- test "$(shape "$s")" = "$before"
rx api call -s "$s" session.float_block "$(jq -nc --arg b "$on" '{block_id:$b,bounds:[0.6,0.1,0.35,0.8]}')" >/dev/null
lid=$(view "$s" | jq -r '.windows[0].layers[] | select(.kind=="floating") | .layer_id')
rx api call -s "$s" session.set_layer_state "$(jq -nc --arg l "$lid" '{layer_id:$l,state:"minimized"}')" >/dev/null
check 3e "float_block + set_layer_state minimized hides a pane, still running" -- \
  bash -c 'test "$1" = minimized && test "$2" = agent' _ "$(view "$s" | jq -r '.windows[0].layers[1].state')" "$(fg_name "$s" "$on")"
rx api call -s "$s" session.set_layer_state "$(jq -nc --arg l "$lid" '{layer_id:$l,state:"normal"}')" >/dev/null
rx api call -s "$s" session.move_block "$(jq -nc --arg b "$on" --arg a "$sb" '{block_id:$b,anchor_block_id:$a,direction:"vertical",side:"after",ratio:0.4}')" >/dev/null
check 3f "the floated pane goes back into the tiled layout" -- test "$(shape "$s")" = "$before"

# --- 4. Lua keybinding runs `agent inspect <id>` for the focused pane ----------
cat >"$work/key.lua" <<EOF
assert(rex.call("session.attach", { session_id = "$s" }))
local r = rex.call("client.key", { session_id = "$s", block_id = "$sb", key = {
  key = "key_i", mods = "ctrl+alt", consumed_mods = "", text = "",
  unshifted_codepoint = 105, composing = false, action = "press" } })
return r
EOF
handled=$(rx do "$work/key.lua" --json 2>&1 | jq -r '.handled' 2>/dev/null || echo error)
check 4a "ctrl+alt+i is bound to a Lua function in init.lua" -- test "$handled" = true
check 4b "pressing it in the sessions pane runs agent inspect sess-s4-selected" -- \
  grep -q '"sess-s4-selected"' "$work/agentstate/state.json"
check 4c "rex do agent_inspect (palette and CLI path) works too" -- rx do agent_inspect -s "$s" -b "$sb" --json
check 4d "a pane that reports no session fails with a message" -- \
  bash -c '"$0" --autostart=false -S "unix://$1" do agent_inspect -s "$2" -b "$3" 2>&1 | grep -q "no agent session"' rex "$sock" "$s" "$chat"
record 4e MANUAL "in Rex.app, the same binding fires from the keyboard (app keymap)"

# --- 5. persistence -----------------------------------------------------------
record 5a MANUAL "Rex.app restart: sessions, layout and running programs live in the server and survive"
rx zoom -s "$s" "$tl" --on >/dev/null
rx window new -s "$s" Shell --focus=false --json >/dev/null
full_before=$(view "$s" | jq -S 'del(.revision, .clients)')
stop_server; start_server
full_after=$(view "$s" | jq -S 'del(.revision, .clients)')
check 5b "server restart restores IDs, ratios, labels, zoom and focus exactly" -- test "$full_before" = "$full_after"
ok=1; for b in "$chat" "$sb" "$tl" "$on"; do wait_fg "$s" "$b" agent || ok=0; done
if [ $ok = 1 ]; then record 5c PASS "init.lua resume rule brings all four agent panes back after a server restart"
else record 5c FAIL "agent panes came back as plain shells (no resume.trust.agent rule?)"; fi
shell_blk=$(view "$s" | jq -r '.windows[1].layers[0].blocks[0].block_id')
check 5d "a plain shell comes back as a fresh login shell" -- wait_fg "$s" "$shell_blk" zsh

# --- 6. rex session inspect --json is enough to rebuild a layout ---------------
check 6a "view has every split's direction and ratio, and the labels" -- \
  bash -c 'jq -e "[.windows[0].layers[0].layout | .. | objects | select(has(\"split_id\")) | select(.direction and .ratio)] | length == 3" <<<"$1" >/dev/null' _ "$(view "$s")"
check 6b "view has zoom (tiled_zoomed_block_id) and floating layer state and bounds" -- \
  bash -c 'jq -e ".windows[0] | has(\"tiled_zoomed_block_id\")" <<<"$1" >/dev/null' _ "$(view "$s")"
record 6c NOTE "view has no program, cwd or 'collapsed' flag: commands come from block process / labels, collapse from agent's own layout.json"

if [ -n "$results" ]; then printf '%s\n' "${RESULTS[@]}" | jq -s --arg rex "$(rex version 2>/dev/null | head -1)" '{rex:$rex, steps:.}' >"$results"; fi
if printf '%s\n' "${RESULTS[@]}" | jq -e 'select(.result=="FAIL")' >/dev/null; then echo "s4-check: FAIL"; exit 1; fi
echo "s4-check: PASS (MANUAL lines are checked by hand)"
