# Issue log

Every problem the user reported with cs, how it was fixed, and what guards it.
**Before fixing a reported problem, search this file** (symptom words, file
names). If it is here, it came back: find out why the guard missed it, fix the
root cause, and add a "Came back" line to the entry instead of a new entry.
After every fix, add or update an entry.

Entry format: what the user saw → cause → fix → guard (test or log line) → files.

## Display

### Hindi text in one tile shifts borders and other tiles sideways
- **Saw (2026-11-01):** on rows with Hindi in the left tile, the tile borders moved a few columns and the tiles to the right moved with them, cutting text at the screen edge ("then sa").
- **Cause:** cs and Terminal.app count Devanagari mark widths differently, so the row drew wider than cs measured.
- **Fix:** tile lines with non-ASCII text end with an absolute column move, so padding, border and the next tile start in the right place (`pinLineEnd`, `ui/grid.go`). The few Hindi letters past the tile edge are hidden. The spaced-out letters are how Terminal.app draws Hindi; cs can't change that.
- **Guard:** `TestHindiRowsKeepBordersAligned`, `TestPinLineEndLeavesASCIIAlone` (`ui/grid_tile_test.go`), `TestPlaceOverlayKeepsDialogOnPinnedRow` (`ui/overlay/columnmove_test.go`).

### Doubled lines after cs updated itself
- **Saw:** after a self-update, "Source Control" twice, tile bottoms repeated, the tab row cutting into the tiles, a key-bar line missing.
- **Cause:** the new process drew without the alternate screen ("inline") over the old picture; every update shifted the picture and left stray lines.
- **Fix:** always enter the alternate screen; the first frame drawn is the previous process's saved screen (`app/frame.go`), so the switch is one frame.
- **Guard:** the live tmux test of 3 updates in a row (count "Source Control" = 1, 50/50 rows). No unit test.
- **Files:** `app/app.go` (Run), `app/frame.go`, `restart_unix.go`.

### "Loading your sessions…" / black flash on update
- **Saw:** a loading screen or a black flash every time cs updated.
- **Cause:** readiness took more than 4s on a busy Mac; re-entering the alternate screen cleared it.
- **Fix:** the saved frame stays until the first grid capture is ready (20s cap).
- **Guard:** activity.log line "ready after … (saved screen shown meanwhile: true)".
- **Files:** `app/app.go` (view), `app/frame.go`.

### Tile corners out of line
- **Saw:** each tile's top-right corner pushed one column right of the tile below.
- **Cause:** the title-in-border line was one column wider than the tile.
- **Guard:** `TestRenderTileWidth`, `TestBoxWidths` (`ui/grid_tile_test.go`).
- **Came back (2026-12-30): tiles drawn over each other.** The badge "⚠ same conversation open in 2 tiles · close one" had no short form and nothing capped the tags, so the top border outgrew the tile, the name was cut to nothing and every tile to the right shifted. The old test set no stage, model or run time. Now the tags give way in order (state, model's [1m], run time, model) and are cut as a last resort; a narrow tile says "⚠ open twice" and keeps its name and issue number. Guard: `TestRenderTileWidthWithTags` (every width 12–120), `TestDupTileKeepsItsName`.

### Key hints wrapping onto a second line
- **Saw:** the issue picker's hints wrapped, "esc cancel" missing.
- **Cause:** `KeyRow` appended an overflow hint without checking the width.
- **Guard:** `TestKeyRowFits`, `TestKeyBarKeepsHelpKey`.

### Navy background, harsh dark-green diff blocks
- **Saw:** the terminal's navy background showed through; Claude's diffs in tiles were saturated dark green/red. Wanted the VS Code terminal look.
- **Fix:** cs paints its own background (#1f1f1f, VS Code Dark Modern) and maps 256-colour diff backgrounds 22/28/52/88 to Claude's softer true colours (`app/background.go`); accent #0078d4.
- **Guard:** `TestOnBlack`, `TestSofterDiffColours`.

### /stage status not visible on the tile, and cleared too soon
- **Saw:** the `#N ✓ done · close session` badge was cut off in the tile footer, and it reset on the next message.
- **Fix:** the tile border shows the /stage step (`session/stagephase.go`). The status-line hook also writes `<session>.stagelast`, never cleared, only replaced by the next /stage.
- **Guard:** `TestStagePhaseKeepsLast`; hook lifecycle check (fake session through /stage → add → stop → prompt).
- **Files:** `session/stagephase.go`, `~/.claude/hooks/session-state.sh` (shared with the team).
- **Came back (2026-11-04): the ⏱ run time vanished while staging.** On a 47-column tile, `⋯ staging`, `opus[1m]` and a two-digit-minute time (`1h 44m`) came to one cell over the limit, and the time is the first thing dropped. Fix: the run time and the model both stay; when tight the stage tag shortens (`✓ DONE`, `⋯ stage`, `📖 guide`), then the model loses `[1m]` (`RenderTile`, `stageShort`, `ui/grid.go`). On a selected 47-column tile the top `◀ SELECTED` took the name and the time, leaving an empty colour box: it now shows only when the name keeps its room, and the bottom border still says SELECTED. Hiding the model instead was wrong: the user reads both. Guard: `TestTileAgeAndModelDuringStage`, every stage, selected and not, widest time and model.
### Issue tile text running off the right edge
- **Saw:** an issue tile (#2866) cut every line at the right border ("Issue comment: I posted an update saying the whole fix is now i"); the rest could not be seen.
- **Cause:** a queued issue session was fitted to its tile (65x30), then `StartIssueSession` killed it and made a new one at 200x50 under the same name. cs fits a name only once (`needsFit`), so it never resized the new one. activity.log: `resize … to 65x30 (tile)` then `half-empty tile … dropped=49` (a 50-row pane).
- **Fix:** the replacement session takes the queued session's size (`tmux display-message -t =name:`; the trailing `:` is needed, `=name` alone prints nothing). Same hole on Recently closed → reopen (new session, same name, 200x50): cs now forgets a name's fit when its session goes away (`logSessionChanges`, `app/app.go`).
- **Guard:** none automatic; `tmux list-panes -a -F '#{session_name} #{window_width}x#{window_height}'` shows any tile still at 200x50.
- **Files:** `session/issues.go` (StartIssueSession), `app/app.go`.

### Full-screen session stuck small, dots around it (2026-10-31)
- **Saw:** glitchgrab #617 opened full screen in a 271x66 terminal but drew at 203x60; the area right of and below it was filled with tmux dots.
- **Cause:** `tmux resize-window` (every tile fit) also sets the window to `window-size manual`, so a client that attaches later no longer resizes it. `Attach` kept the tile's size. activity.log: `resize cc_glitchgrab_i617 to 203x60 (tile)`.
- **Fix:** `ExternalSession.Attach` sets `window-size latest` before attaching and resizes back to the tile's size on detach, so `needsFit`'s record stays true.
- **Guard:** none automatic; `tmux list-clients -F '#{session_name} #{client_width}x#{client_height}'` against `list-panes -a` shows any mismatch. `csterm_*` docks are pinned the same way; their Terminal tab attach path is not changed.
- **Files:** `session/external.go` (Attach).

### Issue tile closing and starting again in a loop
- **Saw (2026-10-29):** glitchgrab #720's tile ran gai to "→ Creating PR…", vanished, came back and did it again, every ~20s.
- **Cause:** gai stopped at `gh pr create` (no open PR right after #713 was merged). Its tmux session closed with the error, so nobody saw it, and the runner treated the issue as free again and started it straight away: 60 starts from 11:40 to 12:01. It then worked on its own (PR #721 at 12:01:32), so gai's exact error wasn't seen.
- **Fix:** issue sessions keep their pane when gai exits (`remain-on-exit`), so the tile shows what gai said and still counts as busy. The runner logs gai's last lines ("its tile keeps what gai said: …") and doesn't start that issue again for 30 min after you close the tile (`gaiFailed`, `app/issuesdaemon.go`; `PaneDead`, `session/issues.go`). The issue picker's queue checks `PaneDead` too (`app/issues.go`). Once Claude works in the tile, remain-on-exit goes off again (`KeepOnExit`), so quitting Claude still closes the session.
- **Guard:** live, a failing command on `tmux -L cstest` with remain-on-exit kept its error on screen, `pane_dead`=1.

### Runner started issues a just-merged PR had closed (2026-11-14)
- **Saw:** practice-stack: right after PR #3244 merged (19:27:36 IST), 8 tiles opened on #3238–#3246, every Claude said "already fixed, released, no code change", and gai put all 8 on a new empty PR #3254.
- **Cause:** a race on GitHub's side. The list read at 19:27:45 no longer had #3244 as an open PR, and GitHub hadn't yet closed its issues (closed 19:27:41–53) or listed them on the merged PR. For those seconds they looked open and free ("PR #0 … 14 issue(s) to start"). At 19:28:03 the runner queued 8 of them from that list and started them one by one, never asking again.
- **Fix:** (1) after a project's own PR goes away, a new batch waits `prSettle` (2 min); the log says "its PR closed … ago; new batch waits". (2) Right before gai starts each queued issue, the runner asks GitHub whether it is still open (`session.IssueClosed`). A closed issue, or no answer, isn't started, and its "queued" tile is closed (`CloseQueuedIssue`). activity.log: "not starting #N …" (`app/issuesdaemon.go`).
- **Not covered:** an issue closed by hand while gai is already running in its tile.

### Dead issue tile blank, only "Pane is dead" (2026-11-04)
- **Saw:** abhyaiska #1103 and #1105 tiles: empty, with just `Pane is dead (status 1, …)` at the bottom. activity.log's "its tile keeps what gai said:" was empty for #1103.
- **Cause:** gai's pane was 50 rows when it exited; tmux wrote "Pane is dead" on row 50. cs then shrank the pane to its 29-row tile and tmux pushed the top 21 rows (gai's error with them) into the scroll-back. The real errors were network blips: #1103 `gh auth status` failed offline, which gai reports as "gh CLI not authenticated" (gh was logged in); #1105 `TLS handshake timeout` on the PR-body GraphQL write.
- **Fix:** `deadPaneContent`/`compactDead` (`app/grid.go`): a tile whose screen is blank above "Pane is dead" is rebuilt from the scroll-back with the gap dropped. The runner's log reads the scroll-back too (`PaneHistory`, `session/issues.go`).
- **Guard:** `TestCompactDead`; live, both real panes showed gai's full output and error.
- **Came back (2026-11-14): practice-stack #2944 blank tile, stuck 2 hours.** gai's login check couldn't reach GitHub at 10:06 (`GitHub unreachable — retry 3/3`, `error: could not reach GitHub (gh is logged in)`); Claude never started, no work lost. Two cs gaps: (1) in the 47-col tile tmux wrapped "Pane is dead (status 1, … 202" / "6)", so the last row didn't start with "Pane is dead" and the scroll-back rebuild was skipped: blank tile. (2) gai's own wording isn't gh's, so `gaiNetworkErr` didn't match and the runner never closed the tile; an open tile counts as busy. Fix: `deadLineAt` (`app/grid.go`) finds the dead line within the last 3 rows, used by `deadPaneContent`, `compactDead` and `gaiLastWords`; `gaiNetworkErr` also matches `could not reach github|github unreachable`. Guard: `TestCompactDead` wrapped case, `TestGaiCanRetryUnreachable`; live, after the self-update the tile showed the error and the runner closed and restarted #2944 at 12:12.

### Issue tile dead: "No commits between main and dev" (2026-10-31)
- **Saw:** glitchgrab #747, #750 and #715 stopped before Claude started, each soon after a PR was merged: `pull request create failed: GraphQL: No commits between main and dev`. Closing the tile and starting again worked, through the "Create an empty commit" question.
- **Cause:** a gai bug, not cs. Standing on `main` with an old `dev`, gai counted `dev`'s squash-merged commits, so it decided no empty commit was needed. It then moved `dev` onto `main` (added in gai-tools #74), leaving nothing to open a PR with. The move itself is why the second try worked.
- **Fix:** `gai pr` works out before counting whether the branch will be moved, and counts HEAD if so. `dev` gets its empty commit on the first try.
- **Guard:** temp repo with a fake `gh`, on `main` with a squash-merged `dev`: failed with the same error before, opens the PR after. activity.log: `gai issue #N stopped before Claude started`.
- **Files:** `gai` (gai-tools repo).

### Session limit stuck at 6 (2026-11-05)
- **Saw:** the strip read 8/6 running. The user wants 8 on busy days and 6 on others, for one project or for all, and had no way to set it.
- **Cause:** `autoMaxSessions` was a constant; the 8 were sessions started by hand. Nothing was broken.
- **Fix:** issue picker: `+`/`-` change the limit (1 to 12), `g` switches between this project and all projects. A project at the all-projects number drops its own and follows it. Saved in `~/.claude-squad/session-limits.json`, read by the window and the background runner. Lowering closes nothing.
- **Guard:** `TestSessionLimitOrder`, `TestSessionLimitStep`, `TestAutoLoopUsesTheLimit`, `TestPickerLimitKeys`; live in a test cs. activity.log: `session limit: <project> now N`. `autoHome` sets `CLAUDE_SQUAD_HOME`: without it a test wrote the user's real limits file.
- **Files:** `app/sessionlimit.go`, `app/issues.go`, `app/autoissues.go`, `app/issuesdaemon.go`, `app/progress.go`, `ui/issuepicker.go`.
- **Came back (same day): set to 8, the 8th slot stayed empty.** Not the limit: PR #3073 was at 15 of 15, and that reason showed once in the message line (activity.log: `PR #3073 has 15 issues (the limit)`). Fix: the strip keeps saying it beside the count, `7/8 running (PR full: merge it to start more)`, only while a slot is free, the PR has no room and auto is on (`prFull`, `app/progress.go`). Guard: `TestStripSaysWhyASlotIsEmpty`.

### Two PRs for one branch after a merge (2026-11-05)
- **Saw:** practise_stack had #3072 and #3073, both `dev → main`, right after #3068 was merged. #3072 had no issues, and #3029's tile sat at gai's "Multiple open PRs — select one".
- **Cause:** the background runner started #3022 while the window's ⌥N queue started #3028. Each runs one gai at a time, but only within itself. Both found no open PR and called `gh pr create` in the same second, and `gai pr` took no lock there, so GitHub's "already exists" refusal never fired. #3029 stalled for a second reason: since gai's list gained its last row, "Create a new PR" (gai-tools #80), the pane's last line no longer looked like a list row, so neither runner reached its PR pick. Any "Multiple open PRs" question sat until the 5-minute timeout.
- **Fix:** `gh pr create` runs under a lock per repo, branch and base (`_gai_pr_lock`). The second run waits, is refused and reuses the first PR. The two starters still run side by side; only the PR step is taken in turn. `gaiListLine` counts the "Create a new PR" row, in both runners.
- **Guard:** two parallel `gai pr` from two clones with a fake `gh` that has a check-then-create gap: 2 PRs in 3 of 3 runs before, 1 PR in every run after, no lock left behind. Screen line: `Another gai is writing the PR for 'dev' — waiting for it…`. `TestGaiListLine`; activity.log: `picked PR #N`.
- **Files:** `gai`, `CLAUDE.md`, `CHANGELOG.md`, `docs/usage.md` (gai-tools repo); `app/issues.go`, `app/issuesdaemon.go`.

### Issue tile dead at "Fetching #N context…"
- **Saw (2026-10-30):** practise_stack #2906's tile ended with `dial tcp 20.207.73.85:443: i/o timeout`, `error: could not fetch issue #2906`, `Pane is dead (status 1)`. PR steps had already worked; Claude never started.
- **Cause:** a network blip on gai's last `gh issue view`. gai tried once and gave up, so the whole run was lost. The tile stayed dead as designed (see "Issue tile closing and starting again in a loop").
- **Fix:** `_gai_gh_read` in gai-tools `gai` tries reads up to 4 times, waiting 5s/10s/15s between, plus gh's own timeouts, on network errors only; "not found" still fails at once. Used for the issue context, labels, open PR list and PR view. A longer outage ends with the runner closing the dead tile and starting the issue again (see the 2026-11-04 entry below).
- **Came back (2026-11-04): #2987 died twice during a GitHub incident (Pull Requests, Issues; from 15:19 IST).** `gh` said `non-200 OK status code: 502 Bad Gateway`. The retry filter only knew `HTTP 50[234]`, so this wording counted as permanent and the first try killed the tile. Fix: the filter also matches `status code: 50[234]` (gai-tools `gai`, `_gai_gh_read`). Checked with a fake `gh` giving the same text: 1 try and failed before, 3 tries and worked after, 4 tries and a clean stop when it stays down. Limit: the retries last 30s, so a longer outage still ends in a dead tile.
- **Came back (2026-11-04): dead tile hid its error and blocked the issue.** `#2987`'s tile stayed dead 1.5 hours after GitHub recovered, because an open tile counts as busy, and after a wheel scroll it said "Nothing on screen yet" (scrolled onto the blank rows of the dead pane). Fix: `captureTile` shows the dead pane's history when scrolled onto blank rows (`deadPaneHistory`, `app/grid.go`); the runner closes an issue tile whose gai died on a GitHub or network error (`closeNetworkDeadTile`, `app/issuesdaemon.go`; its `gaiNetworkErr` list mirrors `_gai_gh_read`), and the 30-min wait still applies. Other errors (login, a PR gai can't create, Ollama down) stay on screen for the user, and so does a tile whose gai already printed `✓ Attached`, because the runner skips issues on a PR and closing would lose it (`gaiCanRetry`). Before closing it asks GitHub (`issueNotOnPR`): `#2987` went onto PR #3060 during `#2974`'s gai run after its tile died, the first build closed the tile anyway, and the issue had no session until started by hand. A tile on a PR, or with GitHub not answering, stays open. In projects with auto off nothing is closed.
- **Came back (2026-11-18): practise_stack #3327 died after `✓ Attached #3327 to PR #3329`.** The PR body write (`gh pr edit`) hit `net/http: TLS handshake timeout`; gai ran under `set -e` and the write had no retry, so Claude never started. The tile was kept by design (attached issues are skipped by the runner), so the issue sat on the PR with no session. Fix: (1) gai-tools `gai`, `_gai_pr_write`: the edit goes through `_gai_gh_read` (4 tries on network errors); if the rewrite still fails it warns and goes on to the Claude session, since the issue is already attached (the attach write still stops the run). (2) cs: a dead tile that shows `✓ Attached` and a network error, whose issue GitHub lists on a PR, is taken off the PR in the background with `gai issue N --remove` (`detachDeadTile`, `removeFromPR`, `app/issuesdaemon.go`, `app/unlink.go`). Once GitHub shows it off, the tile closes and the runner starts the issue again (after the usual 30-min wait). A removal that fails is tried again at the next 5-min check. Guard: `TestDeadAfterAttachComesOffPR`; fake `gh` whose `pr edit` times out: rewrite warns and carries on after 4 tries, attach stops.
- **Guard:** fake `gh` run: flaky recovers on try 3, down fails after 4, not-found fails after 1.
- **Same words, other cause (2026-10-30):** #2914 ended with `Could not resolve to an issue` then `could not fetch issue`: it was deleted on GitHub while gai ran (`gh api repos/<repo>/issues/<n>` gives 410). Not a network problem; `gai issue <n> --remove` clears its dead `Closes` line.
- **Files:** `gai` (gai-tools repo).

### Issue tile stuck on "Nothing on screen yet"
- **Saw:** queued issue tiles (#2853, #2855) never started; blank forever.
- **Cause:** a queued issue was started with `tmux respawn-pane -k`, which failed on macOS (`fork failed: Device not configured`) after killing the queued screen, leaving a pane with no process (`pane_pid -1`). The queued flag was already cleared, so cs never retried. Respawning that pane again segfaults tmux 3.7c (`input_free` in `spawn_pane`) and kills every session: never run `respawn-pane` on a `pane_pid -1` pane; `kill-session` it.
- **Fix:** `StartIssueSession` (`session/issues.go`) kills the queued session and opens a new one with `new-session`, retried 3 times.
- **Guard:** activity.log "could not start #N … respawn pane failed" no longer possible; "could not start issue #N" means new-session failed 3 times.

### Half-empty tiles (text at the top, blank below)
- **Causes:** inline Claude after its window grew; captured right after a resize; caught mid-redraw; a background session whose own size is smaller (not fixable from cs).
- **Fix:** `fillFromHistory`, 150ms wait after a resize, re-capture when much emptier (`app/grid.go`). Details in `docs/tiles-mouse-debugging.md`.
- **Guard:** activity.log "half-empty tile NAME: text in R of H rows".

### All sessions in one row of tall narrow strips
- **Saw:** 7 sessions on a wide screen (small font) as 7 strips ~45 columns wide and the full height; "why isn't it a grid".
- **Cause:** the layout took as many columns as fit at 40 wide, so rows stayed at 1 until columns ran out.
- **Fix:** `balancedLayout` (`ui/grid.go`) tries every columns × rows that shows all tiles and picks the tile shape closest to 2:1 columns:rows (about square on screen), with a cost for each empty slot. 7 → 4+3, 4 → 2×2, 12 → 4×3. Paging only when nothing fits.
- **Guard:** `TestGridLayoutBalanced` (`ui/grid_layout_test.go`).

## Input and mouse

### Clicks hit the wrong tile
- **Saw:** (found in review) clicks after Source Control got a border.
- **Cause:** the grid was located by the first "╭" corner on screen, which became Source Control's.
- **Fix:** the grid position is computed from the layout (`app/mouseclick.go`).
- **Guard:** `TestHitGridSkipsSourceControl`.

### File paths in tiles can't be opened
- **Saw:** a scratchpad path wrapped over 3 lines; no way to open or copy it.
- **Fix:** clicking a path opens it (VS Code, else the default editor; folders in Finder). Wrapped rows are joined (`app/openpath.go`).
- **Guard:** `TestPathAtWrapped`, `TestPathAtRelative`, `TestPathAtSentImages`.
- **Came back (2026-10-02):** clicking a sent image (`[image] …/before-booking-details.png`) opened its parent folder. Claude prints the file size at the right edge of the wrapped path ("(283.9K" … "B)") and labels it `[image]`; joining the rows glued those into the path, and two files listed back to back joined into one. The guard only tested a plain wrapped path. Fix: `wrapRow` cuts the size and label before joining; the path finder moves past a path that ends above the click; the path under the click is checked before the image-name match; images open in Preview (or the image page if Claude sent them).

### Clicking an image or its folder opened Finder / Preview, not a web page
- **Saw (2026-10-13):** clicking an image path (or its scratchpad folder) in a tile opened Finder; the user wants the HTML page.
- **Cause:** only files in the session's sent list went to the gallery page. Any other image went to `open` (Preview) and folders to Finder.
- **Fix:** `openPath` now opens any image on a one-image page, and a folder that holds images (two levels deep, newest first) on a page of them. Only an empty folder or a PDF still uses `open` (`openFilesPage`, `imagesIn` in `app/gallery.go`).
- **Guard:** `TestImagesIn`.

### PR in the status bar didn't say whether its checks pass
- **Asked (2026-10-13):** the bottom row showed only "PR #593"; the user had to open the browser to see if CI passed or was still running, and wanted it live.
- **Fix:** the PR segment now carries the checks: green "✓ 5/5 checks", red "✗ 1 failed", amber "● 2 of 5 running". Read from `gh pr view --json statusCheckRollup`, re-read every 10s for the active project (`checkLabel`, `prRefreshEvery` in `app/statusbar.go`; `PullRequest.CheckSummary` in `session/git/sync.go`). Clicking it still opens the PR. A ↻ button to its right re-reads the PR and checks at once (`refreshPRNow`); it shows ⟳ while loading.
- **Guard:** `TestCheckLabel`.

### Behind the remote (↓3) but no way to pull from cs
- **Saw (2026-10-13):** glitchgrab showed `↓3 ↑0`; clicking it only offered a push ("nothing to push"), so the user couldn't pull.
- **Fix:** the bar has two buttons: `↓N` pulls (`git pull --ff-only`, after a confirm; shows ⟳ pulling…), `↑N` pushes. A diverged or dirty branch shows git's own refusal (`git.Pull`, `pullProject` in `app/statusbar.go`).
- **Note:** the counts come from the last fetch; a pull fetches first. A terminal "Already up to date" in another folder does not change the project root's count.
- **Guard:** none yet (needs a git remote fixture).

### Which model is each session running? (gai model: labels)
- **Asked (2026-10-07, via glitchgrab#576):** gai now starts issue sessions with `--model sonnet` / `--model 'opus[1m]'` from the issue's `model:` label; the user wants to see that per session.
- **Fix:** every Claude tile's header shows a small model tag before its status: sonnet (green), opus (purple), others grey, with `[1m]` when the process was started with `--model …[1m]`. The model comes from the latest reply in the session's transcript ("model":"claude-sonnet-5-5"); before the first reply, from the process's `--model` argument (`session.AgentModel`; the pid is found in `~/.claude/sessions/*.json`).
- **Guard:** `TestShortModel`.

### Clicking a sent image opened a Finder folder
- **Saw (2026-10-07):** in #2337, clicking the "› [image] /private/tmp/…/d9c6d7c1-…-8c2b2aa13b0" line opened Finder on the project's scratchpad parent (a list of session folders), not the screenshot.
- **Cause:** the tile is narrower than the session's screen, so the line was cut before the file name. The path click takes the longest part that exists (a parent folder), and the match by file name had no file name to match.
- **Fix:** when a click resolves to a folder on a "›" sent-file line, the cut text is matched against the start of the files the session sent. Several with the same start (before and after in one folder) are told apart by the line's place in the list. The image page opens on that file (`cutImageAt`, `app/mouseclick.go`).
- **Guard:** `TestCutImageAt`; activity.log "clicked a cut-off image path".

### Clicking a sent image opened a page of random images
- **Saw (2026-10-27):** in practice-stack #2811, clicking a "› [image] /private/tmp/…" line opened "images Claude sent" with 200 images of the whole project, not the clicked one.
- **Cause:** two gaps in path joining. The size tail was glued to the path with no space ("…-8871-70B)"), so it wasn't cut and broke the path there; and the file name had spaces ("Settings sub-menu scroll spy (#2811) … (failed).png"), which the path match stops at. The click resolved to the project's tmp folder, and a folder opens as a page of every image under it.
- **Fix:** `sizeTailRe` also cuts a glued "B)"; after the longest existing folder, `descend` walks on into the entry whose name comes next in the text, comparing without spaces (`app/openpath.go`).
- **Guard:** `TestPathAtGluedSizeAndSpacedName`.

### Wheel scrolling recalled Claude's prompt history / didn't scroll
- **Saw:** the wheel typed old prompts; `claude attach` tiles didn't scroll; slow wheel notches leaked as arrow keys.
- **Fix:** burst detection (10ms gap, 300ms sticky window); SGR wheel events to alternate-screen panes, tmux copy-mode otherwise (`app/livepane.go`).
- **Guard:** `app/livepane_test.go`; keys.log shows "wheel scroll …".
- **Came back (2026-10-13): a scrolled tile went blank at the bottom, more the further back.** Back at the live bottom it was fine. The scrolled capture took exactly the pane's rows with `-J`, which joins history lines wrapped when the window was wider, so 54 rows came back as 35 lines (100 back) or 28 (1000 back). Now it captures from two screens higher and keeps the last pane-height lines (`CapturePaneContent`, `session/tmux/tmux.go`). The cursor block also showed in the middle of old text while scrolled; it is no longer drawn then (`app/grid.go`).
- **Guard:** `TestScrolledCaptureFillsTile` (live, private tmux server; old code: 8 of 20 rows).
- **Came back (2026-11-14): a view-only tile didn't scroll at all.** practice-stack #3008 was moved to its own terminal window (`w`), so cs showed it as "view only": cs draws the conversation itself, there is no tmux pane. The wheel only scrolls tmux panes; with no pane it returned at once (`target == ""`, `app/mouseclick.go`), so the wheel did nothing. Fix: each view-only tile keeps how far it is scrolled back (`viewScroll`, `app/viewonlyscroll.go`); the wheel moves it a line per notch, stops at the top, and the tile's status says `view only · ↑N` while scrolled. While scrolled back, new lines arriving don't move the text being read (`viewPos`). Guard: `TestViewOnlyWindow`, `TestViewOnlyWindowStaysPut`.
- **Came back (2026-11-16): scrolled up to read while Claude was writing, the text slid down to the bottom.** monthly-bill-breakup tile, scrolled back at 08:49:26 while busy. tmux counts copy mode's scroll position from the bottom, so each new line moved the view down one line; a long reply carried it all the way down. Fix: while a tile is scrolled back, each capture compares the pane's history size with the last one and scrolls copy mode up by the lines added (`scrollHold`, `scrolledRange`, `session/tmux/tmux.go`). Not covered: once history hits tmux's `history-limit` (2000) its size stops growing, so the slide comes back there. Guard: `TestScrolledViewHoldsWhileOutputGrows` (own tmux server; fails without the fix: top row "line 152" → "line 184").

### Not sure which tile is selected; focus jumps away before ⌃Space W
- **Saw (2026-10-05):** to close the tile in row 1, column 3 the user clicked it three times, because selection kept moving and the selected tile was hard to spot.
- **Cause:** auto-jump to a new question only waited for 3s without a *key*; clicks didn't count. activity.log 08:15:52: click on #2268, auto-jump to #2270 89ms later; 08:13:42 the same with #2265 → #2264. The selected tile differed only by a white frame, and long names cut off the issue number.
- **Fix:** a click counts as input. A tile picked by hand (click or arrow) holds focus for 30s (`pickHold`); a question meanwhile shows "❓ X needs you · press ! to jump there" instead of moving. When it does jump, it says "❓ moved to X". The selected tile has a white "▶" name tag and "◀ SELECTED" on its top border. Cut names keep their "#NNNN". The close question names the position: "Close X (row 1, column 3)?" (`app/grid.go`, `app/mouseclick.go`, `app/terminal.go`, `ui/grid.go`).
- **Guard:** activity.log "question …: no auto-jump, tile picked Ns ago"; `TestCutKeepingIssue` (`ui/grid_test.go`).
- **Follow-up (2026-10-13):** the label only sat on the top border, but the eye ends at the bottom right, next to Claude's own name tag above the prompt. The selected tile now carries "◀ SELECTED" on the right of its bottom border too, same size tile (`ui/grid.go` `selectedTag`; guard `TestSelectedTileBottomLabel`).

### Closing a session took /exit then exit
- **Fix:** ⌃Space W closes the selected session or terminal after a y/n question; background sessions via `claude stop` (`app/terminal.go`).
- **Guard:** live test on a throwaway terminal tile.
- **Came back (2026-10-02): closed session opens again.** ⌃Space W on a background session (whatsapp-callback-setup, d0d20006) logged "session closed" and it reappeared 20s later, twice; e1a61cd2 "closed" 4 times. `/exit` inside such a tile needed a second `exit`. Cause: cs shows background sessions through its own `claude attach` wrapper, and `claude attach` resumes a stopped session; the 10s-cached `claude agents` list still had it, so cs attached again. The guard only tested a terminal tile. Fix: `session.MarkClosed` hides the session and drops it from the cache before `claude stop`; `EnsureLive` never re-attaches a closed one; when cs's own wrapper ends (the user's `/exit`), the session is closed and stopped instead of re-attached. It shows again only when Claude reports it busy (resumed elsewhere). `CloseAttachWrappers` forgets wrappers first, so quitting cs never counts as `/exit`.
- **Guard:** `TestMarkClosedHidesUntilBusy`, `TestCloseAttachWrappersIsNotExit` (`session/closed_test.go`).

### No way to start a Claude session from cs
- **Saw:** an empty project said "run claude in the terminal"; the terminal is for dev servers.
- **Cause:** the new-session key was a plain letter, which goes to the session being typed into, so it was unreachable.
- **Fix:** ⌃Space C starts Claude in the project folder; the new tile gets focus (`newClaudeSession`, `app/terminal.go`). Shown first on the key bar and in the empty-project message.
- **Guard:** live test with `cs -p 'bash --norc'` (no real Claude started): ⌃Space C adds a focused `cc_<project>` tile.

### Ctrl+Space gives no sign of command mode (and sometimes doesn't enter it)
- **Saw:** pressing Ctrl+Space showed nothing that said "now press a command key".
- **Cause:** the only sign was the small key bar. Also, one press can arrive as two key events (keys.log 09:26:42: two `ctrl+@` 164ms apart, both "sent" to the session): the second counted as "pressed twice → send a real Ctrl+Space", which left command mode at once.
- **Fix:** a repeated ⌃Space while in command mode is ignored (only Ctrl+] twice sends itself on); a blue "⌃Space · command mode" box with every command key shows in the middle of the screen until a key or esc (`leaderMenu`, `app/leader.go`).
- **Guard:** live test: two quick ⌃Space presses keep the box up; activity.log "command key: repeated ⌃Space ignored".

### Can't select text (mouse capture on)
- **Saw:** drag did nothing after cs turned mouse capture on for image clicks; no hint how to select.
- **Cause:** while cs captures the mouse, Terminal.app's own selection is off.
- **Fix:** cs selects itself: drag inside a tile highlights that tile's text only and copies on release (`app/selection.go`). Key bar shows `drag select + copy`; help lists it; ⌃Space m turns capture off.
- **Came back (2026-10-16): copied text kept Claude's line breaks and indent.** A scratchpad path that wrapped over 3 rows pasted as 3 lines, each starting with 2 spaces. Cause: the copy took screen rows as shown. Fix: a row filled to the pane's right edge carries on into the next row, so the two are joined (no space when a word or path was cut, one space for prose), and the indent all copied lines share is dropped; code keeps its indent relative to the first line (`selectedText`, `joinWrapped`, `app/selection.go`). Guard: `TestSelectedTextJoinsWrappedRows`, `TestSelectedTextKeepsCodeIndent`; live drag on `tmux -L cstest` pasted the path as one line.
- **Came back (2026-10-22): a reply drafted as a quote pasted into WhatsApp with "▎" bars.** Claude wrote the message as markdown `> …`; Claude Code draws a `▎` (U+258E) in front of every row of it. The copy kept every bar (blank rows too), one mid-sentence where a full row was joined ("card ▎ lihila"), and a line break where a word moved down ("mi" / "▎ software": the next row's first word looked like "▎", so the word-wrap check never fired). Fix: `unquote` takes the bar out of each row before joining; its columns still count for the wrap checks (`selRow.bar`). Guard: `TestSelectedTextDropsQuoteBars`.
- **Came back (same day): a command still pasted on 2 lines.** `! printf … >` then the `.env.local` path on the next row. Claude moved the whole path down because it didn't fit after ">", so the first row stopped short of the edge and wasn't joined. Now a row also goes on into the next when the next row's first word couldn't have fit after it; rows starting with ⏺ ⎿ ❯, a bullet or "1." stay separate, and a word longer than a whole row on its own row (a path after "is:") starts a new line (`wraps`, `app/selection.go`). Guard: `TestSelectedTextJoinsWordWrappedCommand`, `TestSelectedTextKeepsListItems`; live drag pasted the command as one line.
- **Came back (2026-10-17): a WhatsApp message pasted with 2 spaces before every line but the first.** The drag started on the "H" of "Hi Chirag,", so that line had no spaces and the shared indent came out 0. Now the indent is measured on each line's whole row on screen, and only spaces left of that column are dropped (`joinWrapped`, `app/selection.go`). Guard: `TestSelectedTextDropsIndentWhenDragStartsAtText`; live drag from "Hi" to "Team PracticeStacks" pasted with no leading spaces.
- **Came back (2026-10-28): "I can select other text but not that command".** A `! /private/tmp/…/check-pgbouncer.sh` line in glitchgrab #709. activity.log: press at 19:15:57.592, release 2.6s later with no drag between, so cs took it as a click and opened the file. The terminal sent no motion events during the hold; Force Click is on (`com.apple.trackpad.forceClick` = 1), and a firm press on a path opens macOS Look Up, which swallows the drag. **Proven** by the user's next screenshot: Look Up's "No Results Found · Search with Google" popup over a yellow-highlighted `pgbouncer.sh`. Three-finger tap is off, so the firm press (Force Click) is the trigger. Real fix is the Mac setting: System Settings › Trackpad › Point & Click › "Look up & data detectors" off (or set to three-finger tap). A live drag of the same text on `tmux -L cstest` copied it as one line, so cs's selection works when the drag arrives. Fix: a press held 700ms+ without moving is no longer a click. Nothing opens, and the footer says "held without moving: nothing selected · a firm press opens macOS Look Up …" and names the setting (`heldTooLong`, `app/selection.go`, `app/mouseclick.go`). activity.log: "press held Ns without a drag". Guard: live, a 1.2s hold showed the hint, and a quick click still opened.
- **Still failing after that (same evening):** Force Click stayed on, so the drag still never arrived. Clicks do reach cs even when Look Up fires. Fix: a click (quick or held) on a `! …` command in a selected tile copies the whole command, joined across its wrapped rows; footer "copied the command · ⌘V to paste" (`commandAt`, `app/commandclick.go`). Guard: `TestCommandAtWrapped` (the #709 rows); live, a quick click and a 1.5s hold both copied it.
- **Came back (2026-10-29, practice-stack #2884): a clicked command pasted as 2 lines.** `… psql "$(…)" -f` then the `.sql` path on the next row: Claude moved the long path down to a row of its own, and the join rule "a word longer than a row on its own row starts a new line" (meant for "The file is:" + path) split the command; zsh ran the path alone ("permission denied"). Fix: a `! …` command is one shell line. A click joins every row down to a blank row, a list item or a row indented less than the `!` (`commandAt`). A drag joins rows onto a command line too (`inCommand`, `app/selection.go`). Guard: `TestCommandAtPathOnItsOwnRow` (click and drag).
- **Added (2026-10-29): output taller than the tile couldn't be copied.** A psql table in the dock: a drag stopped at the panel's top. Now dragging past a tile's (or the dock's) top or bottom edge scrolls it a line every 60ms and the selection keeps growing. Rows that scroll out are kept by laying each new picture over the rows already seen, matched by text (tiles are captured with -J and topped up from history, so a tile row isn't a pane row) (`app/dragscroll.go`). activity.log: "drag past the edge: scrolling <session>". Guard: `TestOverlayAt`, `TestDragScrollCopiesRowsOutOfView`; live, a 2.5s hold above the dock copied lines 14–60 with no gap.
- **Same day: the copied psql table had spaces inside words** ("PROPOSAL_SCH EDULE", "prop osalId"), some wrapped rows not joined back, and separate lines glued together. A shell cuts long lines at the exact column, and the screen rules were made for Claude's word wrapping. Now, when tmux wrapped any of the selected rows, the copy finds them among the pane's rows rebuilt from `capture-pane -J` and copies those lines as printed (`tmuxLines`, `app/tmuxlines.go`). Claude's own rows (tmux wrapped none) still use the screen rules. Guard: `TestLinesForShellWrap`; live, 25 rows of 120 characters in a 33-column dock copied exactly as printed.
- **Guard:** activity.log "copied a N-line selection"; check list in `docs/tiles-mouse-debugging.md`.

### Issue picker: r "doesn't refresh"

- **Seen:** pressing r in the issue picker (⌃Space N) looked like nothing happened.
- **Cause:** it did reload (`issue picker: refresh` in activity.log, `gh` answers in under 1s), but the list came back the same, and the "⟳ refreshing…" footer was on screen for less than a second, so nothing showed it worked.
- **Fix:** after a reload the footer says `✓ refreshed 12:08:14: 4 listed` plus `, N new` when issues were added (`ui/issuepicker.go` `refreshed`); activity.log logs `issue picker: loaded <project>, N issues`. Test: `TestPickerRefreshShowsResult`.
- **Came back (same day, 12:13):** footer stuck on "⟳ refreshing…" for 25s. A load took 8–25s: `gh pr list --state merged --limit 300` alone is ~7s on GitHub, then one `gh api` per issue with a merged PR ran one after another, and each extra r started another load in parallel (8 at once). Fixed: merged PRs kept per repo (`mergedCache`, session/issues.go), later loads read only the newest 30 and re-read all 300 every 30 min; merged and open lists load together; the merged-PR checks run 8 at a time; r during a load waits for it (new load only after 30s); footer counts seconds ("refreshing from GitHub… 5s"). practice-stack: 9.3s first load, then 1.8s and 2.2s, same 26 issues.

### Click on another tile did nothing; laptop at load average 225
- **Saw (2026-10-17):** clicking the left tile (#2415) left "◀ SELECTED" on the right one (#2594). The Mac crawled.
- **Cause:** not proven for the click. activity.log had no trace of it: no tile change, nothing. What was proven: cs started a server listing (`ps`, `lsof`) every 3s without waiting for the last one, and under heavy memory pressure (ffmpeg export, CI job, dev server) each `ps` took minutes. 35 were running from cs (42 more from a test cs), load average 225, UI stalls. Clicks were never logged, so a lost click couldn't be told from one that hit the already-selected tile.
- **Fix:** only one server listing runs at a time (`serversLoading`, `app/app.go`); every `ps`/`lsof` call is killed after 5s (`session.ProcOutput`); each process is listed once, not once per port. Every click on the grid now logs where it landed: `click X,Y: tile N of M, <session> (already selected=…)` or `click X,Y: no tile there (…)` (`app/mouseclick.go`). Load fell from 225 to 23 once the pile cleared.
- **Came back (same evening, after the fix): clicks still did nothing.** activity.log: the last mouse event of any kind (click, wheel, drag) was at 17:17:40; none after that, through 5 restarts, each of which turns mouse mode back on. The terminal had stopped sending mouse events (Terminal › View › Allow Mouse Reporting, ⌘R, toggles it). cs now logs `mouse: first event from the terminal this run` once per run. Images didn't open either (same cause: the click never reached cs; the grey bar on the line was Terminal's own selection). When no mouse event has come 2 minutes after cs starts, the key bar now says `⌘R clicks do nothing? turn on Terminal's mouse reporting`; the first click puts `drag select + copy` back (`mouseSilent`, `app/leader.go`).
- **Next morning, still no clicks:** 12 hours on the new build, not one `mouse:` line while keys kept working. Writing the mouse-on sequence straight to cs's tty (`printf '\033[?1002h\033[?1006h' > /dev/ttys011`) and clicking still logged nothing, so cs's own mouse mode was not the problem: Terminal itself wasn't reporting. Fix is in Terminal (View › Allow Mouse Reporting, or a new window).
- **Wheel showed old text:** with reporting off, the wheel scrolled Terminal's own history, so text from before cs (`wrote logs to …`, `^[OB`) appeared above the tiles. cs now clears Terminal's scrollback (`\x1b[3J`) at start (`app/app.go` Run), so nothing old shows.
- **Proof it was the window:** a fresh Terminal window running a 10-line read of the mouse bytes got `\E[<0;1…` on the first click, while the cs window (ttys011) never sent any, even after the mouse-on sequence was written to it. The window stays stuck: start cs in a new window.
- **The moment it stopped (17:17:40):** the last mouse event was a wheel scroll on a glitchgrab tile while the laptop was at load 225; the same second logged `UI FLOOD: key 261` (wheel bytes read as keys, sent to that tile as arrow keys). Not one mouse byte from that window after. Moved to a new window 08:59 next day: `click 94,30: tile 1 of 1` right away. What switched the old window off is not provable from cs (⌘R, or Terminal itself under the load).
- **Servers panel under load:** a killed `lsof` (5s limit) returned "nothing listens", so the Servers panel emptied. `ProcOutput` now says when it timed out; `ListServers` returns that error and the panel keeps its last list (`servers: list failed, keeping the last one` in activity.log).
- **Next time:** grep activity.log for `mouse: first event` and `click`. No `mouse:` line since the last `start` means the terminal sends nothing; a `click` line names the tile hit.

### Typing does nothing after clicking a tile
- **Saw:** clicked a tile, typed `/stage`, nothing appeared; activity.log "key send failed … exit status 1".
- **Cause 1:** the pane was still in tmux copy mode (scrolled by the wheel) after cs restarted for a build; the "scrolled" memory was lost, so keys went to copy mode ("t"/"g" fail there, reproduced on `tmux -L cstest`).
- **Cause 2:** the click landed on an `[image]` line, opened the gallery in Chrome, and Chrome took the keyboard.
- **Fix:** before typing, cs asks tmux `#{pane_in_mode}` (at most every 2s per pane) and leaves copy mode (`app/livepane.go`). A click opens an image/path only in a tile that already had focus (`app/mouseclick.go`).
- **Guard:** activity.log "typing into X: it was still scrolled back".

### Mouse reports typed into sessions (`^[[<65;345;81M`)
- **Cause:** a fast wheel burst split mid-report; bubbletea read ESC [ as alt+[ and the rest as text.
- **Fix:** `isMouseFragment` drops them (`app/selection.go`).
- **Guard:** activity.log "dropped a split mouse event".

### Session "frozen": typing, clicks, wheel do nothing
- **Cause:** Ctrl+G in Claude opened the prompt in VS Code (`code -w`); Claude waits for the tab to close. Leftover lines stay until Claude redraws (Ctrl+L).
- **Fix:** the tile title says "? waiting for your editor · close its tab" (`app/grid.go`).

### Enter does nothing; typed text and `^[` appear under Claude's box
- **Saw (2026-10-02):** in a terminal tile running Claude by hand (`csterm_claude-squad-2`, image1-check-terminal-viewer), `/stage` + Enter did nothing; `/stage` and `^[` were printed below the prompt box.
- **Cause:** the pane's terminal was back in line mode (`stty`: `icanon echo`) while Claude (idle, 0% CPU, no editor child) still ran: something in that session reset the terminal and Claude didn't restore raw mode. Not a cs bug; what reset it is unknown.
- **Way out:** `stty -f <pane tty> raw -echo` gives Claude its keys back (tty from `tmux display -p -t <session> '#{pane_tty}'`), or close the tile (⌃Space W) and `claude --resume`.
- **Done for this case:** `stty -f /dev/ttys012 raw -echo` then Ctrl+L: Claude redrew its screen (the `^[` lines went), so it reads keys again.
- **Auto-fix:** every 5s cs checks each tmux pane whose foreground program is Claude; one still in line mode 4s later gets Node's raw-mode settings back plus Ctrl+L, logs "keyboard restored: …" and shows "fixed the keyboard of …" (`session/keyboard.go`, `keyboardCheck` in `app/terminal.go`).
- **Guard:** `TestRepairClaudeKeyboards` (private tmux server, stand-in `claude`). If it keeps happening, find what runs `stty`/`reset` in that session.

### Shift+↑/↓ don't move between tile rows
- **Saw:** with tiles in two rows, Shift+↑/↓ did nothing in cs (and went to Claude as plain arrows).
- **Cause:** Terminal.app sends Shift+↑/↓ as plain ↑/↓ unless its profile maps them; keys.log never shows shift+up/down.
- **Fix:** Shift+←/→ run through tiles in reading order, wrapping rows; ← goes to the dock only from the first tile (`app/grid.go` moveTile). Terminal mapping steps in `docs/tiles-mouse-debugging.md`.

### Add project refused a new empty folder (2026-11-15)
- **Saw:** + add project → picked `coding-line/global_career_guidance` → Choose; nothing was added. activity.log: "… is not a git repository" (19:06:49, 19:07:09).
- **Cause:** the folder was new and empty, with no `git init`; cs only added git repositories.
- **Fix:** a picked folder that isn't a repository gets `git init -b main` and is added (`initProjectFolder`, `app/folderdialog.go`). It still refuses, and says why: the home folder and its Desktop, Documents, Downloads, Library, Movies, Music, Pictures, Public; and a folder that holds other repositories (e.g. `coding-line` itself). The new repository has no commits yet.
- **Guard:** `TestInitProjectFolder`.

### Every tile gone after a laptop restart (2026-11-17)
- **Saw:** after a reboot, cs opened with every project empty; practice-stack had 6 tiles (5 issues + a general one), 11 across 4 projects. No ↺ reopen for them either.
- **Cause:** tiles live in the tmux server and a reboot ends it. cs keeps no list of outside tiles (`state.json` instances `[]`), and ↺ reopen only lists ⌃Space W closes. Conversations were all safe on disk.
- **Fix:** cs saves the open tmux Claude tiles with the tmux server's `pid start_time` in `~/.claude-squad/live-tiles.json` on each refresh. When the server is a new one, every saved tile not open now (and not closed by the user after the save) is resumed with `claude --resume`, issue tiles under their `cc_<folder>_i<N>` name, and the message line says "Reopened N tile(s) closed by a restart" (`noteLiveTiles`, `app/rebootrestore.go`; activity.log `lost tiles:`). Only tiles in this tmux server count, so a test cs never picks up the user's real `claude agents` sessions. Not covered: a turn that was mid-reply restarts idle; type `continue` in it.
- **Guard:** `TestCurrentTilesKeepsKnownConversation`, `TestLostTilesSkipsOpenAndUserClosed`; live on `tmux -L cstest` with a stand-in claude (2 tiles reopened with the right `--resume` ids).

### Clicking a sent image did nothing after a restart (2026-11-17)
- **Saw:** #3306 tile, clicks on its `[image] /private/tmp/claude-501/…/scratchpad/*.png` lines opened nothing, no message.
- **Cause:** macOS empties `/private/tmp` on every restart, and Claude's scratchpad (where screenshots are saved) is there. The files are gone; `SentFiles` drops missing files, so the click matched nothing and stayed silent.
- **Fix:** a click on a sent-file block (`›` / `[image]` rows) whose file is gone says "<name> is gone: it was in /tmp, which a restart empties. Ask Claude in this tile to take it again" (`goneImageAt`, `app/mouseclick.go`).
- **Came back (same hour): Finder opened an empty scratchpad.** The resumed Claude made its scratchpad folder again (empty), so the click resolved to that folder and opened it. Now a sent-image block that resolves only to a folder, with no sent file left in it, gets the same "is gone" message (`clickAt`, `app/mouseclick.go`). The images still show on claude.ai (Remote Control) because SendUserFile uploaded them; cs only has the local files.
- **Guard:** `TestGoneImageClickSaysWhy`.

## Speed

### Lag while typing
- **Cause:** tmux captures ran on the UI thread; logs written per key; spinner ticks.
- **Fix:** captures in a background goroutine, buffered logs, cached grid render, no spinner ticks.
- **Guard:** `~/.claude-squad/usage.log` (30s CPU/render counters).

### cs at ~11% CPU while nobody types
- **Saw (2026-11-11):** `cs-fork` steady at 12–15% CPU in `top`; usage.log showed ~340 renders/30s (11/s, ~5ms each) in the idle list view, ~20% while typing.
- **Cause:** the preview tick fired every 400ms forever once idle, and each tick fans out into ~4 messages (preview, grid capture, dock capture, metadata), each a full-screen View; most of that time is lipgloss/ansi width measuring.
- **Fix:** after 10s without a key, scroll or drag the tick waits 1s (`previewIdleAfter`, `previewInterval`, `app/app.go`). `markActive` (every `lastKey` site: keys, wheel, dock wheel, drag scroll) wakes a sleeping tick at once (`previewWait`), so the first key after a pause still echoes without the 1s wait. Typing speeds (50ms/100ms) are unchanged.
- **Result:** idle previewTickMsg 75 → 30 per 30s, renders ~340 → ~210 per 30s. What's left idle: the 1s metadata refresh (`claude agents`, session status; kept for quick status changes) and the 2s source-control tick.
- **Guard:** `TestPreviewIntervalSlowsWhenIdle`, `TestMarkActiveWakesIdleTick` (`app/previewidle_test.go`). usage.log now ends each line with `msgs <type>:<count> …`, the busiest Update() message types in those 30s (`countMsg`, `app/usage.go`); read it first when renders look high.

### Closing a terminal left its tile up for a second
- **Cause:** after the kill, the session list was reloaded (`claude agents`) before the tile went.
- **Fix:** the tile is dropped at once and kept out for 5s; a capture started before the close is discarded (`app/terminal.go`, `app/app.go`, `app/grid.go`).

### Out of memory with 7 issues open: "Playwright 25.95 GB" (seva_stack_new, 2026-10-30)
- **Saw:** macOS "out of application memory". Force Quit listed Terminal and four Playwright rows at 25.95 GB each.
- **Cause:** that is one number, Terminal's whole process tree, shown on every row. Measured with `top` (MEM includes compressed): all Playwright/WebKit about 1 GB; two parallel `tsc --noEmit` 4.4 GB each; `next dev` 4.7 GB and 3.2 GB; swap 7.4 of 9 GB on 16 GB. Each session started its own headless browser, and a Bash timeout left bun + browser running (parent 1), so sessions retried: three copies of `_tmp-817-shot` ran at once, each hitting the same dev server.
- **Fix:** not in cs. `/shot` uses real Chrome first (`save_to_disk`). Playwright/Cypress and `tsc` go through `~/.claude/scripts/one-at-a-time`: one per kind across sessions, queue, time limit, job killed with its caller.
- **Guard:** `~/.claude/scripts/one-at-a-time-check.sh`. Nothing blocks a session that skips the wrapper.
- **Debug next time:** read `top -l 1 -stats pid,command,mem,cmprs -o mem -n 14`, not Force Quit and not `ps` RSS.

## Background runner

### Auto pickup started the upstream project's issues in a fork
- **Saw (2026-11-21):** with auto pickup on for claude-squad, cs started #56 "Enable multiple git repos" and #156 "update git stats outside main goroutine": smtg-ai's issues, not the user's.
- **Cause:** gh calls ran without a repo. With `origin` and `upstream` remotes gh picks `upstream` first, and the fork has issues turned off, so the list was upstream's.
- **Fix:** every issue/PR gh call (and `gh pr view <n>` for the batch PR) runs through `git.GhCmd`, which sets `GH_REPO` to origin's owner/repo. "has disabled issues" now means no issues, never a fallback.
- **Guard:** `TestOriginRepoRe` (`session/git/gh_test.go`) for the remote parsing. Live check: `GH_REPO=WebNaresh/claude-squad gh issue list` says "disabled issues"; the claude-squad tab shows no issues.
- **Files:** `session/git/gh.go`, `session/git/sync.go`, `session/issues.go`, `app/issuecomments.go`, `app/batchbase.go`.

### Switching Claude subscription (/login) left every tile stopped
- **Saw (2026-10-05):** after `/login` to another subscription, every tile showed "Remote Control disconnected — signed-in claude.ai account or organization changed" and `/rc failed`. Tiles stopped on the old account's usage limit stayed stopped until its reset time. The user had to type `/remote-control` and `continue` in each tile by hand.
- **Cause:** the runner only resumed a limit after its reset time, and nothing turned Remote Control back on.
- **Fix:** when that notice is the last step on a tile with an empty prompt, the runner types `/remote-control`. If the tile was stopped on a limit, it also types `continue` straight away, because the new account has its own limit. It does this once per tile per account (`accountUuid/organizationUuid` from `~/.claude.json`). It also counts "⏺" as a step, not only "●" (`app/limitresume.go`).
- **Came back (same day): `/stage` couldn't upload screenshots.** The claude.ai connectors (Glitchgrab) stayed signed in to the old account, so #2307 asked how to attach its shots. `/reload-plugins` reconnects them; the runner now types it right after `/remote-control`.
- **Came back (2026-10-13): "it continues, but a little late".** Limit "resets 6pm": continue typed at 18:00:42. A 30s safety margin plus the 15s scan made it up to 45s late. Now 5s after the reset: the runner looks again right at the reset time instead of the next scan. A continue sent before the server's reset (Claude still showing the same limit) is sent once more 90s after the reset; before, it was never retried (`limitMargin`, `limitRetryAfter`, `app/limitresume.go`; `app/issuesdaemon.go`). Guard: `TestResumeAfterLimitTiming` (live, private tmux server).
- **Came back (2026-10-16): #2568 never continued.** Limit "resets 5:10pm": three tiles got continue at 17:10:05, #2568 didn't. At 16:57 "co" had been typed into its prompt and never sent; the runner skips any tile with text in its prompt so it never overwrites a draft. Fix: text that is the start of "continue" ("c", "co", "cont"…) is finished and sent; any other text is still left alone and logged once as "not continued: unsent text in its prompt" (`continueRest`, `promptText`, `app/limitresume.go`, `app/livepane.go`). Guard: `TestContinueRest`; live, #2568 got continue at 17:19:33 after the update.
- **Came back (2026-10-28): nothing continued after "resets 5:30pm".** Two causes: Claude now says "You've hit your **5-hour** limit", and the regex only knew session/usage/weekly; and in a 65-column tile the notice wraps, so "5:30pm" sat on the next line and the notice line alone never matched. Fix: any "hit your <word> limit", and the notice is read joined across its wrapped lines down to "/upgrade" (`limitNotice`, `app/limitresume.go`). Guard: `TestLimitResetWrapped`; live, 11 tiles got continue at 17:33:49 right after the update.
- **Came back (2026-11-04): `/login` updated only the wide tiles.** 4 tiles at 99 columns got `/remote-control`, 8 tiles at 47 columns didn't. Claude wraps the notice itself, so `-J` can't join it: "signed-in" sat on the next line and the one-line match missed. Same class as the wrapped limit notice of 2026-10-28. Fix: `isAccountSwitch` reads the notice across its wrapped lines. Found while fixing it: `❯ /login` counted as a sent message, so the login tile looked unstopped (slash commands no longer count, `limitIsLast`); every cs restart retyped `/remote-control`, which prints no step and the done-list is in memory (`❯ /remote-control` below the notice now means handled, `switchedAccount`); the notice quoted in tool output triggered the tile that read it (steps must start at column 0); a second `/login` pushed the notice off a 29-row tile (`⎿ Login successful` also counts). Not covered: a tile mid-turn whose notice scrolled off before it went idle (#2981) never sees it. Guard: `TestAccountSwitch`.
- **Came back (2026-11-04, same hour): Remote Control back, but no tile continued.** Claude's new wrap-up limit prints no "hit your limit" line: the turn ends normally and only the footer says "⚠ Usage limit reached · limit resets 3:20pm". Fix: the footer below the input box counts, joined across wrapped lines. Account changed in that tile's scroll-back → continue now; else continue at the reset. Skipped: tiles marked "✓ done", tiles mid-turn. Once per tile, read from the scroll-back ("❯ continue" below the notice), so a restart can't repeat it (`wrapUpLimit`, `continuedAfterSwitch`, `resumeWrapUp`, `app/limitresume.go`). Not covered: the tile /login ran in loses its footer, so it needs its own continue; a tile that never continued after an old switch gets one early continue on its next limit (refused, then the reset path carries on); limits shown with a date ("resets Nov 8") have no reset time to read. Guard: `TestWrapUpLimit`, `TestContinuedAfterSwitch`, `TestWrapUpDue`.
- **Came back (2026-11-05): after /login some tiles got no /reload-plugins.** Three misses. #3043 was on a question at the switch, and once it went on working the notice was no longer the last step, so it was never handled. glitchgrab #757 got a second notice after a handled one, but the runner kept one entry per account, so it skipped it, and the wrap-up rule typed a bare `continue`. The claude-squad tile was logged as typed at 12:47:22, but nothing landed. Fix: a tile is switched while its scroll-back has a notice (or `Login successful`) with no `❯ /reload-plugins` below it, whatever came after. It is handled once Claude stops and the prompt is empty, never into a question. Nothing else is typed until then, so `continue` always comes after `/reload-plugins`. Text that didn't land is typed again after 90s, 3 tries at most, then logged as "still not on; type it in that tile" (`remoteControlOff`, `rcDue`, `app/limitresume.go`). Guard: `TestAccountSwitch`, `TestReloadBeforeContinue`, `TestRCRetry`.
- **Came back (2026-12-27): Remote Control stayed off after an account switch, nothing typed (claude-squad, practice-stack_4, web_naresh tiles).** Claude Code 2.1.358 marks its own notices "∷", and `isAccountSwitch` only took "●"/"⏺". Fix: `isNotice` takes "∷" as well, for this notice and for API errors. `isStep` stays without it on purpose: "∷ Ran 8 stop hooks" below a limit line is not Claude working on. Guard: the "∷" cases in `TestAccountSwitch`.
- **Found at /stage (2026-12-27):** a "∷ API Error" below the "belongs to another account" notice wasn't seen either, so the old refused message could be sent again after an unrelated error (`ownerResend`, `ownerNoticeLast`, `app/owneraccount.go`). Guard: `TestOwnerNoticeThenAPIError`.
- **Guard:** `TestAccountSwitch`; activity.log "claude.ai account changed, typed /remote-control and /reload-plugins" and "usage limit on the old account, typed continue". First live run: 10 tiles, 3 resumed from a limit.

### Issues that failed testing never came back to the auto pickup
- **Saw (2026-10-06):** #2268 failed testing (label `qa:failed`, reopened) but the issue picker hid it as "already in a PR (open or merged)", so no session picked it up again. 7 issues were stuck like this.
- **Cause:** any merged PR closing an issue marked it taken (#944: avoid redoing merged work), with no exception for a fix that failed testing.
- **Fix:** an issue with `qa:failed` that was labelled *after* its latest merged PR is free again. It shows as "(failed testing, again)" and the auto pickup takes it. If a newer re-fix PR is open or merged after the label, the issue stays taken (`session/issues.go` `qaFailedAfter`, one GitHub events call per qa:failed issue).
- **Guard:** live probe on practise_stack: #2171, #2181, #2203, #2207, #2262, #2268, #2269 all free.
- **Came back (2026-10-09): #2268 failed testing a second time and stayed hidden.** Its re-fix (PR #2354) merged 6 Oct 05:41 and QA reopened it at 07:56. They didn't add `qa:failed` again because it was still on from the first failure, and cs only looked for a fresh label. Now a reopen after the latest merge counts too: the issue is free when it was labelled `qa:failed` or reopened after its latest merged fix (`qaFailedAfter`).

### Issue sessions all look alike in Claude (no /color)
- **Saw (2026-10-06):** the user ran `/color` by hand in #2207 to tell sessions apart and asked for every issue session to get one when it starts.
- **Fix:** the background runner types `/color <colour>` into each issue session once Claude's prompt is up and empty. Claude applies it at once even while busy and doesn't send it as a message (tested on a throwaway Claude). Each session gets a colour no other session of its project has. A colour the user set is kept. Picks are saved in `~/.claude-squad/session-colors.json`, so a restart doesn't colour a session twice. The cs tile uses the same colour (`session.AgentColor` reads `agent-color` from the transcript, only new bytes). A new tile kept its old colour because a transcript not found yet was remembered as missing for good; now it is looked for again after 5s. Files: `app/sessioncolor.go`, `session/agentcolor.go`, `app/closeghost.go`.
- **Came up on the first run:** picks made in one pass all saw the same free colours (Claude saves `/color` a moment later), so #2268 and #2269 got the same colours as #2171 and #2181. Picks now count as taken right away. The user then asked that a colour only ever be set at the very start: a session is coloured once, within 3 minutes of Claude starting (`startedAt` in `~/.claude/sessions/<pid>.json`), and never changed after that. The clash re-colouring was removed.
- **Came back (2026-10-09): no new issue session got a colour.** The start-time check used the session's process id, which tmux tiles don't record (always 0). The start time came back unknown, so every new session was marked "not new, leave it" in `session-colors.json`. Now the process is found by session ID (`session.SessionStartedAt`). An unknown start time is checked again on the next pass, never marked. The 7 sessions started during the bug were left uncoloured, by the user's choice.
- **Came back (2026-10-09): #587's tile wasn't Claude's yellow.** Two causes. The selected tile was drawn all white, hiding its colour. And cs's own shades (a sand yellow `#e5c07b`) weren't Claude's: in Terminal.app Claude uses 256-colour palette entries (read off a test Claude's screen: red 167, blue 110, green 35, yellow 178, purple 140, orange 174, pink 175, cyan 37). cs now draws exactly those, and the selected tile keeps its colour as a double frame, with the white "◀ SELECTED" label.
- **Asked again (2026-10-10): "/color pink" showed at the end of #2366's first reply, so it looked set late.** It wasn't: activity.log "typed /color pink" at 23:07:33, 19s after the session started, and its transcript has the `agent-color` record right after the first prompt. Claude applies a `/color` typed while busy at once but prints its "/color … · Session color set" note only when that turn ends. Claude has no start-up colour option and gai sends the issue prompt as Claude starts, so there is no idle moment before the first turn. Nothing to fix; check the transcript's `agent-color` line position, not where the note is printed.
- **Came back (2026-10-10): "why is it changing colour in between" (#2372, #2389, #2398).** Two things. (1) The tile did change once: until Claude's prompt was up (~80s after the tile appeared, while gai asked its questions) cs drew it in one of its own colours, then switched to Claude's. Now the background runner picks the colour the moment the tile appears (right after it starts the session, and on every 15s pass) and saves it as `tile:<tmux name>` in `session-colors.json`; the window draws an uncoloured tile in that pick, and the later `/color` types the same colour. A closed tile's pick is dropped. (2) The "/color …" note at the end of the first reply is only where Claude prints it (see above).
- **Came back (2026-10-13, #2441): "why is it adding colour in between, I said on start only".** Third time the late "/color purple" row showed after the first reply. Root cause: `gai` ran `claude "<issue prompt>"`, so Claude was busy from its first second and any `/color` came after. Fixed in gai-tools (`gai`, `_gai_issue_claude_session`): in a tmux pane Claude starts with `/color <c>` as its first message (colour = palette[issue % 8], the same order and start as `pickFor`), then gai pastes the issue prompt once "Session color set" is on screen (45s fallback). The note now prints at the top, before any work. `GAI_FIRST_COLOR=no` turns it off. **Not live at first:** `~/.local/bin/gai` is a copy made by gai-tools' `install.sh`, not a link, so #2444 (14:30) still used the old launcher and showed the late "/color pink"; after editing `gai`, copy it to `~/.local/bin/gai` (done 14:46). Sessions started before that keep the old behaviour. The daemon's later `/color` is skipped (the session already has an `agent-color`). On a clash with another session of the project, cs's tile still shows its own pick until Claude's colour is read, then switches once.
- **Came back (2026-10-19): "see yellow get repeated" (#2603 and #2611 both yellow).** gai's first `/color` was palette[issue % 8], so issues 8 apart always clash (2603 % 8 = 2611 % 8 = 3). cs had picked purple for #2611 (`tile:cc_practice-stack_i2611`), but Claude's `agent-color` yellow wins on the tile. Fixed in gai-tools (`gai`): it now reads cs's pick `tile:<tmux session>` from `session-colors.json`; with no pick yet, it takes the first colour from issue % 8 that no other `tile:` of the project holds. Copied to `~/.local/bin/gai`. #2611 keeps yellow (a colour is only set at the start).
- **Guard:** `TestAgentColorReadsLatest`, `TestColorPickedAtTileStart`; activity.log "colour <c> picked at start", "typed /color <colour>".

### cs switched practice-stack from dev to main while sessions were coding
- **Saw (2026-10-06):** the branch went from dev to main mid-work. The sessions' new commits (23 by 12:30) landed on local main.
- **Cause:** the new-batch cleanup (`freshBase`, added 3 Oct) ran at 11:12. It ran because cs saw no open PR with issues. PR #2355 had been opened a minute earlier, but gai's model refused to write its body ("I apologize, but I cannot assist…"), so it listed no "Closes #…". The guard only checked for a clean working tree, which it was for that instant, while 1 session was still running.
- **Fix:** the switch now waits until no Claude session is open in the project, and refuses while any PR is open from the current branch (`app/issuesdaemon.go`, `app/batchbase.go`).
- **Guard:** activity.log "not starting a new batch yet: N session(s) still open" / "PR #N is still open from dev".
- **Side effect (2026-10-07):** glitchgrab stopped picking up issues. #542 (done, but still open) kept the cleanup waiting, and the new PR #577 (dev → main) listed no "Closes #…", so cs saw no batch PR. Now an open PR from the checked-out branch counts as the batch's PR even with no issues listed (`openPRHere`, `app/issuesdaemon.go`); the batch continues on it with no switch. Live: 22:11 "PR #577 room 15: queued 4 issue(s)".
- **Came back (2026-10-09): glitchgrab #585 not picked.** The repo was on main with no open PR, and #542 had been open for days, so the cleanup waited for it forever. Now, when the repo is already on main, nothing needs switching: the batch starts on main as it is, with no pull while sessions are open ("new batch starts on the current main"). An old local `dev` that is only an older copy of main (its files match one of main's last 50 commits) is deleted first, as the user agreed. A `dev` with work of its own makes the batch wait and say why (`staleDev`). gai's "Branch name [dev] (n to abort):" prompt, never seen before because the repo was always on dev, is now answered with Enter (`isGaiPrompt`).

### 189 zombie processes under cs
- **Saw (2026-10-08):** while checking why the Mac was slow, 189 `<defunct>` processes, all children of the cs process (up for 6 days).
- **Cause:** cs restarts itself in place (syscall.Exec, self-update). Helper commands (tmux, git, gh) still running at that moment lost their waiter, and each became a zombie when it ended. They use no RAM or CPU, only process slots.
- **Fix:** `reapLeftoverChildren` in `main.go` collects finished children at startup, before this run starts any of its own.
- **Guard:** `ps -Ao ppid,stat | awk '$2 ~ /Z/'` under cs's pid should be near 0 after a self-update.

### macOS kept asking App Management for cs-fork (2026-11-01)
- **Saw:** "cs-fork was prevented from modifying apps on your Mac", again and again; the toggle in Privacy & Security never stuck.
- **Cause:** each rebuild had a new ad-hoc signature (`Identifier=a.out`), and macOS keeps privacy choices per signature, so every build was a new app. The banner comes from something cs started (macOS blames the parent; likely glitchrecord's Electron, not confirmed).
- **Fix:** builds are signed with a local certificate (`scripts/cs-sign`, called by `~/.local/bin/cs` and `app/selfupdate.go`). Key and its keychain live in `~/.claude-squad/signing` (10 years; no login keychain, so no prompts). No keychain = old ad-hoc behaviour.
- **Guard:** `codesign -dr - ~/.local/bin/cs-fork` must show `identifier "cs-fork" and certificate leaf = H"21ac6c71…"`, the same after a rebuild.

### Rarely used projects filled the tab row (2026-11-01)
- **Saw:** all 9 tabs always shown, including monthly-bill-breakup (used monthly) and others with nothing going on. Closing a tab was no answer: it leaves `open_projects`, so its issues stop being read and it can't come back on a new issue.
- **Fix:** quiet projects (no open non-skipped issue, no session, no Claude in 7 days) sit behind `⋯ N more`; click it or ⌃Space R. They stay in `open_projects`. A project with auto off still has its issues read, for this. Files: `app/tabhide.go`, `ui/projecttabs.go`.
- **Guard:** `TestProjectTabs_QuietTabsLeaveTheRow`, `TestReadQuietTabs`, `TestTabPickerFirstRowMatchesRender`.

### A closed project tab came straight back (abhyasika_turbo_repo, 2026-10-13)
- **Saw:** Ctrl+Space x, Enter on the confirm: the tab stayed ("abhyasika_turbo_repo · 6 free"). It had appeared on its own: a Claude session started in a GitHub runner checkout (`~/github-runners/runner-1/_work/abhyasika_turbo_repo/…`) opened a temporary tab.
- **Cause:** the close worked (`config.json` lost it), but the tab's docked terminal `csterm_abhyasika_turbo_repo` kept running, and every live session's folder gets a tab, a plain shell included.
- **Fix:** a docked terminal with no Claude in it no longer holds a tab open (`setExternalSessions`), and closing a tab also closes its docked terminal when it sits at the prompt (`termIdle`). Files: `app/app.go`, `app/terminal.go`.
- **Check:** usage.log "ui tabs=" drops by one after the close.

### A full batch PR got one issue too many (PR #2435 at 16 of 15, 2026-10-13)
- **Saw:** the header said 15/15, yet #2415 started. The user: "already 15 issues there, why did it start a new session?"
- **Cause:** room was counted only from the issues already linked on the PR. #2414 started at 14/15; 53s later its gai was still rewriting the PR body, so #2414 wasn't on the PR yet, the room was still 1 and #2415 started too.
- **Fix:** issues whose session is running but which aren't on a PR yet count as taking a place (`joining`, used by the background runner and the window's picker). Test: `TestJoiningTakesPRRoom`.
- **Also found:** the runner's activity.log lines were unreadable since 10 Oct. The window and the runner share the log; when one cut it back (renamed to `.old`), the other kept writing to the renamed file, then to a deleted one. Each process now reopens the log by path when the file there is a different one (`samePath`, checked every 500ms).

### PR #2435 showed 67 issues, GitHub showed 81 (2026-10-14)
- **Saw:** the strip said `PR #2435 67/15 issues · 33 open`; GitHub's PR list said 81 linked issues. 67 + 33 = exactly 100.
- **Cause:** cs read `gh issue list --limit 100`, newest first. practice-stack had 117 open issues, so the 17 oldest (#2412 and older) were never seen: 14 of them were on the PR (81 - 67), 3 were free (33 open should have been 36). The count is built from that list, not from the PR.
- **Fix:** `issueListLimit` is 1000. The merged-PR read (used to tell an issue a merged PR already fixed) goes back 300 PRs instead of 100, so an old issue newly visible doesn't show as free. File: `session/issues.go`.
- **Guard:** with the project at more than 100 open issues, strip count for the PR = `closingIssuesReferences` total on GitHub (`gh pr view <n> --json closingIssuesReferences`).

### Bottom bar lost the branch's PR during a GitHub blip (2026-11-18)
- **Saw:** practice-stack on `dev`, PR #3337 open, but the bottom bar showed only `⎇ dev ↓0 ↑0`, no `PR #3337`.
- **Cause:** `gh pr view` couldn't reach GitHub (`error connecting to api.github.com`, TLS timeouts on and off that morning). `CurrentPR` returned "no PR" for any gh error, and `applyPR` replaced the known PR with it, so every failed 10s refresh hid the chip until a lookup got through. The strip's PR and the tab's checks chip had the same gap.
- **Fix:** `CurrentPR`/`PRByNumber` also say when gh failed to ask (`failed`; anything but gh's "no pull requests found"), and `applyPR`, `applyStripPR`, `applyTabChecks` keep what they showed on a failed lookup (`session/git/sync.go`, `app/statusbar.go`). A real "no PR" or a branch switch still clears it. Not covered: a cs that starts while GitHub is down has nothing to keep, so the chip appears with the first lookup that works.
- **Guard:** `TestPRKeptWhenGitHubFails`, `TestNoPR`.

### PR checks showed only at the bottom, not on the top strip (2026-10-14)
- **Saw:** the bottom bar had `PR #65 ● 2 of 2 running`; the top strip (`PR #2435 … 81/15 issues`) said nothing about the PR's checks, and the two can be different PRs (checked-out branch vs the batch PR issues gather on).
- **Fix:** the strip reads the checks of its own PR (`PRByNumber`, every 10s with the Source Control refresh) and draws them after the issues count: `● 2 of 2 running` / `✗ 1 failed` / `✓ 5/5 checks`. Merged PRs and PRs with no checks show nothing. Files: `app/progress.go`, `app/statusbar.go`, `session/git/sync.go`. Test: `TestProgressStripShowsChecks`.
- **Same day, clarified:** the user meant the project tabs row (`practice-stack (1) │ abhyaiska │ claude-squad (1) …`), checks only: each tab gets a chip `✓ 2/2` / `● 2 running` / `✗ 1 failed` for its PR (batch PR when issues gathered on one, else the checked-out branch's PR; merged → none). Read per project every 30s (`refreshTabChecks`, from the auto tick). The strip keeps only the checks beside its batch PR. Files: `ui/projecttabs.go`, `app/statusbar.go`. Test: `TestTabChecksChip`.

### Unticking in the issue picker skipped the issue for good (2026-10-13)
- **Saw:** the user wanted 3 or 4 of the ticked issues; unticking the rest with space marked each "(skipped)", so auto never offered them again and they looked gone. They asked for skip to be its own key, and for a quick way to start exactly 1, 2 or 6.
- **Fix:** space only ticks/unticks (ticking a skipped issue takes the skip back). `x` skips or un-skips; a skipped issue stays in the list, greyed, and can be ticked any time. Digits 1-9 tick the first N startable issues in list order (no session, not skipped) and untick the rest. File: `ui/issuepicker.go`. Test: `TestPickerTickSkipAndCount`.

### Skipped issues filled the top of the issue picker (2026-11-25)
- **Saw:** practice-stack's picker opened on 18 skipped or waiting issues (the oldest ones are the ones that get skipped); the ticked, startable ones were at the bottom.
- **Fix:** startable issues come first, then a line `── On hold: 2 with a session · 9 waiting · 9 skipped ──` and those issues, each group by age in the chosen order. `tab` jumps to the on-hold ones and back. After `x` the row stays under the cursor (x again takes it back) and moves when the cursor leaves it or the list reloads. Files: `ui/issuepicker.go` (`arrange`, `moveTo`, `holdLine`).
- **Guard:** `TestPickerOnHoldBelow`, `TestPickerSkipMovesBelowOnLeave`, `TestPickerOnHoldLastRowVisible`.
- **Found on the way:** the list saved on disk lost the video and research marks, so right after a cs restart the picker ticked those issues, and the ticks stayed when the fresh list came. Now saved (`cachedIssue`, `app/issues.go`). Guard: `TestIssueCacheKeepsOnHold`.

### Holding Space typed spaces instead of listening (2026-11-25)
- **Saw:** holding Space for Claude's hold-to-talk sometimes only added spaces to the prompt (`[Image #3] [Image #4]` and a long blank run in practice-stack #3531).
- **Cause:** Claude (2.1.332) listens after 5 spaces with no gap over 120ms and stops 200ms after the last. On a busy Mac the Terminal delivers repeats in bunches of 3-5 and then none for 400-970ms (keys.log `queue` gaps).
- **First fix, worse:** guessing the hold from short gaps and ending it after 450ms without one cut holds to half a second ("No speech detected", #3531 16:44).
- **Fix:** cs reads the real key state from macOS (`CGEventSourceKeyState`, no permission needed; `app/keydown_darwin.go`). Down for 300ms: Claude gets the 5 spaces in one piece, then a beat every 50ms until the key is up; late repeats are dropped (`app/holdspace.go`). Taps (90-165ms) are typed at once. Only in `cc_` tiles and with `voice.mode: hold`. Over ssh the key reads as up, so spaces go through as without cs. keys.log stage `hold`, activity.log "space held in …".
- **Guard:** `app/holdspace_test.go`. After a Claude update read its limits again (`_t=120`, `Un=5` near "voice:pushToTalk" in the binary).
- **Came back (2026-11-30): "No speech detected", or only the first words ("Hello, see,").** Mic fine (2s recorded from cs's tmux had room sound). keys.log: the Mac was at load 47 during a recording run, each `tmux send-keys` took up to 470ms, and cs waited for one beat before timing the next: 51 gaps over 200ms in a 45s hold (21:34:44), so Claude stopped listening each time. Fix: the 5 spaces and the beats go out without waiting on each other (up to 8 at once), and all are through before the next key (`sendBeat`, `app/holdspace.go`). activity.log "space let go … (N beat(s) late, worst Xms apart)" names any gap over 120ms. Not fixed: at 21:37:45 macOS said Space was up for 5s of repeats, so they were typed; watch for it.
- **Guard:** `TestHoldSpaceSlowSend` (every tmux call 300ms: no gap over 120ms).

### Push refused, no way on (2026-11-25)
- **Saw:** bar showed `↓0 ↑15`; pushing said only "See the 'Note about fast-forwards'", every time.
- **Cause:** a teammate had pushed 2 commits. The `↓` count is as old as the last fetch, the message was git's last line (a hint), and `↓` pulls fast-forward only, which a branch with commits on both sides refuses.
- **Fix:** after a refused push or pull cs fetches and asks "origin/main has 2 newer commit(s) by …. No conflicts. Merge them into yours and push your 15?". `↑`/`↓` ask it straight away when the bar already knows. Conflicts: it names the file and merges nothing; a failed merge is undone. Uncommitted edits to a file the merge changes are checked too and kept (autostash); staged ones must be committed first. Not shown over a dialog, another project, or keys typed since the push (then: "click ↑ again"). Errors show git's reason (`gitReason`). The open project is fetched every 5 min so `↓` is current (`fetchUpstream`). Files: `session/git/sync.go`, `app/statusbar.go`.
- **Guard:** `session/git/sync_test.go`, `TestOfferMerge`.

### Waiting issue tiles vanished for a minute (2026-11-25)
- **Saw:** 6 issues picked at once in practice-stack; 17s later 5 tiles disappeared. They came back one at a time as each issue started.
- **Cause:** a code edit rebuilt cs, the background runner restarted on the new build, and its start-up cleanup (`CloseStaleQueuedIssues`) closed every "queued" tile, also the window's, whose queue was still intact. No work lost: a queued tile has no Claude yet.
- **Fix:** a queued tile carries the pid of the cs that queued it (`@cs_queued`); the cleanup closes only tiles whose cs no longer runs (`queueOwnerRuns`, `session/issues.go`).
- **Guard:** `TestCloseStaleQueuedKeepsLiveOwners`.

### Issue picker didn't say who asked for an issue (2026-11-25)
- **Saw:** customers' issues were mixed with the user's own and automatic ones; no name, no filter.
- **Fix:** every row shows the person, read from the body's "Reported by" line (GitHub's author is Glitchgrab's app). Issues from anyone but you (git `user.name`) come first, then your own and nameless ones; the background runner starts them in the same order (`ByPriority`). `f` lists the people: enter shows only theirs, space ticks several, `p` pins someone above everyone (saved per project in `.prefs.json`; the filter isn't saved). Files: `session/reporter.go`, `ui/issuepeople.go`, `ui/issuepicker.go`, `app/issuesdaemon.go`.
- **Guard:** `session/reporter_test.go`, `ui/issuepeople_test.go`.

### GlitchRecord runs opened their own tile (2026-10-30)
- **Saw:** a `practise_stack` tab with a view-only tile (`practise-stack-26`) showing GlitchRecord's script-review prompt, opened by itself and replaced by a new one each round.
- **Cause:** GlitchRecord starts `claude -p` per round. `claude agents --json` lists those as `kind: interactive`, so cs treated each as a person's session in another terminal.
- **Fix:** skip any non-background agent whose `~/.claude/sessions/<pid>.json` has an `sdk*` entrypoint (`isHeadless`), decided when the list is fetched: the file is deleted when the run ends while `claude agents` stays cached 10s, and a check at draw time flashed a ghost tile for the last seconds of each run (seen live on the first try). Covers every `claude -p`/Agent SDK caller, not only GlitchRecord; VS Code sessions (`claude-vscode`) stay. The check runs before the parent-pane match, so a `claude -p` started from a tile's shell can't rename that tile either.
- **Guard:** `TestIsHeadless`, `TestHeadlessStaysHiddenAfterFileGone`; activity.log shows no `session appeared: pid-N` for a `claude -p` run.
- **Files:** `session/external.go`, `session/closed_test.go`.

## Test incidents (rules for live tests)

- A test pressed Enter on the user's real session and moved it. → Check the selected row on screen before any destructive key (CLAUDE.md "Live tests").
- A test `cd`'d into a temp repo; the zsh hook started gai-watch, which committed. → Use `git -C`, never `cd`.
- Tests wrote to the real activity.log. → `inTest` guard in `app/keylog.go`.

### Remove an issue from its PR and skip it took two manual steps (2026-10-14)
- **Saw:** the user asked the Claude in an issue's tile to edit the PR body, then pressed `x` for the same issue in the picker (practice-stack #2510 in PR #2519).
- **Fix:** ⌃Space then `U` on an issue's tile asks, marks the issue skipped, and runs `gai issue <n> --remove` in a short-lived tmux session that cs answers (Enter on the rewrite question, cursor onto the issue's PR in the PR list). File: `app/unlink.go`. `/skip` (the skill) also reverts the issue's commits.
- **Guard:** `TestUnlinkResultNotOnPR`; `TestUnlinkSkipsAndAnswersGai` skips unless tmux resolves to its own temp socket.
- **Lesson (same day):** that test first called `tmux kill-server` with only `TMUX_TMPDIR` set. `$TMUX` wins over it, so it killed the user's real tmux server and every session. Tests must clear `TMUX`, check `#{socket_path}`, and never use kill-server.

### Issue picker could not be refreshed by hand (2026-10-14)
- **Saw:** the list sometimes took long to load (117 open issues, plus the PR reads) and showed stale or missing issues; the only way to reload was to close and reopen the picker.
- **Fix:** `r` in the issue picker reloads the list now. Ticks and cursor stay, the footer starts with "⟳ refreshing…", and pressing `r` again just loads again, so a hung load never locks it out. `r` sits right after `x skip` in the key row, because the row is cut at the right on a narrow window. Files: `ui/issuepicker.go`, `app/issues.go`.
- **Guard:** `TestPickerRefreshKeepsListAndCursor`.

### Strip said "no open PR yet" with a PR open (2026-10-15)
- **Saw:** seva_stack PR #555 (`gai pr` from `dev`) was open, but the strip read "no open PR yet · 15 open".
- **Cause:** the strip finds the open PR only through the issues it closes (`closingIssuesReferences`). #555's body had no `Closes #N`, so no issue mapped to it.
- **Fix:** with no issue-mapped PR, the strip shows the checked-out branch's open PR ("PR #N open"). File: `app/progress.go`. It does not count issues toward the 15-per-PR room; that still needs a `Closes #N` in the PR body (gai side).

### Could not open a second terminal while a dev server ran in the dock (2026-10-16)
- **Saw:** the dock terminal ran `turbo dev` (glitchgrab); ⌃Space T only shows/hides that same dock, so there was no shell left for git or a second command.
- **Fix:** ⌃Space E opens a fresh shell in the project folder (`csterm_<folder>-2`, -3, …) as a grid tile and types into it; the dock keeps running. On the key bar and in help. Files: `session/external.go` (`NewProjectShell`), `app/terminal.go` (`newTerminal`), `app/leader.go`, `app/help.go`.
- **Guard:** live test on a `tmux -L cstest` socket: `sleep 999` in the dock, ⌃Space E, typed into the new tile.

### One conversation open in 2 tiles; closing one closed both (#2616, 2026-10-21)
- **Saw:** two tiles of mca-connection-alert-drops-#2616 with "same conversation open in 2 tiles · close one". The user: "if I close one which I am not working in, it closes both".
- **Cause:** (1) one click on "↺ reopen" in Recently closed came as two mouse events; activity.log 13:07:14.707 and .722 "reopening cc_practice-stack (06862012…)" twice, so two `claude --resume` of the same session (`cc_practice-stack`, `cc_practice-stack_2`). (2) Closing a tile hid every tile with its session ID for 20s (`closedKeys` "sid:"), so the other tile vanished too.
- **Fix:** a session reopened in the last 10s isn't reopened again (`reopenHold`, `app/recentclosed.go`). A closed tile is hidden by session ID only when no other tile has that conversation; then only its exiting Claude (a view-only `pid-N` row) is hidden by it (`hideClosed`, `ghostKey`, `app/terminal.go`). Closing a reopened session lifts the 10s hold.
- **Guard:** `TestReopenOnceAndCloseOne`; activity.log shows one "reopening …" per click.
- **Came back (2026-12-30, #4237):** its session had written to two WhatsApp chats and was closed. A reply in the group reopened it as `cc_web` (10:04), a reply in the direct chat reopened it again as `cc_practice-stack_2` (12:01), because each chat's watch still named the old tile. `ResumeSession` (`session/external.go`) now returns the tile that already runs the conversation, for all callers: WhatsApp replies, Recently closed, tiles lost in a restart. The live feed then says "is open as X now", not "was closed: reopened". Guard: `TestResumeReusesOpenConversation`, `TestReplyToOpenConversationSaysSo`.

### Closed tile came back as "view only" and W refused to close it (#3253, 2026-11-14)
- **Saw:** admin-users-export-feedback-#3253 closed with W at 20:13:09; at 20:13:29 it was back as `pid-11997 … (own terminal · view only)`, and W said "runs in its own terminal window; close it there". There was no such window.
- **Cause:** `KillSession` killed the tmux session and sent SIGTERM, then SIGKILL, to the pane's Claude (#2239). This Claude was stuck in the kernel (`ps` state `U`, then `E` after SIGKILL), so it lingered for hours with its `~/.claude/sessions/<pid>.json`, and `claude agents` kept listing it. `hideClosed` hides a closed tile's exiting Claude for only 20s, so it came back as a view-only tile.
- **Fix:** `ListExternalSessions` (`session/external.go`) hides a Claude whose parent is cs's tmux server when no pane holds it: that is a closed tile's leftover, with no window and nothing that can type into it. It doesn't need any memory of the close, so it also works after cs restarts. It is hidden, not killed: a tile started between the pane list and the check looks the same for one refresh.
- **Guard:** none automatic (needs a process stuck in the kernel). Check: `ps -o ppid= -p <pid>` equals `tmux display -p '#{pid}'` and `tmux list-panes -a -F '#{pane_pid}'` doesn't list it → no tile.

### Follow-up issues started before the PR they wait on was merged (glitchgrab #627/#628, 2026-10-21)
- **Saw:** "[Follow-up] … after #625 deploys" and "… after #620 deploys" were run by the issue runner right away, landed in the same PR #626 as #625/#620 and closed with it, before anything was deployed.
- **Cause:** cs treated every open issue without a PR as free; nothing read the "after #N" in a follow-up's title.
- **Fix:** `ListOpenIssues` sets `Issue.WaitsFor` when the title is `[Follow-up] … after #N` and #N is still an open issue or open PR (`followUpOf`, `session/issues.go`). The background runner and the auto offer don't count or start it; the picker shows it dimmed as "(waits for #N to merge)" and doesn't tick it (still tickable by hand). Once #N closes (its PR merged to main), it joins the next batch.
- **Guard:** `TestFollowUpOf`, `TestPickerFollowUpNotTicked`.
- **Same gap, dated (2026-10-22):** a session ended with "keep this session open until 23 Oct 1:47 PM" for the last 6 Google requests, and practice-stack #2664 "[Follow-up] 2026-11-04: …" would have been started on the day it was opened. A dated follow-up now waits too: `Issue.NotBefore` comes from a body line `Not before: 2026-10-23 13:47 IST` (date, optional time, optional zone or IST), else a `YYYY-MM-DD` in a `[Follow-up]` title (00:00 local) (`dueDate`). The picker says "(waits until 23 Oct 13:47)". When the time comes, the runner starts a fresh session on it, which reads the steps from the issue. Guard: `TestDueDate`, `TestPickerDatedFollowUpNotTicked`.
- **Same gap, other repo (2026-10-26):** abhyasika #1028 "[Follow-up] … after glitchgrab#670 deploys" started at once and landed in #1026's PR #1027 ("Closes #1028"). The regex wanted `#` right after "after", so `glitchgrab#670` read as no follow-up. `followUpOf` now takes `repo#N` and `owner/repo#N`; a bare repo is looked up under this repo's GitHub owner (`otherRepoOpen`, `gh api repos/…/issues/N`), and counts as waiting when it can't be checked. Picker says "(waits for glitchgrab#670 to merge)". Guard: `TestFollowUpOf`.

### Bar kept saying ↑161 after the push (practice-stack, 2026-10-23)
- **Saw:** the status bar showed `⎇ dev ↓0 ↑161`; `git status` said up to date with origin/dev. Pushing from the bar three times "pushed 161 commit(s)" each time and the number never moved.
- **Cause:** at 09:42 the last session of the temporary github-runners tab closed, so `refreshTabs` moved to practice-stack with `_ = m.switchProject(...)`. That marked practice-stack's git read as loading and threw away the command doing the read. From then on every refresh of that tab (2s tick, tab switch, after push) skipped as "already loading". 161 was how far ahead dev was at 09:42.
- **Fix:** `refreshTabs` clears that mark after its switch. A loading mark older than 30s (`scLoadingStale`) counts as lost and is retried, so a dropped command can't freeze a tab again.
- **Guard:** `TestTemporaryTabEndDoesNotFreezeGitStatus`, `TestLostGitReadIsRetried` (`app/scloading_test.go`). Files: `app/app.go`, `app/sourcecontrol.go`.

### Issues piled onto a teammate's stale PR (glitchgrab #766)
- **Cause:** `prRoom` picked the PR with the most issues.
- **Fix:** `session.ChoosePR` picks only the user's PR (lone, or the one from the checked-out branch); else no keys, the tile asks, and a macOS alert shows.

### Strip lost "PR #N 8/15 issues" on a full project (practice-stack, 2026-11-04)
- **Saw:** practice-stack's strip started at "▶ 6/6 running", with no PR, no bar and no open count; abhyaiska showed "PR #1110 3/15 issues". PR #3060 had 8 issues.
- **Cause:** `autoCheck` skipped a project with no free session before loading its list. The window's `issueCache` starts empty on each restart, and cs restarts on every build, so a project at its limit (6/6, 8/6) never filled it. The daemon's file on disk was correct; the strip doesn't read it. abhyaiska had free sessions, so it loaded.
- **Fix:** the list loads first, the no-free-session check comes after (`app/autoissues.go`). Guard: `TestAutoFullProjectStillLoadsItsList`.
- **Next time:** strip starting at "▶" means `s.known` is false: the window has no list for that project. Its left edge is the tile's, so nothing is hidden.

### Servers panel listed Claude tiles as servers (2026-11-19)
- **Saw:** Servers showed `:49767 gst-gst-notices-download-#3308 · claude --res…` and four more random high ports, each with a `stop`. Looked like GitHub Actions runners.
- **Cause:** the claude CLI itself listens on a 127.0.0.1 random port (lsof names it `2.1.328`, its versioned binary). `ListServers` only skipped Claude's MCP children, not Claude. Its `stop` would have sent Ctrl+C to the tile and interrupted Claude.
- **Fix:** a listener whose own process is `claude` is dropped (`isClaudeCLI`, `session/servers.go`). Guard: `TestIsClaudeCLI`.

### Dev server "address already in use :::4444", Servers panel empty (practice-stack, 2026-11-19)
- **Saw:** terminal failed with `EADDRINUSE :::4444`, but Servers showed nothing, so no way to see who held it.
- **Cause:** 4444 was GlitchRecord's own copy of practice-stack (`~/GlitchRecord Projects/practise_stack`, started by the GlitchRecord Electron app). Servers lists only the active project's tiles and folder, so another folder's server was hidden.
- **Fix:** each listing also reads the dock terminal's last 200 lines for "address already in use …N"; a server on N shows in Servers whatever its folder, labelled `blocks this port · <folder>`, with its stop (`dockBlockedPorts`, `blockedPorts`, `app/servers.go`). Guard: `TestBlockedPorts`.

### No visible way to stop the auto pickup (practice-stack, 2026-11-20)
- **Saw:** the user wanted to finish 2 open issue sessions and do a git cleanup, but closing a session freed a slot and the runner started the next issue. They asked for a stop button ("not pause").
- **Cause:** auto off already existed, but only as `a` inside the issue picker; the strip just said `⟳ auto`, with nothing to click.
- **Fix:** the strip ends with a red `■ stop` button (green `▶ start` when stopped, strip says "auto stopped: no new issues start"). Click toggles the same `.auto-off` file the picker and the background runner read; open sessions keep running (`clickAutoButton`, `app/autoissues.go`; `autoBtnSpan`, `app/progress.go`). Same day: also ⌃Space G in command mode, labelled "stop auto" / "start auto" (`commandKeysNow`, `app/leader.go`). Default stays on; only the user stops it. Guards: `TestStripStopButton`, `TestLeaderGStopsAuto`.

### Switch Claude account by itself when one hits its limit (2026-11-23)
- **Asked:** one account used up (96% of the 5-hour limit) meant `/login` to the next by hand, then Remote Control again in every tile.
- **Built:** `cs account add <name>` saves the current login (keychain `claudeAiOauth` + `oauthAccount` of `~/.claude.json`, `~/.claude-squad/accounts/<name>.json`, 0600; connector tokens `mcpOAuth` are left alone). `cs account use <name>` / `list`. When a tile sits on a "hit your limit" line, the runner marks that account limited until the reset, switches once per limit to a saved account with room, and types `continue` in the stopped tiles (`switchedOnLimit`, `app/limitresume.go`; `session/accounts.go`). A keychain backup goes to `accounts/keychain-backup.json` before every swap.
- **Proven live (2026-11-23):** `cs account use main` while tiles were open: every running Claude saw "Remote Control disconnected, signed-in account changed" within seconds, no restart; the runner typed `/remote-control` and `/reload-plugins` in all 8 idle tiles. Cost: a resumed session shows "Claude can't use thinking from another organization" (its earlier thinking can't be reused, so replies may be slower and use more tokens). Not avoidable.
- **Bug found by that test:** the first real swap failed ("security: unknown command") and left Claude "Not logged in". `security -i` reads one line of about 4000 characters and runs the rest as a command; the real login is 38 KB (86 connector entries). Fix: values over 3500 characters go as the `-w` argument instead; short ones stay on stdin. Nothing was half-written (the write failed whole), `/login` fixed the session. Errors never echo the value (`keychainWriteTo`, `session/accounts.go`). Guard: `TestKeychainWriteLongValue`, `TestKeychainWriteErrorHidesValue`.
- **Came back (same day): auto-switch failed, then both accounts showed "limited until 18:00".** Three causes. (1) The keychain backup sat in `accounts/` and was read as a blank saved account that `NextAccount` picked first; backups now live in `~/.claude-squad/`, and a file without name and accountUuid is ignored. (2) A limit notice left on a tile after a switch or `/login` was credited to the current account; `limitOwner` now remembers who was signed in when a notice first appeared, and an old account's notice neither marks the current one nor switches again (`noteLimitSeen`). (3) The live test `TestResumeAfterLimitTiming` (fake reset 18:00:05) wrote that mark onto the real saved accounts and could have swapped the real login; it now has its own HOME and a stubbed swap. Guard: `TestStrayFileIsNotAnAccount`, `TestStaleNoticeMarksItsOwnAccount`.
- **Kept:** `~/.claude-squad/keychain-backup-full-86.json` is a pre-swap copy of the full keychain item (0600).
- **Chrome extension (one profile, automatic when the browser's claude.ai matches):** Claude in Chrome keeps one account per profile. After every switch (`cs account use`, the limit switch, or `cs account chrome` by hand) cs opens the extension settings page, clicks **Log out**, then the extension's own **Log in** button (its page turns into a "Log in" page after the logout; seen 2026-11-23); that opens claude.ai's "Claude for Chrome would like to connect" page, and cs clicks **Authorize** only on that page (redirect_uri is the extension) and only when it says "Logged in as <the switched-to account>". If claude.ai in Chrome is another account (e.g. still the one that ran out of quota), cs clicks that page's **Switch account** to open claude.ai's sign-in, never Authorizes, and notifies; after you sign in as the right account run `cs account chrome` to finish: signing in to claude.ai needs your own login, which cs never types. Needs macOS Automation for cs-fork (System Settings > Privacy & Security > Automation) and Chrome's View > Developer > Allow JavaScript from Apple Events (both set 2026-11-23); without them cs only opens the page and says which is missing. Log: `daemon: chrome extension: ...` (`session/chrome.go`). Tested against fakes of the page; the first live run is the real check. Two Chrome profiles would avoid the claude.ai sign-in step; not built. Guard: `TestChromeLogoutThenAuthorize`, `TestChromeWrongBrowserAccountIsNotAuthorized`, `TestChromeIgnoresOtherOAuthPages`, `TestChromeFallsBackWhenNotAuthorised`.
- **Guard:** `TestAccountSwap*`, `TestNextAccountSkipsCurrentAndLimited` (`session/accounts_test.go`), `TestSwitchedOnLimitOncePerLimit`.

### Tile closed by itself while the user was typing in it (practice-stack #3490, 2026-11-23) — cause not found
- **Saw:** 12:29:36, the `cc_practice-stack_i3490` tile vanished from cs and a ghost `pid-5474 … (own terminal · view only)` took its place (no such process, no such tmux session afterwards). The user had just typed two slash commands into it (keys.log 12:29:33 and 12:29:35). The Claude session still finished its turn at 12:29:40 (transcript `21d29ecb-…jsonl`, "Nothing new to stage"), so the work was not lost.
- **Known:** cs restarted itself in place at 12:29:33 (self-update, `source changed` at 12:29:31) three seconds before. 4 self-updates in 5 minutes that hour, from source edits in this repo. No `kill-session` call, hook or daemon "tile closed" line explains it; closing paths found: `app/terminal.go`, `app/unlink.go`, `session/issues.go`, `app/issuesdaemon.go` (dead panes only).
- **Not known:** whether the restart, a tmux listing that failed under load (`UI FLOOD` lines at that time), or the session's own exit ended the tmux session. Next time: copy `~/.claude-squad/activity.log` lines around the minute and run `tmux ls` before touching anything.
- **Get it back:** `cd <project> && claude --resume <session id>`.

### Claude in Chrome "Browser extension is not connected" after switching account by hand (#3314 tile, 2026-11-23)
- **Saw:** after `/login` to the other account, `/remote-control` and `/reload-plugins` (typed by cs), a tile's `tabs_context_mcp` failed with "Browser extension is not connected".
- **Cause:** the extension stays signed in to the old account and Claude in Chrome pairs per account; cs ran its Chrome step only when cs itself switched the account (`cs account use`, limit switch). A manual `/login` was never seen by that step. Also seen: the same tile got `/remote-control` + `/reload-plugins` six times in 10 minutes (each account change, activity.log), and 4 `claude --chrome-native-host` processes, two from Nov 17 and Nov 20 (stale; not shown to matter).
- **Fix:** the Chrome step now runs on any account change, once per account (`chromeFollowsAccount`, `session.ChromeNeedsReset`; the last account it ran for is in `~/.claude-squad/chrome-account`). Guard: `TestChromeFollowsAnyAccountChangeOnce`. Unproven live.
- **Came back (same day): extension signed in, the tile still saw no browser (`list_connected_browsers` returned `[]`; this session saw 5, the new one connected).** The tiles reloaded at the account change, minutes before the extension finished signing in. Fix: after a successful Chrome sign-in cs types `/reload-plugins` again into idle tiles with an empty prompt (`ReloadTilesAfterChrome`, `app/limitresume.go`; `cs account chrome` does it too; `cs account reload` does only this). Guard: `TestReloadTilesOnlyAfterSignIn`; the typing itself unproven live.

### No way to put a chat away and come back to it later (2026-12-01)
- **Saw:** the user wanted to "archive" practice-stack's whatsapp-image-2026-11-26 tile and open it again after some time.
- **Cause:** ⌃Space W already keeps the conversation (Recently closed → ↺ reopen), but that list shows only a project's last 3 closes and keeps 30 overall, so a busy project pushed it off within hours.
- **Fix:** the close question has a third answer, `a` Archive (Claude tiles only, not terminals). An archived chat is listed under "Archived (N)" below Recently closed, never trimmed (newest 5 shown, the rest behind "▸ N more"), ↺ reopen resumes it, ✕ takes it off the list (the conversation stays on disk for `claude --resume`). Reopened and later closed with y, it goes back to Recently closed. Files: `app/recentclosed.go`, `app/terminal.go`, `ui/overlay/confirmationOverlay.go`.
- **Then (same day): "⌃Space W then a is easy to forget."** Archive got its own key: ⌃Space Z archives the selected chat at once, no question (nothing is lost, ↺ reopen brings it back), shown on the bottom key bar and in help; message "archived X · ↺ reopen it under Archived (left)". A terminal answers "only a Claude chat can be archived". The `a` answer in the close question stays and names ⌃Space Z. Files: `app/leader.go`, `app/help.go`, `app/terminal.go` (`archiveSession`, `closeParts`).
- **Guard:** `TestArchivedKeptApart`, `TestArchivedMore`, `TestArchiveOnlyClaudeChats`, `TestConfirmationAltAnswer`.
- **Live tests:** a test cs started from inside cs inherits `CS_SOURCE_DIR`, so it rebuilds itself from the repo and overwrites an "old" comparison binary; start it with `env -u CS_SOURCE_DIR`.
- **Guards found at /stage:** ⌃Space Z on a Claude mid-reply asks first (archiving stops the reply there); an idle chat still archives at once (`archive`, `TestArchiveAsksWhenBusy`). An archived chat no longer adds to "finished today" in the progress strip: it is put aside, and reopen + close would have counted it twice (`externalClosedMsg.countsDone`, `TestArchivedNotCountedDone`).
- **Then (2026-12-04): "⌃Space W then a does not archive."** activity.log: dialog opened 13:29:49, the only key logged before Esc (13:29:54) was none at all, so the `a` never reached cs (every key in the dialog is logged as `key … [confirm-dialog …]`). The third answer is now `z`, same letter as ⌃Space Z, and Shift+Z works too (`HandleKeyPress` matches it case-insensitively). Guard: `TestCloseDialogZArchives` drives ⌃Space, w, z through `handleKeyPress` on its own tmux server and checks the session is killed and archived; it fails with the old `a`.
- **Then (2026-12-04): "/exit doesn't put the session in Recently closed."** Only ⌃Space W recorded a close; `/exit` inside a tile just logged `session gone` (cc_practice-stack_i3639, 14:29:08) and the chat was nowhere to reopen. Now a Claude tmux tile that disappears is noted as closed when its tmux session is really gone, cs didn't close it itself (`justClosed`), and the same conversation isn't listed under another name; terminals are skipped. Background tiles count once their /exit closed them (`session.IsClosed`). Log line: `session ended on its own (/exit): <name>, kept under Recently closed`. Files: `app/app.go` (`endedOnItsOwn`, `logSessionChanges`). Guard: `TestExitedTileGoesToRecentlyClosed` (fails without the fix).

### → didn't fill "Resend your message to try again" (2026-12-08)
- **Saw:** after "API Error: Connection refused" a tile's prompt showed "❯ Resend your message to try again"; → did nothing (#3689 tile, 19:58:29; keys.log shows both → reached the tile).
- **Cause:** not cs. Claude Code draws that line as placeholder text in the empty prompt (its `JCo` hint map, 2.1.337); → and Tab can't take a placeholder. The resend is ↑ (recall last message) then Enter.
- **Fix:** in a tile whose prompt row is exactly one of the resend hints ("Resend your message to try again", "Once fixed, resend your message"), → pastes the chat's last typed message that Claude never answered, read from its transcript (pane pid → `~/.claude/sessions/<pid>.json` → `session.LastUnsent`), as one bracketed paste so line breaks stay. No such message (the failed send was an answer to Claude's question, or a pasted block) → "continue". Typed text, an empty prompt, terminals and option+→ are untouched (`rightFillsLast`, `app/resendhint.go`; `app/livepane.go`). activity.log "→ in X on Claude's resend hint: filled …"; keys.log stage `fill`.
- **Came back same day:** the first fix sent ↑, which showed an old message from another chat (#3711): Claude's ↑ history is the whole project's, not the chat's.
- **Pasted images:** a message with a pasted image is stored as a list (text + image), so it was skipped and → filled "continue". Now its text comes back with the `[Image #N]` tags dropped; the image itself can't be put back.
- **Came back (2026-12-27): → did nothing on "Once fixed, send a message" (#4162, #4170).** Claude Code 2.1.358 reworded the hint, so the exact match missed it. Added "Once fixed, send a message" to `resendHints`; the old wordings stay (the new form of "Resend your message to try again", if any, was not found in the 2.1.358 binary). Those tiles stopped mid-task on "This session belongs to another account", with no unsent typed message, so → fills "continue". The same miss stopped the automatic continue after an account switch: `answerOwnerDialogs` (`app/owneraccount.go`) uses `resendHintIn` when the refused line isn't on screen. Live after the fix: 14:02:20, #4162, #4167, #4170 and #4183 each got `continue` on their own. Guard: `TestOwnerNoticeMidTaskHint`. So the next rewording doesn't break both again, dim prompt text that asks to send a message now counts as the hint whatever its exact words (`resendHintShown`), but only right after an API error or the account notice: Claude's own suggestions ("send the message to …") are dim too and → must still take them. A hint wrapped by a narrow tile matches as well. The runner leaves a chat alone when Claude had finished its turn and only a command was refused (`session.TurnFinished`, `TestTurnFinishedIn`).
- **Came back (2026-12-27 20:25): → did nothing on "Send a message to try again" (glitchgrab #1077, #1079).** The 2.1.358 form of "Resend your message to try again", shown after "API Error: The response stopped arriving". The any-wording fallback missed it too: 2.1.358 marks an API error with "∷", and `sendFailedLast` only knew "⏺" and "●", so it read the step above the error. Fix: the wording is in `resendHints`, and "∷" counts as a step there. These replies were cut off midway, so → fills "continue".
- **Guard:** `TestRightFillsLastOnResendHint`, `TestLastUnsentIn`; live paste into a throwaway pane kept both lines. After a Claude update, check the hint texts are unchanged.

### Tile vanished after /login, not in Recently closed (2026-12-08)
- **Saw:** #3703's tile (practice-stack) disappeared after `/login` there; it showed "needs you" and couldn't be reopened from Recently closed.
- **Cause:** Claude itself exited right after "Login successful" (14:03:09; its pane had "Update installed · Restart to update"), so its tmux session closed. For one refresh `claude agents` still listed the exiting process as `pid-91886` (same chat id), so the /exit check skipped the tile ("still open under another name"); then the `pid-` entry went, and KindTerminal entries were never recorded.
- **Fix:** a KindTerminal entry with a chat id (a Claude in another terminal, or a tile's exiting Claude) counts when it ends; shells have no chat id. Skipped if closed with ⌃Space W (any of its close keys, ghost key included) or already archived (`endedOnItsOwn`, `app/app.go`). #3703 added back by hand.
- **Guard:** `TestClaudeExitedViaGhostGoesToRecentlyClosed`.

## Restart: issue runner started 6 new issues on top of the reopened tiles (2026-12-08)

- **Seen:** practice-stack had 6 issue tiles before a Mac restart; after it, 14. Log: `17:01:47 lost tiles: reopened …` (8 practice-stack tiles), then `17:01:59 daemon: practice-stack: 0 running, 6 free` → queued #3714 #3722 #3724–#3727.
- **Cause:** the issue runner (`cs --issues-daemon`, launchd at login) started at 17:01:36, 11s before cs. Its scan listed the sessions (none yet), then spent ~12s in `gh issue list` and used that stale "0 running" after cs had reopened the tiles.
- **Fix (`app/issuesdaemon.go`):**
  - The runner starts no issues while `live-tiles.json` names an older tmux server than the one running now (or none runs). That means cs hasn't reopened the restart's tiles yet. Log: `not starting issues yet: N tile(s) open before the restart aren't reopened yet`.
  - After a fresh `gh issue list` it counts sessions again on the next tick instead of using the count from before the fetch.
- **Guard:** `TestIssuesWaitForTilesToReopen`.

## Archived under the old name after /rename (2026-12-08)

- **Seen:** a chat was renamed with `/rename` to `dpdp-dpa-compliance-review`. Archiving it in cs showed the old name `last-time-we-have-meeting`.
- **Cause:** not cs. cs saves the tile's name at the moment it is archived. The shared naming hook `~/.claude/hooks/auto-session-name.sh` sends its own name (`🟢 <slug>-#<issues>`) on every prompt, so the next message after a `/rename` put the old name back.
- **Fix (in the hook, `~/claude-config`):**
  - When the transcript's last `custom-title` isn't what the hook last sent (with or without its 🟢/🔴 dot), the user renamed the chat. That name becomes `.base`.
  - Issue numbers seen before the rename go to `.renamed-skip`, so they aren't appended again. Issues seen from then on are still added.

## Account switch: every tile asked "This session belongs to another account" (2026-12-08)

- **Seen:** after switching from pradip@ to support@, each chat started as pradip@ stopped at Claude Code's question "This session belongs to another account" the next time a message went in (including cs's own `continue` and `/remote-control`). The user picked "Copy to support@… and continue", then "Continue" on "Copy this session to support@…?", in every tile.
- **Fix (`app/owneraccount.go`, run by the issue runner every second on its own goroutine):** in every `cc_` tile whose last thing on screen is one of those two questions, cs moves to "Copy to <account> and continue", or to "Continue" on the copy question, and presses Enter. It logs `chose "…"` and resets the `/remote-control` retries, so Remote Control comes back on.
- **No question open yet:** Claude shows only the notice "…belongs to another account, so nothing was sent" on the first message, and opens the question on the next one. cs sends again, at most once per 10 minutes per tile:
  - the refused message itself, or
  - `continue` when the chat is stopped on a usage limit and the refused line was cs's `/remote-control`, or
  - the chat's own unanswered message (as → fills) when the refused line has scrolled away but the prompt shows "Once fixed, resend your message" (#3729).
  An idle chat whose only refused line was a command is left alone.
- **Usage-limit menu after the copy:** when every saved account is on its limit, the carried-on chat opens Claude's "What do you want to do?" (`/rate-limit-options`). cs picks "Wait here, then continue automatically at <reset>", never "Switch to usage credits" or "Upgrade your plan", which cost money (#3730). It waits until the menu has been open untouched for 45s, so someone who opened `/rate-limit-options` on purpose (to buy credits) still gets to choose.
- **Not answered:** "Copy this session to Claude Desktop?" (no account in it), the red notice line alone (no question open), and the "Continue, and don't ask again" option, which would change a saved Claude setting.
- **Came back (2026-12-09, #3745): the second question stayed open.** The check ran inside the runner's main loop, which blocks 20-30s while it lists issues, so the user answered by hand first. Now it runs on its own 1s ticker (`watchOwnerDialogs`); it hands `/remote-control` retry resets to the main loop over `rcReset`, because only the main loop touches `rcTries`.
- **Came back again (2026-12-09 12:10, #1306): copy question left on "Go Back".** cs answered the first question, then not "Copy this session to …?": the tile's own lines under it (title rule, caveman status, "auto mode on", "✔ Update installed") put "Enter to confirm" more than 6 lines from the bottom, and cs looked only that far. It now looks through the last 12 non-blank lines, and stops at Claude's prompt or output (`❯`, `∷`, `⏺`…): an open question hides the prompt, so anything like that below the footer means it was already answered. Guard: `TestOwnerDialogKeysUnderStatusLines`.
- **Never presses keys while the user does:** cs answers only after the same question, with the same option highlighted, sat still for 3s (`dialogSettled`); a key press by the user starts the wait again. On 2026-12-08 23:14 the user and cs pressed keys in the same second.
- **Faster (2026-12-14 13:58, "it is doing his continue thing, but it is slow"):** the switch to the second account took ~8s per tile: two questions, each 3s settle + 3s pause after answering. Now the settle is 1s unless the user pressed a key in that tile from 1s before the question opened (the "continue" typed to open it doesn't count), and the pause is 2s: ~4s per tile. User keys come from `logKey` "queue" (`userKeyAt`, `app/keylog.go`). The question cs just answered, still on screen within 15s (Claude slow to redraw on a loaded Mac), waits 5s, so keys never land in the next question. Guards: `TestDialogSettledQuickWhenUserAway`, `TestDialogNotAnsweredTwiceWhileRedrawing`.
- **Resend limit survives restarts:** the 10-minute limit is kept on the tmux session (`@cs_owner_resent`), not in memory: a rebuild restarted the runner and #1045 got `continue` 3 times in a minute.
- **Guard:** `TestOwnerDialogKeys`, using the screen text from the user's screenshots; `TestDialogSettled`. Live check: a fake tile with both questions (copy one with "Go Back" highlighted and no numbers, as in the screenshot) was answered in 4s and 12s.

## Tile names turned into "continue-app", "usage-limit-reached-a-short" (2026-12-09)

- **Seen:** issue tiles first named from their task ("team-scope-on-tasks-still-#3771") showed names like "usage-limit-reached-a-short-#3771", "learn-new-skills-#3745", "continue-app-#3747", "stop-hook-feedback-prepare-app-#1306". 31 chats in 3 days.
- **Cause:** "Copy to <account> and continue" (answered by cs since the account-switch fix above) makes a NEW Claude session id. `~/.claude/hooks/auto-session-name.sh` names each session once, from its first prompt, and the copy's first prompt is `continue`, the usage-limit text or a hook's feedback.
- **Fix (in the hook, shared `~/claude-config`):** a session with no name yet looks in its transcript for an earlier session id (the copy keeps the original's lines), follows copies of copies back to the first chat (up to 6), and takes that chat's name, issue numbers and rename-skips. Existing 31 chats were given their first chat's name; the old ones are in `~/.claude/.session-named/<id>.base.pre-copyfix`. The tile title updates on the chat's next message.

## Reply asks "type /rc in this tile, then say "send proof"" (2026-12-10, #1311)

- **Seen:** Remote Control failed when a chat started (`remoteControlAtStartup` is on, but it sometimes fails), so Claude couldn't send images and ended with "⚠ Your action: 1. Type /rc in this tile, then say "send proof"". The user had to do both by hand.
- **Fix (`app/rcproof.go`, issue runner, every 15s):** an idle tile whose latest reply has that ask as a numbered step under "⚠ Your action:", with an empty input box: cs types `/remote-control`; once "/remote-control is active" is on screen it types `send proof`. Not connected after 90s → typed again, at most 3 times (kept on the tmux session, `@cs_rc_proof`, so a restart doesn't repeat it), then logged as given up. Anything sent after the ask (the user's own message) stops it. The ask quoted in prose (outside the action list) is ignored, so a chat explaining it isn't set off.
- **Guard:** `TestRCProofStep` (the #1311 screen), `TestRCProofDue`. Live check: a fake tile with the ask received `/remote-control`, then `send proof`, then nothing more.
- **Came back (2026-12-13, #3894): the user typed /remote-control and "rc done send proof" by hand.** The reply never asked for /rc: it wrote "Proof (image cards not available in this session)", listed the shots as bare paths (one wrapped before ".png") and said "Your action: none", so the ask match missed. Now an image path standing on its own line in the latest reply counts as the same ask (`unsentImage`): cs types `/remote-control`, then `send proof`. A path inside a sentence, or a non-image path, doesn't. Guard: `TestRCProofBareShots` (the #3894 screen).
- **Came back the same hour (14:02, cc_abhyaiska_i1338): a tile sat on Claude's Remote Control menu.** Two causes. (1) The bare-path check above read a `.jpg` path in the tile's last *tool output* (an `ls` after "send proof") as an unsent shot, though the proof had gone at 13:38; now only lines indented like reply text (≤2 columns) count. (2) `/remote-control` typed into a chat that is already connected opens a menu (Disconnect / Show QR code / Continue, "n to close") that waits for a key. Now cs closes a menu it opened in the last 10 minutes with `n`; the menu counts as "connected", so if a real ask is waiting it types `send proof` right after. Every `/remote-control` cs types (this ask, and the account-switch retry in `limitresume.go`) is marked on the tmux session (`@cs_rc_typed`, `markRCTyped`); a menu the user opened is left alone. activity.log: "closed the Remote Control menu cs opened" / "Remote Control was already on (its menu opened)". Guard: `TestRCMenu`, `TestRCProofIgnoresToolOutputPath` (both from that tile's screen). Not seen live yet: the user closed that one by hand 40s before the build landed.
- **Came back (2026-12-14 16:53, #3911): the user typed /remote-control and "send proof" by hand.** The tile is 59 columns, so Claude wrapped the step as "2. To show the inline before/after pictures here, type" / "/rc in this tile, then say "send proof"." The match looked for `/rc` only on the numbered line; wider tiles (#3912, #3867) were answered the same minute. Now `/rc` counts anywhere in the step's own lines, up to a blank line or the next numbered step (`rcProofAsk`). Guard: `TestRCProofStep` "/rc wrapped" (that tile's screen) and "/rc in next step".
- **Came back (2026-12-14 21:37, #3782): cs typed nothing.** The ask was unnumbered, on the heading line itself: "⚠ Your action: if you're reading this away from the Mac, type /rc in this tile, then say "send proof" again." Only a numbered step under the heading matched. Now the heading line counts as the step too (`rcProofAsk`). Only a line that starts with the heading: on 22:21 the first version also fired on cc_claude-squad, whose reply quoted "under `⚠ Your action:`, like `1. type /rc…`" mid-sentence. Also: an ask spelling out `/remote-control` instead of `/rc` counts. Guard: `TestRCProofStep` "inline on heading" (that tile's screen), "inline none", "heading quoted in prose", "bold heading", "/remote-control spelled out".
- **Came back (2026-12-14 21:54, #3781): a numbered "1. Type /rc, then say "send proof"" sat unanswered.** The ask matched; the tile was skipped. Claude's `claude agents` said **busy** because a background shell was still running ("done 9:54 PM · 1 shell still running") though the turn was over. Now a busy tile counts as finished when Claude's end-of-turn line ("· done 9:54 PM") is right above the input box and no "esc to interrupt" spinner is on screen (`turnEnded`, `app/rcproof.go`). Guard: `TestTurnEnded` (that tile's screen). The same check now lets the account-switch `/remote-control` retry and `/reload-plugins` reach such tiles (`limitresume.go`). Not seen live yet: the user typed /stage before the build landed.
- **Came back (2026-12-15 15:10, #3823): cs typed neither /rc nor continue.** The reply's action list had "1. Type /rc in this tile, then say "send proof"" and "2. When your usage resets, say "continue"". The turn ended on "✻ Waiting for 2 background agents to finish" (subagents still running), Claude said busy, and `turnEnded` only knew "· done 9:54 PM". Now that line counts as the end of the turn too (`turnDoneRe`). And a step under "⚠ Your action:" asking to say continue once the usage resets is answered: alone, cs types `continue` (a limit still on prints its notice and `limitresume.go` takes over); with the /rc ask in the same list, cs sends "send proof, then continue" (`continueAsk`, `proofMessage`, `app/rcproof.go`). Guard: `TestWaitingForAgentsEndsTurn` (that tile's screen), `TestContinueAsk`. activity.log: "reply asks to say "continue" when the usage resets, typed continue".

## Sending a WhatsApp message took a session minutes in Chrome (2026-12-12)

- **Asked:** every message meant opening WhatsApp Web, searching the contact, typing line by line and checking the send. The user wanted to scan a QR in cs once and have cs send directly.
- **Built:** Ctrl+Space B (`app/whatsapppanel.go`) shows the QR; the issue runner links and keeps the connection (`session/whatsapp`); sessions run `cs whatsapp send --to … --text …` (`whatsappcmd.go`). Next steps (drafts, auto-replies): `docs/fork-requirements.md` → WhatsApp.
- **Guards:** a name matching several chats is refused, never guessed; a message not picked up in 30s is taken back, so it can't go out later unseen; one message per 3s at most; closing the QR window unscanned stops the pairing. `TestResolve`, `TestFindChatsExactFirst`. Live: WhatsApp returned a real QR in 2s (temporary folder, nothing linked).

## WhatsApp linked, but a session still couldn't read a reply (2026-12-12)

- **Seen:** after scanning, the blog-tracker session ran `cs whatsapp` to check whether Siddhi replied; it could only send, and `cs whatsapp chats 70307` (part of her number) found nothing.
- **Cause:** slice 1 built sending only; nothing kept incoming messages, and chat search matched names only.
- **Fix:** the runner stores the last 200 text messages per chat (live, plus WhatsApp's history at linking) in `~/.claude-squad/whatsapp/messages/`; `cs whatsapp read <chat>` prints them; search matches part of a number. Direct chats that WhatsApp addresses by a private "lid" id are stored under the phone number when WhatsApp gives it, so a number finds them.
- **Not covered:** messages from before the runner had this build (23:42) need a re-link to come back. Guard: `TestDraftFlow`, `TestResolve`.

## Group messages showed a number instead of who sent them (2026-12-13)

- **Seen:** after a re-link, `cs whatsapp read "PracticeStacks Marketing"` listed senders as `+135540645081092`, so a session couldn't tell whether Siddhi had replied.
- **Cause:** in groups WhatsApp names senders by a private "lid" id, and history messages carry no push name. The stored sender was that raw id.
- **Fix:** the runner keeps `~/.claude-squad/whatsapp/names.json` (id → name) from saved contacts (under both phone number and lid), history push names and live messages; `cs whatsapp read` shows the name. Old stored messages get names too, since it's applied when reading. Guard: `TestDisplayFromNames`.
- **Not covered:** the history from the 08:32 re-link stopped at 1–2 Nov (5 chunks), and Siddhi's 12 Dec message in the group never arrived, so "nothing stored" must never be read as "no reply" (skill says so).

## Every `cs` command restarted the issue runner, cutting WhatsApp's history short (2026-12-13)

- **Seen:** while WhatsApp was sending history after a re-link, the runner restarted every 20–30s ("daemon: newer build installed, restarting"); the stored history stopped at 1–2 Nov.
- **Cause:** `~/.local/bin/cs` rebuilt and replaced `cs-fork` on every launch, including `cs whatsapp read` and other one-shot commands. A new file (new mtime) makes every running cs and the runner restart, dropping the WhatsApp connection mid-sync.
- **Fix:** the launcher and `app/selfupdate.go` hash the unsigned build and install it only when it differs from `cs-fork.sum`.
- **Tried, doesn't work:** asking the phone for a chat's newest messages (on-demand history) needs a real message id as the anchor; a made-up or empty id gets no answer. A real old id answers in 2s, but only with older messages. The history log line now shows sync type, chunk and newest date.

## A session couldn't hear a voice note (2026-12-13)

- **Seen:** Rajan sent a 1:06 voice note; `cs whatsapp read` showed his texts up to 10:33 and nothing after, and the session asked the user to download it.
- **Cause:** cs stored text messages only; voice notes, photos, videos and documents were dropped without a trace.
- **Fix:** every non-text message is stored as a line (`[photo] caption`, `[document GST.pdf]`). Voice notes from the last 7 days are downloaded by the runner and transcribed on this Mac (ffmpeg + `whisper-cli`, multilingual `ggml-small.bin`, language detected per note; one at a time; audio deleted after). `cs whatsapp transcribe <file>` does the same for a downloaded note. Guard: `TestMediaText`.
- **Not covered:** a note that arrived before this build isn't stored and can't be fetched again (see on-demand history above); download it and use `transcribe`. Hindi comes out in Devanagari.
- **Came back as wrong words (2026-12-13):** `ggml-small.bin` got Hindi badly wrong ("ख्लाएँईदेदा" for "client data de deta") and looped on an 88s video ("बिसिस्टम अपने" repeated). **Fix:** `whisperModel` now prefers `ggml-large-v3-turbo-q5_0.bin` (574 MB, in `~/.claude-squad/whatsapp/`; small is the fallback) and whisper gets a Hinglish `--prompt` so English words stay in English ("client data", "confirm", "point discussion"). Language stays `auto`: pure English notes come out in English. 1-3s per short note, 8s for 88s on M4 Pro. Model URL is in the "no whisper model" error.
- **Came back as wrong words (2026-12-13, Rajan's 1:23 English note):** turbo heard "task" as "tax" 6 times ("my tax is showing to them") and Sarvam got it right. **Fix:** the whisper hint now names CA-firm words (task assign, compliance, GST return, ITR filing, TDS…; fixed "IT archiving" → "ITR filing"), and `cleanTranscript` sends the text to the local Ollama model (`qwen2.5:7b`, same pick as the draft check) to fix misheard words: 5 of 6 "tax" → "task" on Rajan's note. Kept only if `acceptCleanup` sees the same transcript (length ±20%, 70% same words), else whisper's text. Mostly-Devanagari notes skip it: qwen broke "बंद" → "बनदर". No model, Ollama down or `CS_TRANSCRIPT_CLEANUP=off` → whisper's text. Guard: `TestAcceptCleanup`, `TestMostlyDevanagari`.
- **14b tried for Hindi (2026-12-13):** on 8 Hindi notes (5 noisy test notes + 3 real) `qwen2.5:14b` fixed 4 words ("जी ये सती" → GST, "खृतिया" → कृपया, पोटल → पोर्टल, आपा → आपका) but broke 3 ("देता है" → "देता हूँ", "common email" → "कमन इमेल", word order) and missed "स्काफ/तास" (staff/task); 7b was worse. Hindi skip stays. On Rajan's English note 14b fixed all 6 "tax" (7b: 5), so the clean-up now prefers 14b (`cleanupModels`, 17s, background); the draft check still prefers 7b (`checkModels`). Shared lookup: `installedModel` (`drafts.go`). `CS_CLEANUP_MODEL=<ollama model>` picks another.
- **Hindi notes go to Sarvam (2026-12-13, user's choice: paid, audio leaves the Mac, Hindi only):** whisper first; if its text is mostly Devanagari and a key is set (`SARVAM_API_KEY`, else `~/.claude-squad/whatsapp/sarvam-key`), the wav goes to Sarvam `saarika:v2.5` in 25s pieces (its REST limit is ~30s) and its text is kept; any Sarvam error → whisper's text, logged "Sarvam failed, kept whisper's text" in activity.log. English notes stay local (whisper + 14b clean-up). `CS_SARVAM=off` turns it off. Tested: noisy Hindi notes and the 88s Hindi video came back word-perfect (16s); one noisy note lost "टास्क" ("साथ") that whisper got. Guard: `TestSarvamTranscribeChunksInOrder` (fake server), `TestSarvamKeyFromEnv` (`session/whatsapp/sarvam.go`).
- **Found while testing: Hindi notes came out in Urdu script.** The all-Latin hint ("Hindi aur English mix baat-cheet…") made whisper write the 88s Hindi video in Urdu letters even with `-l hi`, so it missed the Hindi path. Hint now starts in Devanagari ("हिंदी और English mix बातचीत…"), which also fixed "स्काफ/तास" → "staff/task". Safety net: Urdu-script output is asked again with `-l hi` (`mostlyUrdu`). Guard: `TestMostlyUrdu`.

## Issue picker ticked 4–5 issues with only 3 slots free (2026-12-13)

- **Seen:** limit 6, 3 sessions running in practice-stack; pressing N ticked 4 issues instead of 3.
- **Cause:** the picker opened by hand ticked `IssuePickDefault` (5, minus busy/skipped ones); only the auto loop passed the free slot count.
- **Fix:** opening by hand ticks limit − running (`freeSlotTicks`, same count as the auto loop); none free ticks nothing. The limit line shows "3 running, 3 free". Guard: `TestTickLimitFreeSlots`.

## "@Siddhi" in a group message didn't tag her (2026-12-13)

- **Seen:** cs sent "Good morning @Siddhi Bhosale, …" to PracticeStacks Marketing; WhatsApp showed it as plain text, no highlighted name, no notification for her.
- **Cause:** cs sent plain text. A WhatsApp mention is "@<member id>" in the text plus that id in the message's mention list.
- **Fix:** in groups `send` looks up the members and their names (names.json under phone and private group id), turns "@Full Name" or a unique "@FirstName" into a real mention, and prints `mentioned: …`. A name two members share, or part of a word, is left as text. `read` shows incoming mentions as "@Name" instead of the id. Guards: `TestMentionText`, `TestDisplayMentions`.

## A WhatsApp reply didn't reach the session that wrote the message (2026-12-13)

- **Seen:** the #3892 tile sent Sagar Sir sign-in steps; he answered "Its sorted now", then "Kal afternoon me it started working agn" 5 s later. The tile never knew; the user had to type "check he reply" into it.
- **Cause:** cs only stored replies. Drafts happened only for chats linked to a project in the WhatsApp window, written by a fresh Claude without the session's context.
- **Fix:** `send` from a Claude tile records tile → chat for 24 h (`watches.json`). The runner waits for 20 s of quiet after the person's last message, then types a short alert into that tile (count + chat name only: the sender's text never goes into the prompt, since the tile's Claude runs commands and the text is untrusted; it reads them with `cs whatsapp read`), which drafts and asks Send / Edit / Don't send. In groups only messages that tag/quote the user or come from someone the tile tagged. `send` refuses (prints the new messages) when the chat got messages the tile hasn't seen since its last `read`/delivery; `--force` overrides. Closed tile → a draft in the WhatsApp window. A watched chat doesn't also get a linked-chat draft. Guards: `TestUnseenAfterSend`, `TestDeliverReplies`.
- **Not covered:** the stale-draft check runs for direct chats only; in groups the late message still reaches the tile.

## Account switch: tiles stuck on "This session belongs to another account" again; new account marked limited (2026-12-13)

- **Seen:** at 13:03 cs switched support@ → pradip@ on the 13:30 limit. Every tile then sat on Claude's account question until the user clicked "Copy to pradip@… and continue" and "Continue" by hand. `cs account list` showed pradip@ "limited until 13:30" too, and the log said "no other saved account has room".
- **Cause 1:** Claude changed the question's footer to lowercase ("enter to confirm · n to exit" / "· n to cancel"); cs matched only "Enter to confirm", so it never saw the question.
- **Cause 2:** which account a limit notice belongs to was kept in memory only. cs restarted at 13:03:56 (a new build) and a tile still showing support@'s notice was counted against pradip@.
- **Fix:** the footer is matched case-insensitively (`TestOwnerDialogKeysLowercaseFooter`, the user's screen). Limit owners are kept in `~/.claude-squad/limit-owners.json` (day-old ones dropped; tests never touch it). Live: 13:11:48–55 cs answered both questions in #3892, #3893, #3894 within 7s.
- **Primary account (asked the same day):** `cs account primary <name>` (set: main = support@). When cs moved off it on a limit, the runner moves back once its reset + limitMargin passed (`backToPrimary`, every 15s), clears its recorded limit, and the tiles' account questions are answered as above. `cs account list` marks it.
- **Log lines to read next time** (`grep account: ~/.claude-squad/activity.log`): `limit notice until HH:MM first seen, counted against <name>`, `<name> marked limited until`, `answered Claude's question … "Copy to <email> and continue"` / `"Continue"`, `primary <name> reset at …, switched back from <name>`, and `Claude's account question is open but cs can't read it, not answered (last lines: …)`: that last one means Claude changed the question again; the lines show its new shape (emails masked).
- **Not covered:** cs can't ask Anthropic how much quota an account has left; it knows a limit only from the notice on a tile.
- **Came back (13 Dec 13:35): "very slow".** Live it worked: Rajan's 13:32 "Smjhe nhi" reached the tile at 13:32:35 and the answer went out 13:32:55; his 13:34 pair at 13:34:46, answer 13:35:10. The fixed 20 s quiet wait was most of it: cut to 8 s (`replyQuiet`). A message after that is still caught at send (`Unseen`).

## Tiles froze on "Save and close the editor to continue…" (2026-12-13)

- **Seen:** practice-stack_4 (morning), then practice-stack and abhyaiska_i1336 at 13:35: the tile took no keys; VS Code had a prompt file open holding only `11;rgb:213d/2743/33e7` / `gb:213d/2743/33e7`.
- **Cause:** the terminal's answer to a background-colour query (`ESC ]11;rgb:…` ended by BEL) reached Claude's prompt as typed input. BEL is Ctrl+G, Claude's "edit prompt in $EDITOR" (`code -w`), so it opened VS Code with the reply's text and waited.
- **Fix (`app/editorwait.go`, every 5 s from the 1 s owner-dialog watcher):** a `code -w` wait whose prompt file holds nothing but that colour reply is ended; Claude reads the file back and carries on. A file with real text (someone pressed Ctrl+G on purpose) is never touched. Log: `stuck on "Save and close the editor" opened by a stray terminal colour reply`. Guard: `TestJunkPrompt`; live: a fake junk wait was closed, a real one kept.
- **By hand:** `ps -axo pid,command | grep "code -w"`, check the file, kill the `bash …/code -w` wrapper.
- **Came back (13 Dec 13:43): the user answers too.** Rajan asked "Which AI…?"; the user answered from the phone ("i buided one for me sir", "batau banau kya") while the tile could have sent its own draft. Now a live message the user sends in a watched chat (`IsFromMe`, not marked `ByCS`: messages sent through cs carry it) cancels the pending alert; a tile already alerted gets "[WhatsApp] The user replied … themselves … Drop any draft"; and `send` refuses a draft written before the user's own reply (`Unseen` counts it). Guard: `TestUserRepliedByHand`.
- **Came back (13 Dec 13:46): a group the session never messaged.** The user gave the blog-tracker tile a screenshot of PracticeStacks Marketing; Siddhi's 13:38–13:45 questions there went nowhere (that group's last cs message predates watching) and her screenshots were stored as bare `[photo]`. Now `cs whatsapp watch "<chat>"` makes the tile it runs in follow a chat (a group: every member's messages, `All`); recent photos (≤2 days) in followed chats are saved to `~/.claude-squad/whatsapp/photos/` (kept 7 days) and the line reads `[photo] … (file: <path>)`. The skill tells a session handed a WhatsApp screenshot to run `watch`. Guard: `TestWatchChatGroupAll`. The Marketing group was pointed at cc_practice-stack_4 by hand and her 3 messages handed over.

## Typing went to cs shortcuts after a tab switch; "o" opened a tile full screen (2026-12-13 13:46)

- **Seen:** the user was typing; the screen turned into one tile full screen with tmux's green bar ("❯ n"), and they closed the whole terminal to get cs back.
- **Cause:** at 13:46:41 the project tab switched to practice-stack (no click or key logged for it). `switchProject` kept only `instanceChanged`, which turns typing off when the selection moves ("typing off: selection moved"). The next letters (13:46:53) went to cs as shortcuts; `o` opens the selected tile full screen (`list.Attach`, Ctrl+Q back), and its help screen shows only the first time ever.
- **Fix:** a tab switch while typing gives the keyboard to the new tab's selected tile (`autoFocus`), as a click does. Full screen now shows "Ctrl+Q: back to cs" in yellow in tmux's bottom bar (`ExternalSession.Attach`).
- **Not known:** what switched the tab at 13:46:41 (right after a 32 s space hold for voice in cc_claude-squad). If it repeats, `grep "project ->" activity.log` and look at the lines just above it.

## A customer could tell WhatsApp replies were AI (2026-12-13)

- **Seen:** CS Adv Rajan Kumar asked "Ye reply which software se de rhe" after paragraph-long, polished replies (13 Dec 11:07, 13:31, 13:32, 13:43).
- **Fix:** the shared doc (`~/.claude/docs/whatsapp-message.md`, "Sound like the developer") and the whatsapp skill now describe the developer's own style, read from his typed messages in several customer chats: one short lowercase line of 3–8 words, split into 2–3 messages, the customer's language, "sir", no bullets/quoted setting names/explanations, offer more as a question. The WhatsApp-window draft prompt (`writeReply`) asks for the same.

## Sessions could only reply, never react (2026-12-13)

- **Asked:** Siddhi answered "i will just update the early posts, no new post for this." A 👍 was the right answer; a session could only write a message.
- **Built:** `cs whatsapp react --to <chat> [--emoji] [--id]` reacts to their latest message (or one by id). Allowed: 👍 🙏 🎉 👏 ✅; ❤️ and everything else refused (customers misread a heart). Records now keep the sender's id (needed to react in a group); older ones are matched to a group member by name. The doc and skill say when to react instead of replying, still behind Send / Don't send. Live: 👍 on Siddhi's 14:04 message in PracticeStacks Marketing.

## "mv: rename cs-fork.new … No such file" (2026-12-13 14:05)

- **Cause:** two `cs` commands launched together both built into `~/.local/bin/cs-fork.new`; the first moved it, the second's `mv` failed.
- **Fix (launcher, outside the repo):** each launch builds into its own `cs-fork.new.<pid>`. Two parallel `cs whatsapp status` ran clean, no temp file left.

## Clicking "↑N" on the status line pushed nothing (2026-12-13)

- **Seen:** 14:13:32-38 the user clicked the "↑102" push button on the bottom line (practice-stack) eleven times; nothing happened. A click at 14:14:17 then worked (confirm, "pushed 102 commits").
- **Cause:** the status line is row 78 of a 79-row window, but all eleven clicks arrived on row 77 (activity.log "click 14..17,77: no tile there"), one row above. Only the exact last row was checked, and its buttons are one row tall.
- **Fix:** a click on the key-bar row (the row above) hits the same buttons (`↓N`, `↑N`, PR, ↻); nothing on the key bar is clickable, and push/pull still ask first (`app/app.go`). Status-line clicks are now logged: "click x,y: status line button".
- **Not proven:** why the pointer landed a row high (a pointer near the top edge of the bottom row is the likely reason). If "no tile there" shows up again on row 76 or above, the view is shifted, not the pointer.

## A WhatsApp review message was one unreadable block (2026-12-13 14:22)

- **Seen:** the blog tracker sent Siddhi 3 fixes as one paragraph with "a) … b) … c)" inside the sentences.
- **Fix:** the doc's "Several points" rule (from the developer's own multi-point messages: intro line, then one numbered point per line, links on their own line) plus the skill and the WhatsApp-window draft prompt. `cs whatsapp send` now refuses a paragraph over 160 characters holding 2+ inline points (`InlineList`, `--force` overrides). Guard: `TestInlineList`.

## Sessions couldn't reply to a specific message; several tiles on one group (2026-12-13 14:27)

- **Seen:** Shekhar wrote "@Naresh Bhosale Invited to chat" in PracticeStacks Team; the session answered with a plain message, not a WhatsApp Reply to his. Three tiles follow that group, but cs kept one tile per chat (the latest sender took the group over).
- **Fix:** `send --reply-to latest|<id>` quotes the message (ContextInfo stanza id + quoted text + participant; in groups the sender is found by stored id or by name among members); `read --ids` shows ids. Watches are now per chat and tile; each incoming message is routed to ONE tile (`route`): the tile whose message it quotes, else the tile that tagged its sender, else (tags/quotes the user, a followed group, or a direct chat) the tile that wrote there last. Records keep `Tile` (cs-sent) and `For` (routed to). The alert lists the message ids and asks for a reply with `--reply-to`. Old watches.json entries are read as before. Guards: `TestRouteOneTile`, updated watch tests. Live: a quoted reply to the user's own chat.

## No record of which session messaged whom; Marathi answered in Hindi (2026-12-13 15:00)

- **Asked:** log every WhatsApp send with its session, so a later "reply to him" picks up that session's context. Sagar's 15:00 screenshot reached no tile: the 13:00 message predates watching and its tile (#3892) was closed.
- **Built:** `~/.claude-squad/whatsapp/sent.jsonl` gets every message/reply/reaction cs sends: chat, name, text (200 chars), tile, Claude session id, folder. `cs whatsapp history [chat]` prints it. A reply in a chat nobody follows goes back to the tile that wrote there in the last 7 days if it's still open (`adoptFromLog`, before the message is stored so photos are saved too). Guard: `TestAdoptFromLog`.
- **Language:** Prajakta wrote "Chat gpt wali ahe ge" (Marathi in English letters) and got Hindi back. The doc, skill and draft prompt now say: detect the real language even when romanized (ahe/ge/kay/la/zala = Marathi) and answer in it the same way.

## Sessions couldn't edit, unsend or attach (2026-12-13 15:37)

- **Asked:** edit a sent WhatsApp message like the phone's Edit, and "dig out" what else WhatsApp can do.
- **Built (`session/whatsapp/actions.go`):** `cs whatsapp edit` (own latest message or `--id`; refused after 15 min, WhatsApp's window is 20), `delete --confirm` (delete for everyone; refused without --confirm, shows the message), `send-file` (jpg/png/webp as a photo, anything else as a document, ≤64 MB, caption). All go through the runner, update the stored line ("(edited)", "[deleted for everyone]") and the sent log. Live in the user's own chat: photo sent, text edited, delete refused then done.
- **Not built:** pin (whatsmeow has no builder), star (phone-local), forward (send-file + text covers it).
- **Came back (13 Dec 15:40): messages too long to be typed.** A 1,100-character video brief to Prajakta ("as a human I can't type this big"). `send` and `edit` now refuse more than 450 characters (`TooLong`, links not counted; the developer's own longest work messages are ~350), suggesting 2–3 short messages, a file or a call; `--force` overrides. Doc, skill and draft prompt say the same. Guard: `TestTooLong`.

## Voice-note clean-up erased a tester's slips (2026-12-13, glitchgrab #1053)

- **Seen:** a tester read script versions aloud as voice notes to find where she stumbles; the local English clean-up rewrote her transcripts (two different readings came out word for word the same), and the audio was deleted, so nothing could be redone.
- **Fix:** whisper's raw text is kept on the message (`raw_text`) next to the cleaned text; `cs whatsapp read --raw` shows it plus the audio path; `cs whatsapp transcribe --raw <file>` prints it. Voice-note audio stays in `~/.claude-squad/whatsapp/media/` for 3 days (`AudioFile`, `cleanOldAudio`) so `transcribe` can redo it. Default output stays cleaned. Guard: `TestRawTextKept`.

## cs typed into a scrolled-up tile and the keys were lost (2026-12-13 21:51, #3906)

- **Seen:** #3906's reply asked "/rc, then send proof"; the user saw nothing happen. Log: 21:51:47 the user scrolled up in that tile (tmux copy mode), 21:51:52 cs typed `/remote-control`: in copy mode the keys move the scroll-back cursor, so it never reached Claude.
- **Fix:** `session.LeaveCopyMode` runs before every key cs sends to a tile (`PressKeys`, `SendKeys`, `PressEnter`, the issue-comment paste, the WhatsApp alert paste): a pane in copy mode is taken out first. Live: a pane in copy mode got `PressKeys` text, left the mode, text arrived; #3906's retry at 21:53:39 got Remote Control on and "send proof" at 21:53:54.

## Auto mode blocked a WhatsApp send as "Unsanctioned Communication" (2026-12-13 23:28)

- **Seen:** the glitchgrab tile tried to send Prajakta the chapter 4 note and link after the user typed "continue"; Claude Code's auto mode blocked both (the second used `--force`). After "send message" they went out at 23:29.
- **Cause:** no Send / Edit / Don't send question was asked; "continue" isn't permission to message a person, and `--force` looks like getting around a safeguard.
- **Fix (docs only):** `~/.claude/docs/whatsapp-message.md` → Never and the whatsapp skill: every send/react/edit/delete/send-file to a person goes through `AskUserQuestion` in the same turn; never `--force` past a cs check (links don't count toward length); after a block, ask instead of retrying.

## Asking Send for every message to a tester was too much (2026-12-13 23:56)

- **Asked:** the glitchgrab tile sends Prajakta chapter after chapter; the user wants it to talk to her directly, controlled per session.
- **Built:** `cs whatsapp allow --to <chat> [--hours]` records that THIS tile may message THAT chat without the Send / Edit / Don't send question, at most 12 h, and only while the tile is open (`grants.json`, `session/whatsapp/grants.go`); `allow --off` and `allowed`. Reply alerts say "AUTO-SEND IS ON"; `send` prints "(auto-send on until HH:MM)". Doc/skill: run `allow` only when the user's own message in that tile asks for it; deleting and other chats still ask. Guard: `TestGrants`.
- **Came back (14 Dec 00:08): tiles sat red on "…belongs to another account, so nothing was sent".** After the switch to pradip@ (support@ limited until 02:20), #3913 and #3918 never got the `continue` that opens Claude's account question: on narrow tiles the notice wraps after ", so", and cs matched ", so nothing" on one line. Now `isOwnerNotice` matches the wrapped line (`TestOwnerResendWrappedNotice`, the #3913 screen). Live: 00:10:09 both got `continue`, 00:10:16 "Copy to … and continue", 00:10:22 "Continue". The line is read joined with the next one, so a wrap after "account," or inside the head is caught too, and a reply that quotes the notice is skipped (`TestOwnerNoticeWrapsAnywhere`).
- **Came back (14 Dec 10:46): #3644 sat on "You've hit your 5-hour limit · resets 11:20am" after the switch.** cs switched to the second account and typed `continue` 70 ms later; Claude hadn't read the new login yet and refused it with the same limit. cs typed it only once, and after a restart it skipped the tile because the notice was the old account's. Now, while that limit line is last, cs types `continue` again every 20 s (3 tries), and a tile showing an earlier account's limit is carried on too (`movedOnFrom`, `TestMovedOnFromOldAccountsLimit`). Live: 10:50:14 `continue`, 10:50:18 "Copy to … and continue", 10:50:27 "Continue".

## "Will message you once it is live" was a promise nobody kept (2026-12-14 07:56)

- **Seen:** the #3923 tile told CA Rohit Kolte "today sir, will message you once it is live", then said "say 'send the steps' once it is live" under ⚠ Your action. The tile closes long before the deploy; the promise lived only in the user's head.
- **Why:** follow-up issues (`[Follow-up] … after #N deploys`) already wait for a merge and open a fresh tile, but nothing told a tile to file one after a WhatsApp promise, and auto-send was tied to the tile that was granted it, so a new tile would have had to ask Send again.
- **Fix:** the WhatsApp rules (`~/.claude/docs/whatsapp-message.md`, whatsapp skill) make a promise file the follow-up in the same turn (chat, reply-to id, wording, how to check it is live), after one question (Auto-send when live 6 h / Ask me then / No follow-up). `cs whatsapp allow --to <chat> --issue <follow-up#> --hours 6` books auto-send for the tile that issue will get (`session/whatsapp/grants.go`: `Book`, `Booked`); its hours start when cs opens that tile, and the booking lapses after 7 days. `cs whatsapp allowed` lists bookings; `allow --off --issue <n>` cancels. Test: `TestBookedGrantStartsWhenTileOpens`.
- **Changed (2026-12-20, Kolte group, practise_stack #4074 → follow-up #4094):** each promise filed a `[Follow-up] message …` issue that later started a whole tile to send one line, and those issues piled up ("there are a lot of issues"). Now the tile books it in cs, with no issue: `cs whatsapp when-live --to <chat> --after <owner/repo#PR> --text … [--auto]` (`session/whatsapp/whenlive.go`, store `whenlive.json`). The runner's once-a-minute block asks GitHub at most every 5 min per promise. It counts as live when the PR is merged and a production deployment (any env with "prod", not preview) made after the merge has success as its latest status and contains the merge commit (compare ahead/identical). Repos with no deploy records count as live 10 min after the merge. Then: auto sends it once (claimed before sending, 7:00-22:00, not while paused). It becomes a draft instead when the developer typed in that chat since the promise, or when the send fails. Ask → a ready draft (Kind PROMISE). A PR closed unmerged, or not live after 7 days, → a draft that says so. Checked live: #4052 → "deployed to prod-database", #4074 (open) → waiting. Tests: `session/whatsapp/whenlive_test.go`.
- **Came back (2026-12-20 12:04):** a resumed practise_stack tile (rules loaded before the change) still asked "Make a follow-up (issue)" to tell Olivia after #4095 deploys. Guard: PreToolUse hook `~/.claude/hooks/whenlive-gate.sh` denies an AskUserQuestion offering a follow-up issue for a message, and `gh issue create` / Glitchgrab create_issue titled "[Follow-up] message/tell/notify …", pointing at `cs whatsapp when-live`. Test: `whenlive-gate.test.sh`.
- **Came back (2026-12-24): booked messages stopped going out.** User: "I stopped the auto messaging, not the scheduling feature." Two were sent on 20 Dec, none after. (1) `whenLiveTick` also waited for the "stop auto" pause (on since 20 Dec 21:53), so 5 live ones sat waiting. (2) Any word typed in the chat after booking ("Ok") turned the send into a draft, and the next typed message dropped that draft ("you replied yourself"): 4 lost, 3 of them to Kolte. (3) A worker or database deploy counted as live about 3 min before the Vercel web app (#4145). Now the pause covers auto-replies and the campaign only, typing never holds a booked message or drops its draft, and where Vercel builds the repo its status on the deployed commit must be success (none yet = not live). 7:00-22:00 stays. Tests: `TestWhenLiveSendsWhilePausedAndAfterTyping`, `TestTypingKeepsPromiseDraft`, `TestLiveCheckWaitsForVercel`. Also `when-live --again --id <id>` books a cancelled or never-sent one again, and the list says "not sent" when its draft was dropped (`TestRebookPromise`). Worker-only deploys (no Vercel status) can come 5+ in a row, so the merge's own deploy is checked first (`TestLiveCheckManyLaterDeploys`). Live: all 5 held messages went out 25 Dec 07:01-07:04.

## Customer WhatsApp questions waited for the developer (2026-12-14 10:53)

- **Asked:** Abhyasika owners (e.g. Akash Jadhav, "Layout change karun dya ki") message simple how-to questions; answering by hand is chaotic. Drafts existed (slice 2) but no chat was ever linked (`links.json` missing), so nothing happened.
- **Built:** auto-reply, shipped off (`docs/fork-requirements.md` → WhatsApp slice 3). Live check, nothing sent: Sonnet 5.5 called Akash's real chat NONE (the developer had already answered), the fresh layout ask WORK with a good issue title, and "fees reminder kasa pathvaycha" ANSWER with a real guide link (200).
- **Bug found in that check:** Sonnet wrote a narration line before the label; the parser now looks for the label in the first lines. Guards: `TestParsePlan`, `TestAutoReply`, `TestBurstIsOneDraft`.

- **Review fixes (same day, before it was ever switched on):** the window's `m` (drafts) now beats a contact file's `Mode: auto` (stricter wins); labels must be alone on their line ("None of the guides…" was read as NONE); a WORK draft keeps title/summary and Enter files the issue before sending the holding reply; a told tile gets auto-send booked too; auto-send skips chats the user typed in during the last 2 min (was 10) and replies over `TooLong`/`InlineList`; the sent message id comes from the send result (unsend works on identical texts); only address-book names (`Chat.Saved`) link a chat, never the sender's own push/business name; manually linked chats get a contact notes file too.
- **Lead follow-up + full chat context (same day, 12:30):** quiet leads get a nudge as a draft (`leads.go`); Sonnet now sees which session sent each cs message, why, and what that session did (`chatcontext.go`); the Ollama pre-check is gone. Live check, nothing sent: Rajan's chat showed both sessions' task, reason and latest report; the 2 real quiet Abhyasika leads (42 and 44 days) both came back LEAD with Marathi nudges (one names a fee-slab plan; not checked against the app, so it stays a draft for the developer to judge). Guards: `TestLeadDue`, `TestParseLead`, `TestScanLeads`, `TestChatHistory`, `TestInternalRefsNeverAutoSent`, `TestStopLeadAndScanNow`, `TestDraftFlow` (NONE drops). A test flake this exposed: `TestDeliverReplies` ended while its draft writer still ran (now waits); `TestAutoReply` waited only 3 s for drafts on a busy Mac (now 20 s where one is expected).
- **Rajan's reply sat as a draft (13:00):** his chat was followed by a practice-stack tile that had closed, so the fallback made a plain draft, and practice-stack had no playbook. Fix: the closed-tile path links by saved name and runs auto-reply; practice-stack got `docs/whatsapp-support.md`; suggestions that fit an open issue are commented there. Also found: before the `TestDeliverReplies` fix, its leaked writer put an "Xlrate" draft into the real `~/.claude-squad` (env restored before it wrote); removed by hand. Guards: `TestWorkAskCommentsOnOpenIssue`, `TestTypingHoldsBatch`, `TestParsePlanIssue`.
- **Pradip (linked by hand at 13:27) got no reply (13:28–13:47):** (1) his message came under his LID and `findLink` compared only the chat/SenderAlt with a device suffix: now it matches the stored phone key (`TestFindLinkByLID`); (2) the "you typed here" guard was 10 min (now 2); (3) Sonnet called a vague ask DRAFT (now ask-back replies are ANSWER, and auto chats send DRAFT too: `TestAutoChatSendsUnsureReply`); (4) re-answering reused the old draft's id, so the new one stopped silently (now its own id, old draft dropped). Live: 13:48:06 cs sent "sure sir, what do you want to know?" on its own. **13:49 message lost to a restart:** the 20 s quiet-wait was in memory and the rebuild restarted the runner at 13:49:23; now `resumeWaiting` answers it on reconnect (live 13:51:37 → reply 13:52:06). Guard: `TestResumeWaiting`.

## Reply question had no auto-send options (2026-12-14 12:33)

- **Seen:** the #3927 tile asked "Reply Rajan" with Send / Edit / Don't send only, no `Send + auto 3 h` / `Send + auto 6 h`, though the doc and skill require those four options.
- **Why:** cs's own reply alert typed into the tile (`session/whatsapp/watch.go`) said "ask Send / Edit / Don't send"; that line in the prompt beat the doc. The NOT SENT error in `whatsappcmd.go` and `~/.claude/hooks/whatsapp-ask-gate.sh` said the same.
- **Fix:** those three and the `allow --off` message now name the four options in order, and the alert says to run `cs whatsapp allow --to <chat> --hours 3|6` before sending on an auto pick. The alert passes the chat's JID, so `resolve` now finds the chat name for a JID (grants showed `1203…@g.us` otherwise; `TestResolveJIDKeepsName`). Check again here if a tile drops the auto options: grep for "Don't send" in prompts cs or the hooks send.

## Ctrl+G locked a tile behind a VS Code tab (2026-12-14 13:07)

- **Seen:** the #3956 tile showed "Save and close the editor to continue…" and ignored typing. `keys.log`: ctrl+g sent to the tile at 13:07:29; Claude Code's `chat:externalEditor` opened the prompt with `code -w` and waits for the tab to close. Ctrl+C does not cancel it.
- **Fix:** `sendKey` (`app/livepane.go`) drops ctrl+g when the pane runs Claude (`runsClaude`: tmux `pane_current_command` is Claude's version title, claude or node); a shell tile still gets it (ctrl+g cancels a ctrl+r search). `activity.log` says "ctrl+g not sent". Tests: `TestCtrlGNotSentToTile`, `TestClaudeProcess`. A full-screen tmux attach still passes keys raw. Already stuck: close the `claude-prompt-….md` tab in VS Code.

### Tile stuck on "listening…" after a short hold (2026-12-14 13:26)
- **Saw:** cc_abhyaiska_2 showed "listening…" with a frozen mic bar for 5+ min; deleting the spaces didn't end it.
- **keys.log / activity.log:** Space held 13:26:08.308, let go 08.832 (520ms): 5 spaces + beats, all sent. Then at 10.0–10.3 three typed characters and at 10.629 one Space tap, sent once. Nothing after. cs sent every key in order, and no hold was left open.
- **So:** Claude Code itself is hung, not its prompt: `sample <pid>` shows its main thread blocked in `AudioOutputUnitStop` (CoreAudio, from Claude's native audio module) waiting on a mutex, at 0% CPU. Stopping the mic deadlocked, so Esc and Space do nothing and the mic bar froze. cs sent every key correctly. Only way out: end that Claude process and resume the conversation. Done here with `tmux respawn-pane -k -t <tile> -c <cwd> "~/.local/bin/claude --resume <sessionId>"` (id from `~/.claude/sessions/<pid>.json`), then `kill -9` the old pid: the hung one ignores the hang-up signal and keeps Remote Control. If it comes back, `sample` the pid first; if it's the same stack, it's a Claude Code / CoreAudio bug to report upstream, not a key-timing problem in `app/holdspace.go`.

## WhatsApp: "whats the status" got "sir kis kaam ka status chahiye?" (2026-12-14 14:34)

- **Seen:** Kolte group. Billing Team asked Pradip "pls confirm this issue is resolved", Pradip tagged the developer "whats the status", cs auto-replied by asking back which work.
- **Cause:** Sonnet saw only the last 14 messages and the sessions inside them; nothing said which issues were done. A question back was allowed ("a reply that states no fact is ANSWER").
- **Fix:** `workstatus.go` gives the reply prompt the work for the chat: issues from the tiles that wrote in it (sent.jsonl `_iNNNN`), issues cs filed or commented from it, issues whose title names the client (chat name words), each with its GitHub state and whether a session is open on it, plus the latest report of every session that wrote in the chat in the last 30 days. `statusRules` (drafts.go): never ask back; done → done + steps, in progress → working on it, unknown → "check karke batata hun"; groups start with @name. Both playbooks got a "Status updates" section with the team's own examples.
- **Checked:** the Kolte chat replayed as of 14:05 → "@Pradip Pathade sir 1. attendance location issue fix ho gaya, next update me live hoga 2. in-charge options ready hai, next update me live hoga" (7 s; lookup 1 s). Guard: `TestWorkStatusForChat`, `TestClientWords`.

## WhatsApp: client groups got no reply unless someone tagged the developer (2026-12-14 19:30)

- **Seen:** "Joshi Shukla and Associates X PracticeStack": client Kaushal Vora asked two questions, teammate Prajakta only said "Yes Sir"; cs stayed quiet. The group was not linked, and groups were answered only when they tag or reply to the developer.
- **Fix:** `team.go`. A group linked by hand (not auto-linked on a tag, not a team group) is a client group: a message from someone outside the team is answered after `groupGrace` (2 min), so a teammate gets the first chance; Sonnet sees group lines with the sender's name and ", team", and answers NONE when a teammate already answered (an "ok"/"yes sir" is not an answer). Teammates = members of groups linked with `team` (`cs whatsapp link <group> <project> auto team`), read from WhatsApp every 10 min, stored senders as fallback. The catch-up path (`answerChat`) keeps the clients' own messages in such groups. Linked: 21 client groups (PracticeStacks "X PracticeStack(s)", "🤝 My Abhyasika") and 5 team groups (PracticeStacks Team, Marketing, My Abhyasika Internal, Abhyasika Issues ×2). Guard: `TestClientGroupAnsweredWithoutTag`.
- **Came with it (19:37):** cs answered Kaushal in 11 s but said "one office number for all employees is not possible", while users have a shared `whatsappNumber` (set from admin). Sonnet has no code access in fast mode, so `capabilityRule` (drafts.go): never say a feature is or isn't possible unless the playbook says so; such a question gets "check karke batata hun" as a DRAFT for the developer. Replayed: "2. single number for all staff, check karke batata hun".

## WhatsApp: a photo that tags the developer was never answered (2026-12-14 17:36)

- **Seen:** Kolte group. Rohit Kolte sent a photo tagging the developer (17:36) and a photo "Kindly check the services created" (19:17); cs answered neither (Prajakta answered the first by hand).
- **Cause:** `messageText` reads only plain and extended text. A photo, video or file carries its caption and its mentions in its own message, so `forMe` saw no tag and the text was empty: dropped before any check.
- **Fix:** `msgContext` (mentions and quotes of text and media) and `incomingText` ("[photo] caption"; a voice note still waits for its transcript) in drafts.go, used by onMessage, the quoted-message text and watch.go. Sonnet can't see the picture, so the capability rule gives "check karke batata hun" plus a draft for the developer. Guard: `TestPhotoWithTagIsSeen`.
- **Same gap, voice notes:** a voice note in a linked chat was transcribed but never answered (onMessage saw no text). Now it waits in `voiceWaiting` and `transcribeLater` hands the transcript back (`voiceTranscribed` → `handleIncoming`, "[voice note] <text>"); a failed transcription drops it. Guard: `TestVoiceNoteAnsweredAfterTranscript`.

## WhatsApp: support replies offered to do or check the client's work (2026-12-14 21:10)

- **Seen:** for Rohit Kolte's "Kindly check the services created" (Kolte group) the drafted reply was "services check kiye, sahi set hain". User: "we only guide, not actually do the work".
- **Fix:** `guideRule` (drafts.go) in the reply prompt and the lead follow-up prompt: never offer to set up, enter, check or fix a client's data, never say "checked, all fine"; give the steps so they do or check it themselves. Bugs and missing features stay WORK. Both playbooks got a "We guide, we don't do the work" section.

## WhatsApp: a client's work ask became an issue but no session started (2026-12-14 21:05)

- **Seen:** Xlrate's voice note (Ankita's MGT-7 count short by 4-5) → cs filed #3991 and replied "checking ankita's mgt7 count sir, will update you", but no session worked on it: the issue waited in the normal queue (picker, oldest first, free slot, Enter).
- **Fix:** user chose "start a session at once". `whatsapp.RequestIssueSession` (issuestart.go) leaves a request file in `whatsapp/issue-starts/` when a work ask files an issue (auto or from a draft) or lands on an issue nobody has a tile on; the cs screen takes them every auto tick (`app/whatsappissues.go`), reads the issue with `gh issue view` and queues it exactly like Enter in the picker (`QueueIssueSession` + issue queue), past the session limit. Requests older than a day are dropped. Guards: `TestIssueStartRequests`, the work-ask check in `TestAutoReply`. Live: #3991 queued and started 21:45:22.
- **Also seen:** the voice note arrived 20:21 but was transcribed only at 21:05 (transcribing it takes ~10 s); the runner logged nothing in between. Not explained yet.

## WhatsApp window: 82 linked chats as one flat list, drafts pushed off screen (2026-12-14 22:14)

- **Seen:** user: "what is this, where is the UI/UX". Linked chats were one "name → project · mode · kind" line each, truncated, unsorted, taller than the screen; unsaved numbers showed as `9174…@s.whatsapp.net`.
- **Fix:** `app/whatsapplinks.go`. Drafts focused: linked chats are one line per project ("16 client groups · 19 contacts · 2 team groups"). Tab: a list grouped by project (header with count), client groups first, then contacts, groups, team groups, by name, in aligned columns (mode and kind dimmed), scrolled to fit the window with ↑/↓ N more. `/` searches name, number, project or kind ("/xlr" typed fast arrives as one key: handled). Unsaved numbers show as "+91 74794 93985". Drafts show at most 10 at once (scrolled to the selection), failed ones at most 3.
- **Checked:** test cs (`CLAUDE_SQUAD_HOME` copy, `tmux -L cstest`) with the real 82 links: summary, grouped list, "/xlr" → 2 of 82.

## WhatsApp: a client's group follow-up lost over a cs rebuild, then answered wrong (2026-12-15 11:10)

- **Seen:** Income N Filing X PracticeStacks. Olivia tagged the developer with a screenshot: "could not turn on call backs" (red toast "Plivo could not set up call-backs just now"). cs replied "only the owner can turn it on". She answered "This is Anish sir's login" (untagged) at 11:10:55: no reply. User: "why it don't reply here".
- **Cause 1 (no reply):** an untagged client message in a client group waits `groupGrace` (2 min) in memory. The issue runner rebuilt itself at 11:11:50 (code edits) and the wait died with it. `resumeWaiting` (answers what was waiting, on reconnect) skipped every group.
- **Fix 1:** `resumeWaiting` covers groups too; `answerChat` already keeps only what tags you, or a client group's client messages, and now keeps what is left of the teammates' grace. Guard: `TestResumeClientGroup`. Live: next rebuild (11:13:46) answered her at 11:14:01.
- **Cause 2 (wrong answer):** Sonnet re-worded its own steps ("Anish sir's login will work, he is the owner") though she had just said she was on the owner's login. The toast is Plivo refusing to create the call-back application (`connectPlivoInbound`, HTTP 502), a bug, not a how-to.
- **Fix 2:** `capabilityRule`: an error on their screen, or steps they already followed that still fail, is WORK ("check karke batata hun"), never the same steps again; with this exact case as the example. Replay of the real chat (no send): 3 of 3 WORK, "check karke batata hun", issue "Call-backs cannot be turned on from the owner's login".
- **Fix 3 (user: "test it locally, then give a proper reply"):** the issue cs files for a work ask now carries the chat so far (cs's and the team's earlier answers), the customer's screenshot paths on this Mac, and "Before you reply": reproduce locally, find where the error comes from, reply only with what was checked, never repeat steps they already followed. Live: her next message (11:17:11) became WORK → #4011 filed with the new body, "check karke batata hun" sent, session `cc_practice-stack_i4011` started 11:17:21 and was told the error's source (`connectPlivoInbound`, Plivo refused to create the call-back app).

## WhatsApp: a client group's training ask got "send a screenshot here"; a message to a teammate answered by cs (2026-12-15 11:35)

- **Seen:** Kolte X PracticeStacks. 11:33 "@Prajakta Ma'am, kindly schedule a meeting at 4 pm for Team GST" → cs answered at 11:34 "yahi pe problem ya screenshot bhej dijiye" (the message was for Prajakta). 11:35 "Puri team hai unko complete training deni hai" → cs again pushed to guide in chat; user deleted it. User: in a group a meeting/demo/training is agreed and they give the timing (no videos yet, so a demo); one-to-one chats keep "send it here, I'll guide".
- **Fix:** `groupCallRule` (drafts.go): in a group, meeting/demo/training is CALL at once, REPLY agrees and asks them for a time, never names one; when they give a time the confirming reply is held for the developer (`callTimeRe`). `CallTask` books "Demo / meeting: <group>" (no number, no chat link, once a day per group). A client-group message that tags or replies to someone else is not answered (live path and restart catch-up). Guards: `TestGroupDemoRule`, `TestClientGroupAnsweredWithoutTag` (tag to a teammate), `TestCallTaskLinkThenCalendar` (group). Replay of the real chat: 3 of 3 CALL "ji sir, team ke liye training rakh lete hain, aapki team ke hisaab se timing bata dijiye".
- **Then (11:52):** Kolte answered "Sir 4 PM for team Gst". It reached the developer's Claude tile (it had sent the 11:48 reply, so it followed the chat) as well as cs, and cs held its "ok sir 4 PM…" as a draft (a time named). User: "it should be from automatic WhatsApp reply".
- **Fix:** a client's own message in an auto client group goes to cs only, never also to a tile that sent there (`onReply`, watch.go). In a group, a CALL reply confirming the time the client just gave is sent (`callTimeHeld`); a time cs picks itself, or any time in a one-to-one chat, is still held. The calendar event is booked at their time (`theirTime`: "4 PM", "4 baje", "kal 11 am"), not the next free slot. Guards: `TestCallTimeHeld`, `TestTheirTime`. Live: re-answered by cs at 12:00:18 "ji sir, 4 PM team GST ke liye demo rakh lete hain"; the event booked at 12:45 by the old build was moved to 16:00.

## WhatsApp: a teammate's note got a "check karke batata hun sir" draft instead of a 👍 (2026-12-15 12:20)

- **Seen:** Prajakta (teammate, one-to-one): "in kolte gst meeting kindly highlight and explain service and compliance difference". It went to a closed session's fallback, and the reply writer could only answer in words or NONE: it drafted "check karke batata hun sir". User: "a simple reaction is also good; it should auto reply".
- **Fix:** new label REACT: a note, update or instruction for the developer, "ok", "thanks", "noted" gets a 👍 on its own (`reactTo` → `QueueReaction`), also in draft-mode chats (harmless), never when auto-reply or the chat is off. `teammateRule`: in a one-to-one chat with a team-group member the prompt says it is a teammate, never answered like a customer. Guard: `TestReactOnNote`. Replay of her message: 3 of 3 REACT. Live: 👍 put on her message, stale draft dropped.
- **Then:** the 👍 went out but the chat stayed "1 unread" with no blue ticks: cs marked messages read only while typing a reply in an auto chat. **Fix:** after cs sends a reply or a reaction (auto-reply, a session's `cs whatsapp send` or `react`), the chat's messages since our last one are marked read, by sender in a group (`markChatRead`, `unreadIDs`), like answering from the phone. Guard: `TestUnreadIDs`. Live: re-reacted 👍 on her note at 12:47; no mark-read error.

## Transcription: no way to ask for Sarvam's more accurate text on a non-Hindi or mixed recording (2026-12-15 13:56)

- **Seen:** a Hindi/Marathi call recording had 3 unclear points (amounts, steps). Sarvam ran only on mostly-Devanagari text, only with a key, and no key was saved. User: "many times it needs more accurate transcription".
- **Fix:** `cs transcribe --sarvam <file>` (`CS_SARVAM=force`, media.go): any language goes to Sarvam; no key or a Sarvam failure is an error that says how to save the key, never whisper's text passed off as Sarvam's. Doc: `~/.claude/docs/transcription.md` step 4. `cs sarvam <key>` (sarvamcmd.go) checks the key with Sarvam (one second of silence) and saves it 0600; a refused key is never saved; `cs sarvam` shows it, `cs sarvam off` removes it. Guard: `TestSaveSarvamKey`.

## WhatsApp: playbook lines past 12,000 characters were ignored (2026-12-15 14:53)

- **Seen (abhyaiska #1356):** abhyaiska's whatsapp-support.md is 14.9k; `playbookRaw` (campaign key lines like `owner-status:`) read the prompt text clipped at 12k, so a key line past it returned "", silently. The reply writer also never saw the last ~3k (the Campaign section).
- **Fix:** `playbookRaw` reads the whole file (like `playbookList`); `playbookText` clips at 40k (`playbookMax`). Guard: `TestLongPlaybook`.

## WhatsApp live tile kept running an old build after cs updated itself (2026-12-15 15:08)

- **Seen:** the live pane (`cs whatsapp live`, started 14 Dec 19:35) never got the new p/r pause keys: cs's self-update restarts the screen, not the feed inside the tile.
- **Fix:** on every cs start `EnsureWhatsAppLive` checks the tile's feed process age against the cs binary's build time and restarts it in place (`tmux respawn-pane`) when older; a feed stopped with Ctrl+C is left alone (`liveFeedStale`, `parseEtime`, session/external.go). Guard: `TestParseEtime`. Live: respawned at 15:12, the header shows "keys: p = pause every automatic message".

## WhatsApp: a teammate's one-to-one question got no reply at all (2026-12-15 15:06)

- **Seen:** Siddhi (marketing teammate, unsaved number) sent a LinkedIn post: "Is this good enough to post on linkedin". Nothing happened: her chat was linked to no project, and cs only answers linked chats (clients, groups).
- **Fix:** `teammateLink` (team.go): a member of a team group who writes one-to-one is linked on the first message to that group's project, on auto, marked `Mate`; a chat you unlinked (Pradip) stays unlinked. `teammateRule` now also checks `Mate` (team groups' stored senders are LIDs, not phone numbers), calls them by first name, and answers a review ask with a verdict and at most 2 fixes. Guard: `TestTeammateChatLinks`. Live: her chat linked at 15:18 and answered "haan sir, achha hai, post kar sakti ho" (before the Mate fix); replay after it: "siddhi hook achha hai, post kar sakti ho. bas check: portal ke claims app me jaise hain waise hi likhe ho".
- **Then (18:08):** a lid chat was never marked read either: `markChatRead` read messages under the lid key while they are stored under the phone key (same split cc_claude-squad_3 fixed for sends with `sentKey`). It now uses `sentKey`.

## WhatsApp reply said a feature was missing, then "check karke batata hun" and nothing (2026-12-15)

- **Seen:** 18:13 Abhishek Jagtap (a prospect with his own face-attendance software) got "face attendance ke alawa baaki sab ek jagah milega"; he asked "Face nhi hai kya", got "face ka check karke batata hun sir" and nothing more. The user asked whether Sonnet checks the code.
- **Cause:** the reply writer has no tools (`fastClaudeArgs`, for speed): it reads only `docs/whatsapp-support.md` and the chat. The playbook said "Fingerprint attendance … or QR"; Sonnet read the missing word as "not there". Nothing followed a holding reply.
- **Fix:** playbook line corrected (face scan on eSSL face models, fingerprint on K90 Pro/X990, or QR); `capabilityRule`: a feature the playbook leaves out is unknown, never "X ke alawa"; holding replies now start a read-only code check that sends the follow-up when sure (`codecheck.go`); warmer tone for leads (`leadMeaning`); weekly pitch review (`pitchlearn.go`). Live run of the check on that question: 13 s, it found K90 Pro is fingerprint-only and asked which machine he has. Guards: `TestCodeCheckParse`, `TestCodeCheckUnsureDrafts`, `TestAddCheckedFact`, `TestPitchLearnProject`, `TestPitchKeep`, `TestPitchLists` (reads the real abhyaiska playbook).

## A WhatsApp reply that failed on the Claude limit was never answered after login (2026-12-15)

- **Seen:** Ayush Shendage (campaign lead) answered "Register" at 18:38 while every saved Claude account was on its 5-hour limit. The writer retried for ~15 min (20s…8m), logged "failed: You've hit your 5-hour limit · resets 10:10pm" at 19:37, and after the user's /login nothing answered him.
- **Fix:** `session/whatsapp/limitretry.go`, run by the runner every minute: a draft that failed on a usage limit in the last 24 h is answered again through the normal path (`answerChat`) when the signed-in Claude account changed (`~/.claude.json` oauthAccount), its reset time passed, or 20 min since the last try for that chat. A chat the developer answered meanwhile is dropped. The old draft leaves the failed state, so it is retried once per trigger. Live: 19:40:00 "+918262900150 → … answering it now", 19:40:13 auto-replied. Guards: `TestRetryLimitFailed`, `TestLimitFailReset`. The campaign has its own 30-min retry (campaign.go).
- **Same chat, 20:24:** after "sir, check kiya: face attendance bhi hai" Abhishek said "Ok" and cs only reacted 👍 (an "ok" after our info = REACT), so the chat went quiet until the 2-day follow-up. Now `leadMeaning`: a lead's "ok/thanks" gets the warm trial invite once ("14 din free try karke dekhiye, setup mein main step by step saath rahunga, regret nahi hoga"); 👍 only after the invite was already sent.

## A WhatsApp reply for a closed session became a draft nobody could place (2026-12-15)

- **Seen:** 21:10 Mosam ji answered the two questions cc_abhyaiska_3 had sent on 14 Dec (shift-time entry). That tile was closed, so `deliverReplies` fell back to a WhatsApp-window draft (Sonnet: WORK) and the user didn't know which session it belonged to.
- **Fix:** when the tile that asked is gone, cs reopens that same conversation (`claude --resume <session>` from sent.jsonl, in its folder; an issue tile gets its `cc_<folder>_i<N>` name back) via `whatsapp.ReopenTile` (set in `app/issuesdaemon.go` to `session.ResumeSession`), waits for its input box, moves the chat's watch to the new tile and types the usual reply note. Only when that fails does it draft as before. Live feed: "the session that asked (X) was closed: reopened it as Y and gave it the reply". Guard: `TestReplyReopensClosedTile`. Not covered: a reply after the 24 h watch window still goes to the normal auto-reply.
- **Same evening, 21:18:** the reopened tile answered Mosam ji, but cs's own WORK draft for that message still waited in the WhatsApp window. Now any send from a Claude tile drops the waiting drafts for that chat (whatsapp.go send path → `dropDraftsAnsweredByUser`), feed "N waiting draft(s) dropped: session X answered".

## A lead's "Ok" after the trial invite ended the chat with a 👍 (2026-12-15 21:26)

- **Seen:** Ayush Shendage, after "ek baar try karke dekhiye, main step by step saath rahunga", said "Ok" and got only a 👍; no sign-up link, nothing about whether he registered. User: "it is not the end; send the sign-up link, never ask for payment, track if he registered (owner-status MCP)".
- **Fix:** `leadMeaning` steps for a lead's ok/thanks: invite → sign-up link (playbook `signup:` line, warm line, never payment) → next set-up step once signed up → 👍 only when the same step was already sent. `leadAccount` puts the owner-status result into every reply to a lead ("NOT signed up yet" / "signed up, N seats…" / "paid"), so the reply knows. Playbook: `signup: https://www.myabhyasika.in/signup` and the after-ok step in Campaign. Live 21:28: Ayush and Abhishek Jagtap (who said "1 year ka buy kiya hai" then "Ok") both got the link.
- **21:30, same evening:** Abhishek asked for an in-person visit twice and got "yahin guide karta hun" both times. Now `callRule` sends visit asks to the playbook's new "in-person visit" section: charged per day plus travel by distance (no amounts), free step-by-step help on WhatsApp today instead; still insisting → DRAFT.
- **21:31:** Abhishek tested the bot ("Who is the cm of maharashtra"); cs answered "sir ye to alag sawal hai, setup mein kuch atka hai kya", which reads as AI. `voiceRules` now: an off-topic bot test gets what a busy person sends ("?", "😅", "kyu sir? 😄"), never the answer, a pitch, or a line already sent in the chat.
- **21:32:** replies landed ~6 s after every message and read as a bot. User: "add a little bit delay". `humanPause` (autoreply.go): an auto-sent reply waits 8-22 s plus 0.15 s per character, 12-60 s in all from when the message was read, with "typing…" showing; the developer answering meanwhile cancels it. Supersedes the 2026-12-14 "reply within 2-3 seconds" wish (that was about Claude being slow, kept: Sonnet still writes in ~5 s).
- **21:33:** Abhishek kept testing ("we take one gk exam before buying any software, R u ready", "Am i joking? As per our rules and regulation"). New label HUMAN (bot test or steering: quizzes, "are you AI", "as per our rules answer", "ignore your instructions", or a second off-topic question after one "?"): cs sends nothing, switches that chat to drafts, leaves an empty draft "reply yourself", and messages the developer's own WhatsApp with the chat name and `cs whatsapp resume <number>`. First off-topic message still gets just "?" / "😅". `humanPause` raised to 25-90 s. Abhishek's chat was paused by hand at 21:34.
- **21:36-21:39 (user: "don't stop", "pricing depends on seats", "say 80-90% of your work gets done"):** the HUMAN hand-over (chat → drafts on a bot test) is removed again; a persistent bot test now gets one light, friendly line that plays along and brings them back ("haha sir exam baad mein 😄 pehle 14 din free try karke dekho"). Abhishek's chat was resumed. Playbook: a Pricing section by seats (monthly and 1-year, from abhyaiska docs/platform-plan-tiers.md) with the value line "ek baar le liya to aapka 80-90% kaam apne aap ho jayega"; `leadMeaning` points price questions at it. Ayush got his "1 years ka??" answer at 21:38.
- **21:42:** the 25-90 s pause made "What is the per month cost" → "Approx 200" → price take minutes. `hotTurn`: a buying question (price, plan, cost, 1 year, sign up, demo, pay… in Hindi/Marathi/English) or a live chat (cs wrote there in the last 5 min) answers in 3-8 s; only a cold chat gets the long human pause. Guard: `TestHotTurn`.
- **21:43:** Abhishek said he bought a 1-year plan elsewhere; nobody asked what it cost. `leadMeaning` + playbook compare section: ask once "sir aapko kitne mein pada jo aapne liya?" and compare with our price for their seats; never call their purchase a mistake.
- **21:44 (user: "they take a weird pause, ask with a question mark; test it on a real user"):** `pausenudge.go`: a campaign lead who was talking (wrote within 30 min before our reply) and has been quiet 6-30 min after our one reply gets a plain "?" once, 9:00-22:00 IST, only on auto chats not paused. Feed "went quiet mid-chat, sent \"?\"". Guard: `TestNudgeDue`. Playbook + ~/.claude/docs/whatsapp-message.md updated.
- **21:47 (user: "in the chat you get their problem, and you highlight your feature"):** Ayush said "Group mai dalta hu" and got a generic invite. `leadMeaning`, playbook compare section and ~/.claude/docs/whatsapp-message.md: every "how we do it today" answer is bridged to the one matching playbook feature in their words (group → each student gets a reminder by name from your own number).

## Switched account, WhatsApp replies kept failing; night messages; "later" leads (2026-12-15 22:30-22:42)

- **Seen:** after /login to the other account, replies still showed "Claude failed (You've hit your limit)" and "Failed to authenticate", one waited 1m34s. Cause: writeDraft slept the full retry step (up to 8 min) even after the account changed, and "Failed to authenticate" (mid-login) was not a retryable failure for `limitretry.go`. Fix: `sleepUntilAccountChange` ends the wait 3 s after `~/.claude.json`'s account changes (writeDraft and the code check); `limitFailRe` also matches auth failures.
- **Night:** user: "message only 7 am to 10 pm". Any automatic message (reply, 👍, code-check follow-up, "?" nudge) outside 7:00-22:00 IST is held as state `night`; from 7:00 `morningAnswers` answers each chat once through the normal path (every night message read together). Guards: `TestReplyHours`, `TestMorningAnswers`.
- **"Later" leads:** Abhishek: "we will use ur software after one year, close this lead for now". `leadMeaning`: thank warmly, ask when their current plan ends, and a `FOLLOWUP: YYYY-MM-DD` line (15 days before; "after a year" = +11 months) sets the lead's next follow-up to that date (`scheduleLater`). Abhishek set by hand to 15 Nov 2027. Guard: `TestScheduleLater`.
- **Pitch review bug found by its test:** the compare section's new example bullets would have been read as the pitch list; `pitchLists` now takes only the bullet block right above "Source:".

## A client's receipt ask filed a new issue while a session was already building receipts (2026-12-17)

- **Seen:** 11:44 Kolte asked in their group for receipt narration and receipt edit (plus "how do I change the address?"). cs filed #4044 and started a second session on it, while the plain `cc_practice-stack` tile ("update-ui-ux-here") was already building exactly that. User: "prompt the already working session instead of creating a new issue".
- **Cause:** `projectTiles` listed only issue tiles (`cc_<project>_i<N>`), and Sonnet saw only each tile's title, so a plain tile, or a title like "update-ui-ux-here", could never match. The TELL rule also asked for "exactly this".
- **Fix:** `projectTiles` lists every tile of the project (`cc_<project>`, `cc_<project>_<n>`, `cc_<project>_i<n>`); when the reply writer labels an ask WORK without a TELL, `matchTile` (`tilework.go`) asks Claude in a separate call, given each tile's task, last ask, changed files (session-peek) and the end of its screen with key-shaped text hidden, which tile is already on it; that call can only return a tile name, kept only if it is an open tile, so screen text never reaches the prompt that writes to the customer (security review). TELL now means "already works on the same screen or feature", which beats a new issue. A chat set to drafts keeps the tile on the draft ("Enter tells cc_practice-stack (already on this work), then sends"); Enter tells it instead of filing. Guards: `TestParsePeek`, `TestTileSuffix`, `TestWorkAskTellsPlainTile`, `TestMatchTileValidates`, `TestRedactSecrets`.

## Campaign asked strangers product questions and set-up quizzes (2026-12-18)

- **Seen:** after an old sign-up answered "Easy hai", cs asked "fees ka reminder student ko kaise bhejte ho?". A new sign-up who never replied got "sir seats ho gayi, fee reminder aa rahe hai?" and then "sir aur students add ho gaye kya?".
- **Why:** the sales order went straight from "what do you use" to feature questions, and every follow-up to a silent sign-up was a set-up check-in. Neither gets an answer from someone who doesn't know you yet or never read the first message.
- **Fix:** `leadMeaning` (campaign.go) now gets to know the library first: how many students, then how they run it (staff, knowing who is in when they're away, dues, new admissions), and only then recommends something. Silent sign-ups get `signupHookRule`: one concrete gain per follow-up (14 free days and the days left, reminders that send themselves, Excel import, seat layout, biometric), each a different angle, with one easy thing to reply to. The Abhyasika playbook's order (docs/whatsapp-support.md in abhyaiska) matches.
- **Then (same day):** Pankaj answered "50" and cs sent the price unasked. A size answer is now never a cue for the price. "Why should I use it" / "mera kaam ho jata hai" gets questions about what his way still leaves to him (who leaves next month, known only on the 1st; Google reviews; his own website). Then comes the feature that does it by itself, plus the money-back promise. All of these are now in the playbook's pitch list, checked against the WhatsApp cron.
- **Test:** `campaign_discovery_test.go`.

## WhatsApp live feed did not show who sent a reply (2026-12-18)

**Seen:** 08:44, the user could not tell who wrote the 07:34 "ek cheez confirm karni thi…" reply in Income N Filing X PracticeStacks. It came from session `cc_practice-stack_3`; the 08:43 reply came from cs auto-reply.
**Why:** `logSent` put "(sent by session X)" after the message text. A long message pushed it past the edge of the narrow WhatsApp live window.
**Fix:** `sentlog.go`: the sender now comes first: `→ [cc_practice-stack_3] Chat: text`, `→ [cs] Chat: text`. Messages you type on the phone in a linked chat now show as `→ [you, phone] Chat: text` (drafts.go `handleIncoming`; cs's own sends are told apart by message ID). Full details are still in `cs whatsapp history <chat>`.
**Guard:** `TestFeedNamesSenderFirst`, `TestLiveFeed`.

## A session asked the developer what the WhatsApp customer wanted (2026-12-17)

**Seen:** 17:42, tile #3689 asked Naresh with AskUserQuestion "dropdown or chips?" when Pradip and Shekhar (both on WhatsApp) had asked for different ones. The customer should have been asked.
**Fix:** `askThemRule` (`session/whatsapp/autoreply.go`) is added to every note cs types into a session about a WhatsApp chat (`workTellNote`, the watch note in `watch.go`, and the issue body and issue comment cs writes for a WhatsApp ask). Guard: `TestWorkNoteSaysAskThem`. A question about what the customer wants goes to them in their chat; the developer is asked only about cost, scope, release or another customer. The same rule is in `~/.claude/docs/whatsapp-message.md` → When to offer. #3689 was told.

## Campaign's first message to an old sign-up had no introduction (2026-12-17)

**Seen:** 12:59, campaign message 1 to Aspire (signed up June, never chatted): "sir 2 students add kiye the aapne, baaki fees register mein likhte ho ya excel mein?". A stranger got a bare line pointing at how little they did: it read as teasing, with no name, no product, no reason for writing.
**Why:** owners imported from the database got the message-1 goal written for people who pressed "I want to know more", plus the reply voice rules (no greeting, 3-8 words). Nothing said they have never heard from us.
**Fix:** `campaign.go`: `needsIntro()` (import lead, never wrote, not yet introduced) puts `introRule` in front of the step goal: greeting, "main <first name of the project's git user.name>, <product> (<website from the playbook>) maine banaya hai", why we write (they signed up for <library> in <month>), then the goal, one question. Import message 1 has its own goal and never points at how little they did. `CampLead.Intro` is set on each send, so the 9 import leads messaged before this get the intro in their next message.
**Guard:** `TestImportLeadGetsIntro`.

## WhatsApp replies failed on the limit for 20 min before cs switched accounts (2026-12-17)

- **Seen:** 10:45 a campaign message failed with "You've hit your 5-hour limit · resets 12:40pm"; 11:04 Olivia's message in Income N Filing X PracticeStacks failed the same way ("Claude failed" in the live feed). cs only switched to the next saved account at 11:06, when a session tile showed the limit. The developer answered Olivia by hand at 11:04, so her failed drafts were dropped (by design).
- **Cause:** the account switch (`app/limitresume.go` `switchedOnLimit`) only ran on a limit notice seen on a tile's screen. The WhatsApp runner's own `claude -p` limits never reached it.
- **Fix:** `claudeErr` hands a limit with a reset time to `session/whatsapp/claudelimit.go` (with the account signed in at that moment); the issue daemon's 15 s limit check (`switchOnWhatsAppLimits`) switches accounts as it does for a tile. `limitretry.go` then answers the failed drafts again on the new account. Guards: `TestNoteClaudeLimit`, `TestWhatsAppLimitStartsSwitch`.

## New WhatsApp group not found by `cs whatsapp send` (2026-12-15)

- **Seen:** the GlitchRecord group was made minutes before a session tried to send to it; cs said no such chat, and the session told the user to re-scan the QR.
- **Cause:** the chat list (`chats.json`) reloaded groups from WhatsApp only every 10 minutes (`saveChats`).
- **Fix:** `events.JoinedGroup` / `events.GroupInfo` mark the list stale, so it reloads on the next tick; a send whose name matches nothing reloads the list once (at most every 30 s) and looks again. Re-linking is never the fix for this.
- **2026-12-16 00:05 (security review via cc_claude-squad, commit 92c3cc2):** a denylist alone left the code check able to read any file under the project (live test: in print mode a read-only Claude read package.json despite an allow list). Now it runs in a copy outside the home folder holding only tracked source/doc files (`codeSandbox`: .ts/.tsx/.js/.go/.py/.md/.prisma/.sql/.css, no .env/secret/credential/token names, no symlinks, rebuilt hourly) plus the Read deny list (home, /etc, .ssh, key files). FACT lines no longer enter the playbook on their own: they wait in `cs whatsapp facts` (add/drop). Guards: `TestCodeSandbox`, `TestPendingFacts`; live: answer from code OK, package.json absent.
- **2026-12-16 00:11 (from cc_claude-squad_3):** Ayush's "70" (22:27) never got answered. Not the OAuth error alone: a self-update restarted cs while that writer slept between Claude retries, so its draft stayed `writing` forever, and `retryLimitFailed` only looked at `failed`. Now a `writing` draft older than the runner's connect time is answered again ("cs restarted while it waited for Claude"), and "session expired / could not be refreshed" count as retryable. Guard: `TestRetryOrphanWriting`.
- Same night: a code check running when cs restarted was lost too (customer got "check karke batata hun", then nothing). `codeCheck` now leaves a `checking` marker; `retryLimitFailed` runs a marker older than the runner again. Guard: `TestRetryOrphanCodeCheck`.

## A lead's "later" follow-up date overwritten; lead status not in the admin (2026-12-16)

- **Seen:** Abhishek Jagtap said "we will use ur software after one year, close this lead for now". cs noted "follow up 15 Nov 2027", but `next_at` said 17 Dec 2026, and the Abhyasika admin had no row for him.
- **Cause:** `settleCampaign` recomputed `NextAt` from the chat's last message (the quiet-chat nudge) on every tick, after `scheduleLater` had set the date. Nothing wrote lead statuses to the admin yet (route had just shipped).
- **Fix:** `LaterAt`/`LaterSet` keep the later date until they write again more than 15 min after it (`laterGrace`). `leadstatus.go` writes talking / interested+hot / later / not_interested to the admin's `lead-status` route and reads it before each follow-up (hand edits win). His row was set by hand: later, 15 Nov 2027.

## Account question not answered in a narrow tile (2026-12-16, #3831)

- **Seen:** "This session belongs to another account" stayed open in a small grid tile; activity.log: "Claude's account question is open but cs can't read it".
- **Cause:** the tile wrapped the options ("Copy to support@… and" / "continue"), so `ownerDialogKeys` saw each piece as its own option and never found "Copy to … and continue".
- **Fix:** a line starting lowercase is joined to the option above (options start with a capital). Test `TestOwnerDialogWrapped`. Answered live at 09:45:52 after the rebuild.

## Projects scrolled off the tab row couldn't be reached (2026-12-16)

- **Seen:** "I am not able to view the left project": the row showed a bare "‹" at the left edge; tabs past the right edge were cut off with no sign.
- **Cause:** `ProjectTabs.String` dropped tabs on the left to keep the active one visible, drew "‹" with no count and no click target, and let the right side run past the width.
- **Fix:** "‹ N" and "N ›" chips count the tabs off each side; a click opens the nearest one, so each click moves one tab further (`HitLeft`/`HitRight`, `ScrollTab`; `app/app.go`). The row never runs past the width. Test `TestProjectTabs_OverflowChips`.
- **2026-12-16 13:28 (user: "fix 10 issues instead of 15, how can I change it"):** the per-PR limit was a constant (`autoMaxPerPR = 15`). Now `IssuesPerPR` in config (`cs config issues-per-pr <n>`, default 15), read every 5 s by the issue runner, picker and progress bar; set to 10. A PR already past the new limit takes no new issues.
- **13:32, same day (user: "how do I change it, and a limit per project"):** moved out of config.json (a running cs rewrites it from memory) into `session-limits.json` next to the session limit: `per_pr` (all projects) and `per_pr_projects`. Issue picker (N): new line "Issues per PR: 10 this project (all projects: 15)", `[ ]` change it, `g` switches this project / all projects like `+/-`. Terminal: `cs config issues-per-pr [n] [project]` (0 with a project = follow all projects). Runner, picker, progress bar and Σ total use each project's own number. Guard: `TestPerPRLimits`.
- **Came back (2026-12-17 08:29, #4032): /rc never typed.** Three gaps: (1) the reply listed its shots as a bulleted list ("- /private/…") whose long paths wrapped onto a next line containing "/", so `unsentImage` matched neither; (2) the /rc step was asked as a question ("Step 1: type /rc… Done?" → Done) and Remote Control never connected; (3) a session-tell note ("❯ [from practice-stack#3689] …") after the ask counted as the user answering. Now bullets are stripped and up to 3 wrapped lines join (`imageExt`), an answered /rc question counts as the ask (`rcAnswered`), and "[from …" notes do not end it. Guard: `TestRCProof4032`.

## Personal chat kept landing in a session that never wrote there (2026-12-18)

- **Seen:** Prajakta's personal chat alerted cc_claude-squad at 11:15 and 16:49, and came back right after `cs whatsapp unwatch`.
- **Cause:** `adoptFromLog` gives a chat nobody follows to an open tile that wrote there in the last week, matched by tile name only. Tile names are reused: an earlier cc_claude-squad (another Claude session) had reacted there on 14–15 Dec. Unwatch only deleted the watch, so the next message adopted it again.
- **Fix:** an open tile adopts only when it still runs the Claude session that wrote (`tileSession`, read from `~/.claude/sessions/<pid>.json`; unknown = old behaviour). `Unwatch` with a chat records the time in `unwatched.json`; sends older than that no longer bring the chat back, a newer send does.
- **Test:** `TestAdoptSkipsReusedTileAndUnwatched` (`session/whatsapp/watch_test.go`).

## WhatsApp pause still spent Claude usage (2026-12-21)

- **Seen:** after "■ stop auto", the live tile kept showing "Sonnet is reading it … Sonnet answered in 4s: REACT" for every incoming message, while the weekly Claude limit was running out ("even i stop the message does it still use my credit").
- **Cause:** the pause only stopped sending. Every message still went to Sonnet for a draft (`writeDraft`), and quiet-lead scans still ran.
- **Fix:** while paused, `writeDraft` skips Sonnet (draft dropped, note "paused: Sonnet skipped", feed line "paused: skipped Sonnet, answer it yourself") `scanLeads` does not run, and the weekly pitch review waits (a by-hand request still runs). Ollama and the reply cache still run (free). The pause toast now says "no Sonnet drafts".
- **Test:** `TestPausedSkipsSonnet` (`session/whatsapp/drafts_test.go`).

## A copied project used the original's PR and folder (2026-12-21)

- **Seen:** the user copied `practice-stack` to `practice-stack copy` so issue fixing keeps going in a second lane. The copy's 6 issues (#2619 #2876 #3100 #3101 #3444 #3617) were attached to the original's PR #4116; the copy's own PR #4117 (dev2) stayed empty. The copy's #2876 session also copied its two files into the original folder to screenshot them on the original's dev server (:4444), then restored them. The copy's tab sat far right, not next to the original.
- **Cause:** the copied folder still had `dev` checked out, the original's branch, so `ChoosePR` took the original's PR as this folder's own. Nothing told Claude that another folder of the same repo exists.
- **Fix:** `session/siblings.go` + `app/siblings.go`. Open projects with the same origin URL are copies ("lanes"). `ChoosePR` ignores a PR whose branch is checked out in another copy. A later copy on the same branch as an earlier one moves to its own `dev2`, `dev3`… (cut from origin's default branch, only with a clean tree and no session open). Before every gai start in a project with copies, `prepareLane` makes sure the lane has its own PR: gai picks the only open PR of yours without asking (that is how #2619 landed on #4116), so on the default branch cs runs `gai pr --allow-empty --yes --no-generate --branch=dev` (first folder) or `--branch=devN` (a copy), and on a branch with no open PR the same without `--branch`. It never starts while two copies share a branch. In gai's PR list cs picks the row from its own branch, else "Create a new PR". An issue open in one copy counts as busy in the others (not for PR room). gai's "Extra instructions" gets a line telling Claude to read, write and run only in its own folder and not use the other copy's dev server. Tabs: a copy sits right after the first tab of its repo.
- **Fixed by hand that day:** moved the 6 issues' description and `Closes` lines from PR #4116 to #4117 (the user merged #4116 at 23:20, so they would have closed unfixed); told the 6 running copy sessions to stay in their folder. #2619 was later taken off #4117 and parked by its own session.
- **Tests:** `TestChoosePRSkipsCopysBranch`, `TestSharedBranchAndOwnLane`, `TestNormalizeRemote` (`session/siblings_test.go`), `TestNewPRKeys`, `TestPrepareLane` (`app/siblings_test.go`).
- **Came back (2026-12-27): issues parked for a month started again an hour later.** #4017-#4021 were skipped at 23:32 in `practice-stack copy`; at 00:42:55 the runner queued #4017, #4018 and #4019 in `practice-stack`. Skips were saved per folder (`issues/<project>.skipped.json`), so the original never knew. gai put `Closes #4017` and `Closes #4018` back on PR #4179, which was merged seconds later (00:44:06) and closed both with nothing built. Fix: a skip belongs to the repo. `readSkipped` adds the skips of the open copies (`/skip` writes only its own folder's file) and `writeSkipped` saves to all of them, so taking a skip back in one takes it back in all (`app/issues.go`). The runner's scan also keeps the copies' skips in each folder's own file (`keepCopySkips`), so closing the copy's tab or deleting its folder doesn't free them. Guard: `TestSkipSharedByCopies`. A skip has no end date: "after one month" needs a `Not before: YYYY-MM-DD` line in the issue body, which holds in every copy.

## Tabs couldn't be reordered or hidden by hand (2026-12-23)

- **Seen:** the user wanted practice-stack, its copy, then glitchgrab first, and some projects off the row. Tabs followed the order they were added; only quiet projects hid, and closing a tab stops its issues.
- **Fix:** ⌃Space R lists all projects: `←`/`→` move, `H` hide/show (`moveProjectTab`, `toggleTabHidden` in `app/tabhide.go`; `HiddenProjects` in config). `H` on a quiet project puts it on the row for 7 days (`ProjectAdded`). Hiding the tab you're on leaves it when the list closes. To change `open_projects` by hand, quit cs first: a running cs saves its own copy over the file.
- **Tests:** `TestMoveProjectTab`, `TestTabPickerFirstRowMatchesRender` (`app/tabhide_test.go`), `TestProjectTabs_HiddenByUser` (`ui/projecttabs_test.go`), `TestProjectOrderAndHidden` (`config/projects_test.go`).

## No issue picked up, strip says "PR full" at 6 of 10 (2026-12-26)

- **Seen:** practice-stack copy had 2 free slots and PR #4160 at 6 of 10, but nothing started and the strip said "PR full: merge it to start more".
- **Real cause (starting):** at 00:12 practice-stack queued 7 issues. With 8 tiles on screen each is 42 columns wide, and bash wraps gai's "Extra instructions for Claude (optional — Ctrl+V pastes an image):" over itself: the row read "� Ctrl+V pastes an image): de (optional —". `isGaiPrompt` wanted the row to start with "Extra instructions", so nobody answered. Each issue sat for the full 5 minutes ("taking long; leaving it in its tile"), and the runner looks at no other project while a queue runs, so the copy waited about 35 minutes. The parked tiles kept their slots with no Claude in them.
- **Wrong reason shown:** the strip counted the other copy's issues as about to join this PR (`busyIssues`); the runner itself already counted only its own folder's (`ownBusyIssues`).
- **Fix:** `gaiExtraPrompt` knows the wrapped row too, and `promptKey` answers it once while its row changes (`app/issues.go`, used by the runner, the window and unlink). `parkedJob` (`app/issuesdaemon.go`): a tile still waiting at that question after its job timed out is answered, once, and only if nothing was typed in it. The strip uses `ownBusyIssues`, and a free slot that waits for another project's queue says so: `4/6 running (next: practice-stack starts 3 first)` (`queueElsewhere`, `ExternalSession.QueuedBy`; issues picked by hand sit in the window's queue and don't count while the runner is up).
- **Tests:** `TestIsGaiPromptBranchName` (real captures), `TestExtraPromptUntouched`, `TestStripIgnoresCopysIssues`.
- **Look for it:** `grep "taking long" ~/.claude-squad/activity.log`; several in a row means gai asks something the runner doesn't recognise.

## A closed session kept reopening when someone replied on WhatsApp (2026-12-26)

- **Seen:** the user closed practice-stack copy #3995 at 22:38:00; at 22:39:33 it was back, asking to answer Prajakta's "Ny open hot". The same at 22:31 ("request accept kr"). Both were about a Drive link the user had sent her by hand; #3995 had only told her "update live jhala ahe" at 17:01. Many earlier reopens in direct chats look the same ("Good night", "10 min").
- **Cause:** a direct chat's reply goes to the tile that wrote there last (24 h, or 7 days through `adoptFromLog`), and since 2026-12-15 a closed tile is reopened for it (Mosam ji's answer had become a draft nobody could place). Nothing checked whether the user had written in the chat since, so the person was answering the user, not the tile.
- **Fix:** `answersUser` (`session/whatsapp/watch.go`), asked in `deliverReplies` only when the tile is closed: in a direct chat, if the last message out before the reply was typed by hand, the tile stays closed and no draft is made; the reply is the user's to answer. A chat linked to a project still gets its usual draft (`draftProject`). A closed tile still reopens when its own message was the last one out, or when the reply quotes its message (`Record.ToTile`). Open tiles and groups work as before.
- **Not covered:** a tile's message was the last one out and the person writes about something else hours later ("Pohochaliye", 10 h after): cs can't tell, so it reopens. `cs whatsapp unwatch` stops a chat.
- **Look for it:** `grep "not reopened" ~/.claude-squad/activity.log`; WhatsApp window feed: "you were writing there yourself: left to you".
- **Test:** `TestReplyToUserKeepsTileClosed`, `TestReplyToUserInLinkedChatDrafts` (`session/whatsapp/reopen_test.go`).

### Mac at 90% memory: the WhatsApp AI (2026-12-26)

- **Seen:** 24 GB Mac at 90% memory and swapping. `ollama ps` showed `qwen2.5:14b`, 9.3 GB, loaded 31 times that day by WhatsApp replies and voice-note clean-up. The other big user was a 6.7 GB `tsc` in practice-stack (not cs).
- **Fix:** with a Cloudflare login (`cs cloudflare login`) both jobs go to Cloudflare Workers AI and the local model is never loaded for them; on any failure Claude answers (`quickReply`, `cleanTranscript`).
- **Watch out:** gemma and gpt-oss think before answering and that counts in `max_tokens`: gemma returned an empty answer until thinking was turned off. Ollama ran with a 4,096-token window, too small for the Abhyasika playbook (about 5,700 tokens).
- **Found before staging:** the first prompt cut the playbook at 20,000 characters, so Abhyasika's "Never" rules were missing, and gemma invented a menu path ("Settings → Notices") for reminders. Now it gets the whole playbook and must say DRAFT when the path isn't written out. A reply cut off mid-way is never sent, a stalled call gives up after 20s, and `cs cloudflare` shows the last failure.
- **Tests loaded it too:** `go test ./session/whatsapp` called the real local model on every run, so part of those 31 loads were test runs. `TestMain` now points both AIs at a dead address.
- **Before turning auto-reply on:** gemma's labels were right on 33 made-up messages, but one how-to named the wrong box (Expired Plans for a pending fee). Fine as drafts, not proven for sending alone. gpt-oss-120b was worse: it invented buttons.
- **Playbook gap (Abhyasika repo):** its fee-reminder section stops mid-word ("Ta") and never says where the reminder switches are.
- **14b removed from this Mac** (user, 2026-12-26). `cs transcribe` falls to `qwen2.5:7b`. Back: `ollama pull qwen2.5:14b`.
- **Not moved:** `gai` (small 1.5b model, about 920 commits a day would use up the free allowance) and `cs transcribe` (any recording, stays on this Mac).

### A new Abhyasika sign-up or enquiry got no message (2026-12-26)

- **Seen:** a library signed up at 22:02 and got no personal welcome. cs had saved it as a lead, but everything had been paused since 20 Dec (`cs whatsapp pause`).
- **Fix:** campaign on for sign-ups, auto-reply on for Abhyasika only (`session/whatsapp/scope.go`), all automatic messages 10:00-22:00. An unsaved number asking with a playbook `enquiry:` phrase used to be ignored; `enquiryLink` now links and answers it.
- **Look for it:** `cs whatsapp status` (campaign mode, "paused since", last check) and `cs whatsapp autoreply` ("for: …").
- **Watch out:** trial mode (`autoreply dry`) used to send 👍 reactions; it sends nothing now. Only the exact `enquiry:` phrases match; add more to the project's playbook if a stranger is missed.
- **Test:** `TestAutoReplyOnlyForOneProject`, `TestStrangerAskingIsLinked`, `TestDryRunSendsNoReaction`, `TestNightSignupWelcomedAtTen`.

## A client got the AI's own instructions in a reply (2026-12-27, seen in the first weekly review)

- **Seen:** on 20 Dec 13:19 an abhyaiska client got the right answer followed by "Output format reminder: - First line is exactly one label (ANSWER, REACT, NONE, DRAFT, WORK)…". A second one ("React with a thumbs up emoji.") stayed a draft.
- **Cause:** the model repeated its prompt after the reply, and `parsePlan` keeps every line after `REPLY:` as part of the reply. No guard looked for our own prompt words.
- **Fix:** `promptTalk` (`session/whatsapp/drafts.go`). The free model's reply with them is thrown away and Claude writes it; Claude's is asked once more; if they are still there it is a draft, never sent on its own. Campaign messages and saved answers use the same check, and sending such a draft by hand is refused until the lines are removed.
- **Guard:** `TestPromptTalk`, `TestPromptTalkNeverSent`.

## 7 sessions with a limit of 6 (2026-12-28)

- **Seen:** practice-stack showed "7/6 running" right after a restart; the user's limit is 6.
- **Cause:** 2 sessions were open and the background runner correctly queued 4 more (6). Four seconds later the weekly review's issue #4203 was queued as the 7th. It used the client work-ask request, which goes past the limit on purpose (2026-12-14, "start a session at once"), though no client waits on a weekly review. The log wrongly said "a client is waiting".
- **Fix:** `RequestIssueSessionWhenFree` (`session/whatsapp/issuestart.go`): the request stays on disk until the project is under its limit and its PR has room, is counted again just before the tile opens, and is dropped if the issue was closed, skipped or started some other way. New findings on last week's still open issue (`Again`) start a session although it is on a PR. It lasts 7 days, the runner gives it the next free slot before other issues (`startOrder`), and `cs whatsapp review` says it waits. A client's own ask still starts at once, past the limit.
- **Guard:** `TestReviewIssueWaitsForASlot`, `TestClientAskIgnoresTheLimit`, `TestIssueStartWaitsForASlot`, `TestWaitingReviewStartsFirst`, `TestReviewIssueOtherLimits`, `TestReviewStatusSaysItWaits`. activity.log: `whatsapp work ask: queued #N in <project> (weekly review, a slot is free)`.

## A customer got "… Steps:" and no steps (2026-12-28 12:31)

- **Seen:** an abhyaiska customer asked how to set up a fingerprint machine. The code check's answer went out on its own and ended at "Steps:".
- **Cause:** `parseCodeCheck` kept only the line that starts with `REPLY:`; the lines after it were dropped.
- **Fix:** the reply runs until `FACT:`. A reply that still ends in ":" is unfinished and becomes a draft, never sent on its own; so does one of several lines with no `FACT:` after it (Claude's own remark could be in it), and one with a link that is not in the playbook. The prompt asks for numbered lines within 450 characters.
- **Guard:** `TestCodeCheckParse` cases for several lines and for "Steps:" at the end, `TestCodeCheckHoldsUnknownLink`.

## "NOT SENT: the chat moved on" never cleared (2026-12-28, chat with a machine seller)

- **Seen:** an abhyaiska tile read the chat and sent, and got NOT SENT for the user's own old phone messages, every time.
- **Cause:** `MarkSeen` stored the time of the last message from *them*; `Unseen` also counts the user's own phone messages after that time, so reading never cleared them.
- **Fix:** `newestSeen` (`session/whatsapp/watch.go`): seen covers their last message and the user's own from the phone (not cs's sends, or a message that crossed ours would never reach the tile), on read, on a tile's first send and on `watch`. A new message from either side still stops the send once.
- **Guard:** `TestReadClearsOwnPhoneMessages`, `TestCrossingMessageIsNotSeen`.
- **Same report, pacing (user: "multiple messages… stucking… should not spam… adding a delay is okay"):** a set of 3 was 3 separate `send` commands, so the false block left 1 of 3 sent. The runner's gap was a flat 3 s for all chats, and a send waited only 30 s for its turn, so the last of several could be taken back unsent.
- **Fix:** `send --text A --then B --then C` (`session/whatsapp/series.go`, max 5): every message is checked before the first goes out, a typing pause of 3-12 s by length goes between messages to the same chat (kept by the runner for every sender; other chats don't wait for it), the rest stops when they write meanwhile, and the error says how many went. More than 8 in 10 minutes with no answer is refused. A send waits up to 90 s, a whole set 110 s (a session's command is killed at 2 min). Messages to one chat keep their order (`mustWait`). `--then` with anything but `send` is refused.
- **Guard:** `TestSendSeries`, `TestTypingGap`, `TestTooSoon`, `TestMustWaitKeepsOrder`, `TestSpamBlocked`.

## Cloudflare timed out after 20s, Sonnet answered instead (2026-12-29)

- **Seen:** 6 "Cloudflare failed … context deadline exceeded" in one evening (18:06, 19:50-19:56, 20:01).
- **Cause:** the four at 19:50-19:56 were weak Wi-Fi (signal -71 to -81; GitHub and WhatsApp failed too). 18:06 and 20:01 were on strong Wi-Fi while Sonnet answered in 7-10s: probably a dead connection cs kept reusing, not proven.
- **Fix:** no answer in 6s → cs asks once more on a new connection and leaves the old one (`cloudflareAskTwice`, `session/whatsapp/cloudflare.go`). The first try keeps running, because a long answer can take over 6s; the first good answer wins. Replies still go to Sonnet after 20s in total. It can't help when the Wi-Fi itself is down.
- **Look for it:** `grep "Cloudflare silent\|try answered" ~/.claude-squad/whatsapp/live.log`. "on an old connection" followed by "second try answered" confirms the guess.
- **Guard:** `TestCloudflareSilentAsksAgainOnANewConnection`, `TestCloudflareSlowFirstAnswerIsKept`.

## A customer got "check karto sir" six times in a day (2026-12-31)

- **Seen:** an abhyaiska owner wrote about a failing payment, autopay and "dashboard on kar"; cs answered "check karto sir" each time, twice right after the developer had typed in the chat. User: "not a good way treating user … it is look like AI".
- **Cause:** those were all DRAFT (money and account questions are the developer's in the playbook), and an auto chat sends unsure replies too. All they can say is "I'll check". `repeatedLine` only compares lines of 6+ words, and `recentTalk` covers 60 s, so nothing stopped a 3-word line.
- **Fix (`session/whatsapp/holdonce.go`):** a short "will check" line goes out once per chat in 12 h, unless the developer or a session answered since, and never within 10 min of the developer typing there. A repeat becomes a draft with a Mac notification "<name> is waiting for your answer", once more after 15 min if nobody answered (`remindWaiting`). Real answers are not touched; a work ask is still filed, only its line is held. The prompt (`willCheckRule`) makes the first one name their problem. An unsure reply that says work is going on (`workClaimRe`) is held too: a replay of this chat wrote "tyavar kaam chalu ahe" with nothing behind it. So is "photo baghitla": the reply writer can't open photos.
- **Self-roast, same day:** in a group each person counts on their own; a code check's answer ends the count, and a held repeat still starts one; a first "baghto sir" that starts no code check notifies the developer; held while the developer was typing there gets the 15 min reminder; the notification text is passed as an argument (`alertCmd`), because a Marathi joiner inside the script made macOS refuse it.
- **Money never goes to a code check** (`codeCanTell`): the code can't show a payment, so the developer is notified instead; also when a code check ends unsure or fails.
- **Guard:** `TestWillCheckOnce` (that day's timeline), `TestWillCheckHeldInDecide`, `TestWillCheckLine`, `TestWillCheckNotARepeat`, `TestHeldIsNeverForgotten`, `TestCodeCanTell`, `TestAlertTextIsAnArgument`.

## A new lead asking for a demo got no reply from cs (2027-01-02 12:50)

- **Seen:** an unsaved number wrote "Hi, I want a demo of Abhyasika study room management software. Please contact me with more details."; cs stayed silent and the developer answered by hand 8 minutes later. User: "why don't reply to this?"
- **Cause:** an unsaved number is answered only when its message has one of the playbook's `enquiry:` phrases (`enquiryLink`). Abhyasika's line had "know more about…" and "abhyasika software", not the demo wording. The same demo text had come on 30 Jul and 28 Nov 2026. Nothing was logged, so the silence was invisible.
- **Fix:** abhyaiska `docs/whatsapp-support.md` `enquiry:` line also has "demo of abhyasika", "demo of my abhyasika", "demo of your library", "study room management software". Left out on purpose: "library management software", which also matched a machine seller and forwarded adverts in the saved chats.
- **Next time:** a new ready-made WhatsApp text (website, advert, listing) needs its words in that line. The campaign reads the line too: with the campaign fully `on`, older chats that match are messaged; on `signups` they are not.
- **Self-roast, same day:** the app's own "I need help with My Abhyasika" button text, the biometric set-up text and dashboard error reports were ignored from unsaved numbers too. They have their own playbook line, `help:` (`playbookHelp`): answered like an enquiry, never a campaign lead, because these people already use the product.
- **Guard:** `TestHelpMessageIsAnsweredNotCampaigned`, `TestStrangerAskingIsLinked`.
