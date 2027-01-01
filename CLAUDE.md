# claude-squad (WebNaresh fork)

Personal fork of `smtg-ai/claude-squad`: a Go + tmux terminal UI that runs many Claude Code agents in one window. Being extended for a GitHub-issue → agent → single-PR workflow driven by `gai`.

- **What to build and why**: `docs/fork-requirements.md`. Read it before any feature work.
- **Hard limits**: terminal only (no Electron/web), uses the local logged-in `claude` CLI, PR/commit text via `gai` (local Ollama), never merge PRs.

## Code map

- `app/app.go` — TUI layout, key handling. `ui/` — list, preview, diff, tabbed window, overlays.
- `session/instance.go` — agent lifecycle (`Start`, statuses `Running`/`Ready`/`Paused`). `session/git/` — worktrees + diff. `session/tmux/` — tmux sessions.
- `session/accounts.go` — saved Claude logins (`cs account add|list|use|remove`) and the switch on a usage limit (`app/limitresume.go`). Why and past bugs: `docs/issue-log.md` ("Switch Claude account").
- `daemon/daemon.go` — background loop (auto-yes today; issue polling goes here).
- `config/config.go`, `config/state.go` — saved settings and instance state.
- `session/whatsapp/` — WhatsApp linked device (QR, send, read, drafts), owned by the issue runner; window `app/whatsapppanel.go`, CLI `whatsappcmd.go`; `cs transcribe <file>` (`transcribecmd.go`) is the same voice pipeline for any audio/video, used by every Claude session (`~/.claude/docs/transcription.md`). Why and what's next: `docs/fork-requirements.md` → WhatsApp.
- `session/whatsapp/whenlive.go` — "message them once it is live" (`cs whatsapp when-live`): sent or drafted when the PR is merged and deployed, no follow-up issue.
- `session/whatsapp/campaign.go` — marketing follow-up that sends on its own (`cs whatsapp campaign`), off by default; rules in `docs/fork-requirements.md` → WhatsApp "Campaign".
- `session/whatsapp/teach.go` — `cs teach "…"`: rules in plain words that every WhatsApp reply AI follows; `cs teach try` previews a reply.
- `session/whatsapp/weekreview.go` — every Monday: AI replies that went wrong become one issue per project, fixed through a PR (`cs whatsapp review`); replies keep a copy of the playbook until it closes.
- `session/whatsapp/calendar.go` — replies never promise a call; a CALL (last option) books a task for the developer (Google Calendar or a WhatsApp add-link). Setup: `docs/google-calendar-connect.md`.
- `session/siblings.go`, `app/siblings.go` — copies of one repo opened as two projects ("practice-stack copy"): each its own branch/PR, no shared issues, Claude stays in its folder. Why: `docs/issue-log.md` ("A copied project").
- `remote/`, `remotecmd.go` — `cs remote <host>`: use this cs from another Mac over ssh/Tailscale (image paste, copy, open, reconnect). Copy and open must go through `remote.CopyText` / `remote.Open…`, never `pbcopy`/`open` directly. Setup and design: `docs/remote-access.md`.
- `app/menubar.go`, `menubar/main.swift` — Mac menu bar item showing sessions that wait for you (`cs --install-menubar`). Why: `docs/fork-requirements.md` §6.
- `ui/projecttabs.go` — project tab row. `session/external.go` — Claude sessions started outside cs (launcher: `scripts/claude-tmux`, symlinked as `~/.claude-squad/bin/claude`).

## Build / test

- Run: `cs` is `~/.local/bin/cs`, a launcher that rebuilds this repo into `~/.local/bin/cs-fork` on every start, then runs it. No manual install step. A failed build falls back to the last good binary; the error is in `~/.local/bin/cs-fork.build.log`. `claude-squad` is a symlink to the same launcher; the brew version is uninstalled. A running cs also updates itself: every 3s it checks the Go sources, rebuilds when they changed, and restarts in place from the main screen (`app/selfupdate.go`). No server or watcher process.
- Test: `go test ./...`
- **User reports a problem → search `docs/issue-log.md` first** (it may have come back); after the fix, add or update its entry.
- Debugging what the user saw: read `~/.claude-squad/activity.log` (what cs did and why) and `~/.claude-squad/keys.log` (key timing). Both are privacy-safe (no typed text).
- Tiles, mouse, selection: read `docs/tiles-mouse-debugging.md` before touching them. It covers past regressions (selection, half-empty tiles), how to debug them, and the check list to run before saying done.
- Live tests: run a temp binary with `CLAUDE_SQUAD_HOME=<temp>` on a separate tmux socket (`tmux -L cstest`), and set up repos with `git -C` (never `cd`: the user's zsh starts gai-watch, which commits staged files). `claude agents` is NOT isolated: the test cs lists the user's real sessions. Before any destructive key (Enter on a view-only session = move, `y` on a confirm, `D`), check from the screen that the selected row is the test's own session. A test once moved the user's real session this way.

## Git

- `origin` = WebNaresh/claude-squad (push here), `upstream` = smtg-ai/claude-squad (pull fixes only, never push).
