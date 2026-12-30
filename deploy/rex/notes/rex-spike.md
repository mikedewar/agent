# Rex capabilities spike (S4): findings

Spike for [issue #7](https://github.com/mikedewar/agent/issues/7). Checks what
the Rex CLI, server API and Lua config can do before Phase 5 and Phase 9 settle
how the client workspace is laid out (see
[plan/architecture.md](../../../plan/architecture.md) §9, Layout).

Measured on the Mac: Rex CLI and server **1.0.1** (API revision 31), Rex.app
1.0.2, macOS 26 (Darwin 25.6), Apple silicon.

The repeatable part is [`deploy/rex/s4-check.sh`](../s4-check.sh). It runs every
step against a throwaway Rex server with its own socket, state directory and
config, and builds the §9 workspace with a fake `agent` binary. The prototype
`init.lua` is [`s4-init.lua`](s4-init.lua). Results:
[without the snippet](results/s4-without-snippet.json) (steps 4 and 5c fail) and
[with it](results/s4-with-snippet.json) (all pass).

## Verdict

**Go.** The plan works, with four changes:

1. **Resize goes through the API, not `rex resize`.** `rex resize` exits with
   "not implemented" in 1.0.x. Use `rex api call session.resize_pane`.
2. **Collapse means zoom, or detach and re-place.** A resize can't collapse a
   pane. A ratio of 0 is rejected, and the app never draws a pane narrower
   than about 20 columns or shorter than 5 rows.
3. **After a server restart, Rex restores the layout itself.** IDs, ratios,
   labels, zoom and focus all come back exactly. What doesn't come back is the
   programs. A `resume.trust` detect rule in `init.lua` fixes that, so
   `layout.json` is only needed for our own "collapsed" flags and for rebuilding
   after the session is gone.
4. **The inspect keybinding acts on the focused pane, not the pane under the
   mouse.** The pane's program says which session it shows with an OSC 7501
   record. Bind the key to a Lua *function* so the server handles it.

## Capability matrix

| # | Question | Result | How |
|---|---|---|---|
| 1 | Fixed layout with reproducible positions from `rex new` + `rex split --ratio`? | **Yes** | `--ratio N` gives the *new* pane N %. The view stores the share of the `before` side, so `--split=right --ratio 30` is stored as `ratio 0.7`. The same commands build the same tree every time (1a, 1b). |
| 2 | What resizes a pane? | **Yes, with a caveat** | `rex resize` isn't implemented (2a). `session.resize_pane` takes `direction`, `before_block_id`, `after_block_id` and `ratio` in (0, 1). The two blocks pick the innermost split between them and don't need to touch (2b, 2c). Ratio 0 is rejected (2d). |
| 3 | Collapse and expand? | **Yes, with a caveat** | Three ways, all keep the program running: **zoom** (`rex zoom B --on/--off`; layout untouched, 3a, 3b), **detach and re-place** (`session.detach_block`, then `session.move_block` at the saved ratio; 3c, 3d), and **float + minimize** (`session.float_block`, then `session.set_layer_state minimized`; 3e, 3f). Resize to a minimum isn't a real collapse: the server stores 0.999, but the app clamps the pane to about 20 columns or 5 rows (2e, 2f). |
| 4 | Lua keybinding in `init.lua` that runs `agent inspect <id>` on the pane under the cursor? | **Yes, with a caveat** | `ctx.block_id` is the *focused* pane; Rex has no "pane under the mouse". The pane's program reports its session as an OSC 7501 record (`id=agent/inspect`, `title=<base64 id>`), which Lua reads with `program_status`, and then runs `rex.exec{agent, "inspect", id}` (4a–4d). Rex.app's own keymap firing it is manual check 4e. |
| 5a | Survives a Rex.app restart? | **Yes** | Sessions, layout and running programs live in the server, not the app. On this Mac the app reconnected on 2026-12-26 while a session created on 2026-12-18 kept its layout and its running Claude Code process. |
| 5b | Survives a Rex server restart? | **Yes, with a caveat** | `rex server stop` saves to `snapshot.db`, and the next start restores every session with identical block, split, window and layer IDs, ratios, labels, zoom and focus (5b). The view's `revision` jumps ahead. The programs don't come back: each pane becomes a fresh login shell in its last cwd, without its scrollback (5d). With `resume.trust.agent` (`detect = true`) the four `agent` panes restart on their own command lines (5c). |
| 6 | Does `rex session inspect --json` have enough to rebuild a layout? | **Mostly** | It has the split tree with `split_id`, `direction`, `ratio` and `rect`, block labels, `focused_block_id`, `tiled_zoomed_block_id`, floating layers with `bounds` and `state`, and window labels and order (6a, 6b). It has no command, cwd or "collapsed" flag. Commands come from `rex block call B process`, and our own collapsed flags have to go in `layout.json`. Detaching and re-placing a pane gives its split a new ID, so save the layout by **label**, not split ID. |

## Worked examples

Layout from §9, with chat as the main pane, timeline under it, and sessions
over ontology on the right:

```sh
c=$(rex new agent --window Workspace --json -- agent chat)
s=$(jq -r .session_id <<<"$c"); chat=$(jq -r '.initial_windows[0].block_ids[0]' <<<"$c")
sb=$(rex split -s "$s" -b "$chat" --split=right --ratio 30 --label sessions --focus=false --json -- agent sessions | jq -r '.block_ids[0]')
tl=$(rex split -s "$s" -b "$chat" --split=below --ratio 35 --label timeline --focus=false --json -- agent timeline | jq -r '.block_ids[0]')
on=$(rex split -s "$s" -b "$sb"   --split=below --ratio 60 --label ontology --focus=false --json -- agent ontology | jq -r '.block_ids[0]')
```

Resize (the left column gets 55 %):

```sh
rex api call -s "$s" session.resize_pane \
  "$(jq -nc --arg b "$chat" --arg a "$sb" '{direction:"horizontal",before_block_id:$b,after_block_id:$a,ratio:0.55}')"
```

Collapse the timeline and bring it back at its old ratio:

```sh
rex api call -s "$s" session.detach_block "{\"block_id\":\"$tl\"}"
rex api call -s "$s" session.move_block \
  "$(jq -nc --arg b "$tl" --arg a "$chat" '{block_id:$b,anchor_block_id:$a,direction:"vertical",side:"after",ratio:0.65}')"
```

Read the layout back as label, direction and ratio, which is what
`layout.json` needs:

```sh
rex session inspect "$s" --json | jq '(.windows[0].layers[0].blocks | map({key:.block_id,value:.label}) | from_entries) as $l
  | .windows[0].layers[0].layout
  | def n: if .block_id then $l[.block_id] else {d:.split.direction, r:.split.ratio, b:(.split.before|n), a:(.split.after|n)} end; n'
```

Report the inspected session from a pane program (Go), so the keybinding can
find it:

```go
fmt.Printf("\x1b]7501;id=agent/inspect:state=idle:app=agent:title=%s\x1b\\",
	base64.StdEncoding.EncodeToString([]byte(sessionID)))
```

The keybinding and resume rule are in [`s4-init.lua`](s4-init.lua).

## Rex behaviour that differs from the plan

- **"Resizing is native Rex"** is right for the user dragging a border. For a
  program setting a size, use `session.resize_pane`. `rex resize` is a
  stub in 1.0.x.
- **"Collapse/expand is a Lua keybinding (resize to minimum and back, or
  zoom)."** Resizing to a minimum leaves a 20-column or 5-row strip, which may
  be acceptable as a "peek" state but isn't a collapse. Prefer **zoom** to focus
  one pane, and **detach and re-place** to hide one. A zoomed pane takes focus,
  and moving focus to another pane in the layout ends the zoom. A detached pane
  keeps running and gets no `SIGWINCH`, so Bubble Tea state survives.
- **"For full server restarts, `agent workspace save|up` stores and restores
  ratios and collapsed flags."** Rex already restores the layout exactly after
  a clean server stop. What it can't restore is the programs (fixed by the resume
  rule) or a session that was killed. So `workspace up` should first look for
  an existing session labelled `agent` and only rebuild from `layout.json` when
  there isn't one.
- **The Mac app's server doesn't read shell startup files** for `rex.exec`, so
  the Lua snippet names the `agent` binary by full path. The pane programs, by
  contrast, run through the login shell and find `agent` on `PATH`.
- **Function bindings and action bindings behave differently.** Only keys bound
  to Lua *functions* reach the server through `client.key`. Keys bound to an
  action's name are resolved by the app's own keymap. The snippet binds a
  function that calls the action, so the binding can be tested without the app,
  and the action still appears in the palette and as `rex do agent_inspect`.
- `rex block inspect B` needs `-s SESSION` for a block in another session,
  even with a full block ID.

## Manual checks (L4, by hand)

| Step | Result |
|---|---|
| 2f App draws a minimum pane size | **Pass.** Measured with `stty size` in a probe pane beside this agent's own pane: at a ratio of 0.9, 0.99 and 0.999 it stayed at 20 columns, and at 0.999 vertical at 5 rows. Hidden panes behind a zoom keep their size. |
| 5a Rex.app restart | **Pass**, from what was already on this Mac (see the matrix). It wasn't restarted on purpose for this spike. |
| 4e Rex.app keyboard fires `ctrl+alt+i` | **Pending.** It needs the snippet in the user's own `~/.config/rex/init.lua`. Install it, run `rex config reload`, press the key in a pane that reports a session, and check `~/.config/agent/state.json`. |

Rex.app's Remote Control setting was off, so the app couldn't be switched to
the test session from the CLI. Turning it on isn't needed for any of the above.

## Follow-ups for #45 (Phase 9) and Phase 5

- `TestWorkspacePlan_Golden` should generate the commands in "Worked examples"
  (`rex new` / `rex split --ratio` / `rex api call session.resize_pane`), not
  `rex resize`.
- `agent workspace up` reuses the session labelled `agent` if it exists, and
  otherwise builds it and applies `layout.json`.
- `layout.json` stores the tree by **pane label**, direction and ratio, plus
  `collapsed: [labels]` and `zoomed: label`. Split IDs aren't stable across
  collapse and expand.
- `agent sessions`, `agent timeline` and `agent ontology` emit the
  `agent/inspect` OSC 7501 record whenever their session (or highlighted row)
  changes.
- `deploy/rex/init.lua` starts from [`s4-init.lua`](s4-init.lua). Rerun
  `deploy/rex/s4-check.sh` on the Mac after every Rex upgrade. It fails if a behaviour above changes, and prints a NOTE
  if `rex resize` starts working (2a).
