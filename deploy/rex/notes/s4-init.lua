-- Spike S4 (issue #7) prototype of the deploy/rex/init.lua snippet for #45.
-- Checked by deploy/rex/s4-check.sh (and `rex config check`). The real
-- snippet is written in Phase 9, from this one and deploy/rex/notes/rex-spike.md.
--
-- Users add it to ~/.config/rex/init.lua (or require it from there) and run
-- `rex config reload`.

local TERMINAL = "com.superlogical.terminal"
-- rex.exec looks up programs on the server's PATH, and the Mac app's bundled
-- server doesn't read the shell's startup files, so name the binary in full.
local AGENT = os.getenv("AGENT_BIN") or (os.getenv("HOME") .. "/.local/bin/agent")

-- Which agent session a pane is showing. `agent sessions` (the highlighted
-- row), `agent timeline` and `agent ontology` report it as an OSC 7501
-- program-status record:  ESC ] 7501 ; id=agent/inspect:state=idle:app=agent:title=<base64 id> ESC \
-- Rex keeps the latest record per pane and gives it back decoded.
local function session_in_block(block_id)
  local st, err = rex.block.call(TERMINAL, "program_status", { block_id = block_id })
  if st == nil then return nil, err end
  for _, r in ipairs(st.records or {}) do
    if r.id == "agent/inspect" and r.title and r.title ~= "" then return r.title end
  end
  return nil, "no agent session reported by this pane"
end

rex.action{
  name = "agent_inspect",
  title = "Agent: Inspect Session in This Pane",
  description = "Run `agent inspect <id>` for the session the focused pane shows.",
  args = { block_id = "string?" },
  run = function(ctx, args)
    local block = args.block_id or ctx.block_id
    local id, err = session_in_block(block)
    if id == nil then error(err, 0) end
    local r, xerr = rex.exec({ AGENT, "inspect", id }, { timeout = 5 })
    if r == nil then error(xerr, 0) end
    if not r.ok then error(r.stderr ~= "" and r.stderr or ("agent inspect exited " .. r.code), 0) end
    return { inspected = id, block_id = block }
  end,
}

-- Bound to a function, not to the action's name: the server runs function
-- bindings for any client (client.key), so the binding is testable without
-- Rex.app. It uses the focused pane; Rex has no "pane under the mouse".
rex.bind("ctrl+alt+i", function(ctx, ev)
  local ok, err = pcall(rex.invoke, "agent_inspect", {})
  if not ok then rex.log("warn", "agent_inspect: " .. tostring(err)) end
  return true
end)

-- Bring the client panes back after a Rex *server* restart. The server
-- restores the layout by itself but starts plain shells in each pane; a detect
-- rule restarts these exact command lines (no flags) in their place.
rex.set("resume.trust.agent", {
  command = { "agent", { "chat", "sessions", "timeline", "ontology" } },
  detect = true,
})
