# deploy/rex

Rex workspace launcher and the `init.lua` keybinding snippet for the local
Mac client. Written and linted on the Pi, run on the Mac.

Populated by Phase 9 (issue #45). For now:

- [`notes/rex-spike.md`](notes/rex-spike.md): spike S4 (#7) findings, the
  capability matrix the launcher is designed from.
- [`notes/s4-init.lua`](notes/s4-init.lua): prototype of the `init.lua`
  snippet (inspect keybinding and resume rule).
- [`s4-check.sh`](s4-check.sh): the scripted L4 checklist. Run it on the Mac
  after a Rex upgrade. It uses a throwaway Rex server and never touches yours.
