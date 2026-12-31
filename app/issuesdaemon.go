package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Background issue runner: `cs --issues-daemon`, started at login by a
// LaunchAgent (InstallIssuesDaemon) and kept alive by launchd, so issues get
// worked on whenever the Mac is on, with or without a cs window.
//
// Every daemonEvery, for each open project with auto on (not switched off
// with a in the issue picker): count its Claude sessions; while fewer than
// sessionLimit run and its open PR has fewer than autoMaxPerPR(project) issues,
// open sessions for the oldest open issues that aren't skipped, in a PR, or
// already running. Each runs `gai issue` (one at a time across all projects,
// since gai rewrites the shared PR), and the runner answers gai's questions:
// Enter for yes/no, n to the PR rewrite while more of the project's issues
// wait, and the project's PR in gai's "Multiple open PRs" list. When the PR is
// merged or closed its issues stop counting and work starts again; gai opens
// the next PR. It logs to activity.log ("daemon: …") and exits to restart
// when a newer build is installed.

const daemonEvery = 20 * time.Second

type daemonJob struct {
	project  string
	issue    session.Issue
	name     string
	started  time.Time
	answered string
	more     bool // more of this project's issues wait after it
}

// RunIssuesDaemon runs the background loop until killed.
func RunIssuesDaemon() error {
	// launchd starts us with no locale, and tmux then prints the tab in
	// list-panes formats as "_": the session list came back empty, so the
	// runner never saw its own tiles (Claude never "started", counts were
	// off). Every tmux call below inherits this.
	if os.Getenv("LANG") == "" && os.Getenv("LC_ALL") == "" {
		_ = os.Setenv("LANG", "en_US.UTF-8")
	}
	release, err := config.AcquireNamedLock(config.IssuesDaemonLock, "the background issue runner is already running (process %d)")
	if err != nil {
		return err
	}
	defer release()
	session.CloseStaleQueuedIssues()
	logEvent("daemon: started pid=%d", os.Getpid())
	defer flushLogs()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	exe, _ := os.Executable()
	built := modTime(exe)

	var queue []daemonJob
	var job *daemonJob
	issuesAt := map[string]time.Time{}
	issues := map[string][]session.Issue{}
	said := map[string]string{}
	ready := map[string]bool{}       // projects already on a fresh base for their new batch
	prSeen := map[string]time.Time{} // when each project last had an open PR of its own
	saidBase := map[string]string{}  // last "not starting a new batch yet" reason logged
	parkedDone := map[string]bool{}  // parked gai tiles already picked up again
	limitDone := map[string]bool{}   // sessions already resumed after a usage limit
	colored := loadColors()          // the /color cs gave each issue session ("" = the user's own)
	comments := loadCommentState()   // GitHub comments already typed into issue tiles (issuecomments.go)
	nextLimitCheck := time.Time{}
	// Claude's "This session belongs to another account" question after an
	// account switch: answered on its own clock (owneraccount.go).
	ownerStop := make(chan struct{})
	defer close(ownerStop)
	go watchOwnerDialogs(ownerStop)
	// WhatsApp linked device (Ctrl+Space B): this process owns the one
	// connection, so it keeps working with the TUI closed.
	whatsapp.ReopenTile = func(dir, id, oldTile string) (string, bool, error) {
		issue := 0 // an issue tile (cc_<folder>_i<N>) comes back under its issue name
		if i := strings.LastIndex(oldTile, "_i"); i > 0 {
			issue, _ = strconv.Atoi(oldTile[i+2:])
		}
		return session.ResumeSession(dir, session.RealClaude(), id, issue)
	}
	go (&whatsapp.Runner{Log: logEvent, Claude: session.RealClaude(), Alert: alertUser,
		Projects: func() []string { return config.LoadConfig().OpenProjects }}).Run(ownerStop)
	nextScan := time.Time{}

	for {
		select {
		case <-stop:
			logEvent("daemon: stopped")
			return nil
		case <-time.After(time.Second):
		}

	drain:
		for {
			select {
			case name := <-rcReset:
				delete(rcTries, name)
			default:
				break drain
			}
		}

		// Usage-limit resumes on their own clock: the issue scan below waits
		// while a gai job runs (up to 5 min), which left tiles stopped long
		// after the reset.
		if time.Now().After(nextLimitCheck) {
			nextLimitCheck = time.Now().Add(15 * time.Second)
			backToPrimary(time.Now())
			if list, _, err := session.ListExternalSessions(); err == nil {
				if at := resumeAfterLimit(list, limitDone, time.Now()); !at.IsZero() && at.Before(nextLimitCheck) {
					nextLimitCheck = at // a reset is due before the next scan
				}
				colorIssueSessions(list, colored)
				deliverIssueComments(list, comments, time.Now())
				sendProofAfterRC(list, limitDone, time.Now())
			}
		}

		// The current gai job: answer its questions, finish when Claude runs.
		if job != nil {
			if done := stepDaemonJob(job, issues[job.project]); done {
				job = nil
			}
			continue
		}
		if len(queue) > 0 {
			next := queue[0]
			queue = queue[1:]
			// Queued minutes ago: it may have closed since (a PR merged).
			if closed, err := session.IssueClosed(next.project, next.issue.Number); err != nil || closed {
				why := "it is closed on GitHub"
				if err != nil {
					why = fmt.Sprintf("GitHub didn't say whether it is still open (%v)", err)
				}
				logEvent("daemon: not starting #%d in %s: %s", next.issue.Number, filepath.Base(next.project), why)
				session.CloseQueuedIssue(next.project, next.issue.Number)
				continue
			}
			if err := prepareLane(next.project, config.LoadConfig().OpenProjects); err != nil {
				logEvent("daemon: not starting #%d in %s yet: %v", next.issue.Number, filepath.Base(next.project), err)
				session.CloseQueuedIssue(next.project, next.issue.Number)
				continue
			}
			name, err := session.StartIssueSession(next.project, next.issue)
			if err != nil {
				logEvent("daemon: could not start #%d in %s: %v", next.issue.Number, filepath.Base(next.project), err)
				continue
			}
			next.name, next.started = name, time.Now()
			next.more = false
			for _, q := range queue {
				if q.project == next.project {
					next.more = true
				}
			}
			logEvent("daemon: starting #%d in %s", next.issue.Number, filepath.Base(next.project))
			// Its colour now, so the new tile is drawn in it from the start.
			if list, _, err := session.ListExternalSessions(); err == nil {
				colorIssueSessions(list, colored)
			}
			job = &next
			continue
		}

		// Nothing running: a newer build replaces this process (launchd
		// starts it again through the launcher, which builds it).
		if built != (time.Time{}) && modTime(exe).After(built) {
			logEvent("daemon: newer build installed, restarting")
			return nil
		}
		if time.Now().Before(nextScan) {
			continue
		}
		nextScan = time.Now().Add(daemonEvery)

		cfg := config.LoadConfig()
		// After a restart this runner starts at login, before cs has reopened
		// the tiles the restart closed: it saw none open and started 6 new
		// issues on top of the 8 cs reopened a moment later (practice-stack,
		// 2026-12-08 17:01). Wait for cs to reopen them first.
		if why := tilesAwaitingReopen(); why != "" {
			if said["reopen"] != why {
				said["reopen"] = why
				logEvent("daemon: not starting issues yet: %s", why)
			}
			continue
		}
		delete(said, "reopen")
		sessions, _, err := session.ListExternalSessions()
		if err != nil {
			continue
		}
		// A tile given up on earlier at gai's last question: finish it, or it
		// holds a session slot for good.
		if job = parkedJob(cfg.OpenProjects, sessions, parkedDone); job != nil {
			continue
		}
		for _, p := range cfg.OpenProjects {
			keepCopySkips(p)
			if !autoEnabled(p) {
				continue
			}
			running := 0
			busy := map[int]bool{}
			for _, e := range sessions {
				if e.Path != p && !strings.HasPrefix(e.Path, p+string(filepath.Separator)) {
					continue
				}
				if closeNetworkDeadTile(p, e) {
					continue // no longer busy; started again after gaiRetryAfter
				}
				if n := session.IssueNumberOf(e.Name); n > 0 {
					busy[n] = true
				}
				if e.Status != "" || session.IssueNumberOf(e.Name) > 0 || strings.HasPrefix(e.Name, session.ExternalPrefix) {
					running++
				}
			}
			own := make(map[int]bool, len(busy)) // joining counts this folder's only
			for n := range busy {
				own[n] = true
			}
			siblingIssueBusy(p, sessions, busy) // a copy's issues are busy here too (siblings.go)
			if shared := session.SharedBranch(p) != ""; shared {
				if why := laneBlocked(p, cfg.OpenProjects, running); why != "" {
					if key := "lane " + why; said[p] != key {
						said[p] = key
						logEvent("daemon: %s: not starting issues: %s", filepath.Base(p), why)
					}
					continue
				} else if session.SharedBranch(p) == "" {
					issuesAt[p] = time.Time{} // moved: its list still names the other copy's PR
					continue
				}
			}
			limit := sessionLimit(p)
			free := limit - running
			if free <= 0 {
				if key := fmt.Sprint("full", running, limit); said[p] != key {
					said[p] = key
					logEvent("daemon: %s: %d sessions running (limit %d); waiting for one to close", filepath.Base(p), running, limit)
				}
				continue
			}
			if time.Since(issuesAt[p]) > autoListMaxAge {
				list, err := session.ListOpenIssues(p)
				if err != nil {
					logEvent("daemon: %s issues: %v", filepath.Base(p), err)
					continue
				}
				issues[p], issuesAt[p] = list, time.Now()
				writeIssueCache(p, list) // the window's strip reads it
				// That fetch can take many seconds (after a restart, 12s), so
				// the sessions counted above are stale: count again on the
				// next tick, with this list.
				nextScan = time.Now()
				continue
			}
			// Includes a PR of yours from the checked-out branch that lists no
			// issues yet (gai's body can come out without "Closes #…", like
			// glitchgrab #577): the batch keeps going on it with no branch switch.
			room, pr := prRoom(p, issues[p])
			unclear := prUnclear(issues[p])
			// gai's question is already waiting in a tile: more tiles would
			// only ask it again.
			if unclear && time.Since(prAsked[p]) < gaiRetryAfter {
				continue
			}
			room -= joining(issues[p], own)
			if room <= 0 {
				if key := fmt.Sprint(pr, "full"); said[p] != key {
					said[p] = key
					logEvent("daemon: %s PR #%d has %d issues (the limit); waiting for it to be merged", filepath.Base(p), pr, autoMaxPerPR(p))
				}
				continue
			}
			skipped := readSkipped(p)
			offer := 0
			for _, is := range issues[p] {
				if is.PR == 0 && !is.Waits() && !busy[is.Number] && !skipped[is.Number] && !gaiFailedRecently(p, is.Number) {
					offer++
				}
			}
			if key := fmt.Sprint(running, room, offer); said[p] != key {
				said[p] = key
				logEvent("daemon: %s: %d running, %d free, PR #%d room %d, %d issue(s) to start", filepath.Base(p), running, free, pr, room, offer)
			}
			if offer == 0 {
				continue
			}
			// The project's PR just went away (merged): for a moment GitHub
			// still shows its issues open and on no PR, and they were all
			// started again (practice-stack #3244 → #3254, 2026-11-14). Wait
			// until GitHub has closed them and the list has caught up.
			if pr > 0 {
				prSeen[p] = time.Now()
			} else if since := time.Since(prSeen[p]); since < prSettle {
				if key := "settle"; said[p] != key {
					said[p] = key
					logEvent("daemon: %s: its PR closed %s ago; new batch waits %s for GitHub to close that PR's issues", filepath.Base(p), since.Round(time.Second), prSettle)
				}
				continue
			}
			// A new batch (no open PR of the project's own): start it from an
			// up-to-date main, not the merged branch (batchbase.go). Only when
			// an issue is about to start; once its PR exists, the batch
			// continues on that branch.
			// Not when PRs are open and only you can say which: that isn't a new batch.
			if pr == 0 && !unclear && !ready[p] {
				// Switching branches under a working session moved its
				// commits onto main (practice-stack, 6 Oct 11:12: "1 running",
				// tree clean for that moment). The switch waits until no
				// Claude session is open in the project at all.
				// Already on the default branch: nothing to switch, so an open
				// session (glitchgrab #542, kept open for days) mustn't hold
				// the batch back. Start from main as it is; the pull waits
				// for a moment with no session open (it would change their files).
				onMain, why := running > 0 && onDefaultBranch(p), ""
				if onMain {
					why = staleDev(p)
				}
				if why != "" {
					if saidBase[p] != why {
						saidBase[p] = why
						logEvent("daemon: %s: not starting a new batch yet: %s", filepath.Base(p), why)
					}
					continue
				} else if onMain {
					ready[p] = true
					delete(saidBase, p)
					logEvent("daemon: %s: new batch starts on the current main (%d session(s) open, so no pull now)", filepath.Base(p), running)
				} else if running > 0 {
					why := fmt.Sprintf("%d session(s) still open; the switch to an up-to-date main waits until they're closed", running)
					if saidBase[p] != why {
						saidBase[p] = why
						logEvent("daemon: %s: not starting a new batch yet: %s", filepath.Base(p), why)
					}
					continue
				} else if ok, why := freshBase(p); !ok {
					if saidBase[p] != why {
						saidBase[p] = why
						logEvent("daemon: %s: not starting a new batch yet: %s", filepath.Base(p), why)
					}
					continue
				}
				ready[p] = true
				delete(saidBase, p)
			}
			if pr > 0 {
				delete(ready, p) // the next time no PR is open, clean up again
			}
			n := min(free, room)
			if unclear {
				n = min(n, 1) // one tile asks; the rest wait for its answer
			}
			// The picker's order: what people asked for before your own.
			for _, is := range startOrder(p, issues[p]) {
				if n == 0 {
					break
				}
				if is.PR > 0 || is.Waits() || busy[is.Number] || skipped[is.Number] || gaiFailedRecently(p, is.Number) {
					continue
				}
				if _, err := session.QueueIssueSession(p, is); err != nil {
					logEvent("daemon: could not open #%d's tile: %v", is.Number, err)
					continue
				}
				queue = append(queue, daemonJob{project: p, issue: is})
				busy[is.Number] = true
				n--
			}
			if len(queue) > 0 {
				logEvent("daemon: %s: %d running, %d free, PR room %d: queued %d issue(s)", filepath.Base(p), running, free, room, len(queue))
				break // one project per scan; the rest next time
			}
		}
	}
}

// gaiFailed: when gai last stopped before Claude started, per project#issue.
// Such an issue isn't started again for gaiRetryAfter, so a gai that fails
// (a PR it can't create) doesn't run in a loop once its tile is closed.
var gaiFailed = map[string]time.Time{}

const gaiRetryAfter = 30 * time.Minute

// prSettle: how long after a project's PR goes away a new batch waits, so
// the list read next no longer shows the merged PR's issues as free.
const prSettle = 2 * time.Minute

// prAsked: when gai's "which PR" was last left for the user, per project.
var prAsked = map[string]time.Time{}

// alertCmd passes text as an argument, never inside the script: Go's %q
// writes a Marathi or emoji joiner as \u200d, which AppleScript refuses, so
// the notification never showed.
func alertCmd(text string) *exec.Cmd {
	return exec.Command("osascript", "-e", "on run argv", "-e",
		"display notification (item 1 of argv) with title \"claude-squad\"", "-e", "end run", "--", text)
}

// alertUser shows a macOS notification; best effort, the tile still waits.
var alertUser = func(text string) {
	_ = alertCmd(text).Run()
}

func gaiFailedRecently(project string, n int) bool {
	at, ok := gaiFailed[fmt.Sprint(project, "#", n)]
	return ok && time.Since(at) < gaiRetryAfter
}

// gaiNetworkErr matches what gh prints when GitHub can't be reached or is
// failing. Keep it in step with _gai_gh_read's list in gai-tools `gai`, plus
// gai's own words when its gh login check can't reach GitHub (#2944).
var gaiNetworkErr = regexp.MustCompile(`(?i)i/o timeout|dial tcp|error connecting to|connection (reset|refused)|tls handshake|no such host|network is unreachable|client\.timeout|unexpected eof|HTTP 50[234]|status code: 50[234]|could not reach github|github unreachable`)

// deadChecked: when GitHub was last asked about a dead tile, by session name.
var deadChecked = map[string]time.Time{}

const deadCheckEvery = 5 * time.Minute

var listDeadIssues = session.ListOpenIssues

// closeNetworkDeadTile closes an issue tile whose gai died on a GitHub or
// network error, and reports whether it did. Nothing can be done in such a
// tile, and an open tile counts as busy, so the issue was stuck until someone
// closed it by hand (#2987). Any other error stays on screen for the user: a
// PR gai can't create, a login, a bad issue.
func closeNetworkDeadTile(project string, e *session.ExternalSession) bool {
	n := session.IssueNumberOf(e.Name)
	if n == 0 || e.Kind != session.KindTmux || !session.PaneDead(e.Name) {
		return false
	}
	history := session.PaneHistory(e.Name)
	attached := strings.Contains(history, "✓ Attached ")
	if !gaiDiedOnNetwork(history) || time.Since(deadChecked[e.Name]) < deadCheckEvery || detaching(e.Name) {
		return false
	}
	// Ask GitHub, not the screen: another issue's gai can write this one onto
	// the PR after its tile died (#2987). No answer keeps the tile too, so
	// nothing is closed during an outage.
	deadChecked[e.Name] = time.Now()
	list, err := listDeadIssues(project)
	if err == nil && attached && issuePR(list, n) > 0 {
		// gai attached it, then died before Claude started (#3327: TLS timeout
		// on the PR body write). The runner skips issues on a PR, so take it
		// off first; the tile closes once GitHub shows it off, and the issue
		// starts again. A failed removal is tried again on the next check.
		detachDeadTile(project, e.Name, n, issuePR(list, n), history)
		return false
	}
	if err != nil || !issueNotOnPR(list, n) {
		logEvent("daemon: #%d: dead tile kept (on a PR, or GitHub didn't answer: %v)", n, err)
		return false
	}
	if err := session.KillSession(e.Name); err != nil {
		logEvent("daemon: could not close dead tile %s: %v", e.Name, err)
		return false
	}
	logEvent("daemon: #%d: gai died on a GitHub error, tile closed, starts again when a slot is free (at most every %s): %s", n, gaiRetryAfter, gaiLastWords(history))
	return true
}

// issueNotOnPR reports whether issue n is open and on no PR, so the runner
// starts it again once its tile closes.
func issueNotOnPR(list []session.Issue, n int) bool {
	for _, is := range list {
		if is.Number == n {
			return is.PR == 0
		}
	}
	return false
}

// issuePR returns the PR open issue n is on, 0 when none or not listed.
func issuePR(list []session.Issue, n int) int {
	for _, is := range list {
		if is.Number == n {
			return is.PR
		}
	}
	return 0
}

// removeDeadFromPR takes an issue off its PR; a var so tests don't run gai.
var removeDeadFromPR = removeFromPR

var (
	detachMu  sync.Mutex
	detachSet = map[string]bool{}
)

// detaching reports whether a dead tile's issue is being taken off its PR.
func detaching(name string) bool {
	detachMu.Lock()
	defer detachMu.Unlock()
	return detachSet[name]
}

// detachDeadTile takes a dead tile's attached issue off its PR in the
// background (gai can take a minute), then closes the tile once GitHub shows
// it off, so the runner starts it again.
func detachDeadTile(project, name string, n, pr int, history string) {
	detachMu.Lock()
	detachSet[name] = true
	detachMu.Unlock()
	logEvent("daemon: #%d: gai died after attaching it to PR #%d, before Claude started (%s); taking it off the PR to start again",
		n, pr, gaiLastWords(history))
	go func() {
		defer func() {
			detachMu.Lock()
			delete(detachSet, name)
			detachMu.Unlock()
		}()
		if err := removeDeadFromPR(project, n, pr); err != nil {
			logEvent("daemon: #%d: could not take it off PR #%d: %v; tried again in %s", n, pr, err, deadCheckEvery)
			return
		}
		list, err := listDeadIssues(project)
		if err != nil || !issueNotOnPR(list, n) {
			logEvent("daemon: #%d: still on a PR after removing (or GitHub didn't answer: %v); tried again in %s", n, err, deadCheckEvery)
			return
		}
		// The user may have started the issue again in this tile meanwhile.
		if !session.PaneDead(name) {
			logEvent("daemon: #%d: off PR #%d; tile %s is live again, left open", n, pr, name)
			return
		}
		if err := session.KillSession(name); err != nil {
			logEvent("daemon: could not close dead tile %s: %v", name, err)
			return
		}
		logEvent("daemon: #%d: off PR #%d, dead tile closed, starts again when a slot is free (at most every %s)", n, pr, gaiRetryAfter)
	}()
}

// gaiCanRetry reports whether a dead gai's screen shows a failure that
// closing the tile and starting the issue again can fix as is. Not once gai
// attached the issue: the runner skips issues on a PR, so it must come off
// the PR first (detachDeadTile).
func gaiCanRetry(history string) bool {
	return !strings.Contains(history, "✓ Attached ") && gaiDiedOnNetwork(history)
}

// gaiDiedOnNetwork reports whether a dead gai's last words are a GitHub or
// network error. Not when the failure is local (Ollama on localhost): it
// needs the user.
func gaiDiedOnNetwork(history string) bool {
	words := gaiLastWords(history)
	low := strings.ToLower(words)
	for _, local := range []string{"localhost", "127.0.0.1", "ollama"} {
		if strings.Contains(low, local) {
			return false
		}
	}
	return gaiNetworkErr.MatchString(words)
}

// gaiLastWords returns the last few lines gai printed, for the log.
func gaiLastWords(screen string) string {
	var keep []string
	lines := strings.Split(screen, "\n")
	if at := deadLineAt(lines); at >= 0 {
		lines = lines[:at] // the dead line, wrapped tail too
	}
	for i := len(lines) - 1; i >= 0 && len(keep) < 4; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			keep = append([]string{l}, keep...)
		}
	}
	return strings.Join(keep, " | ")
}

// parkedJob returns an issue tile of an auto project that still waits at
// gai's extra-instructions question after its job timed out, as a new job;
// nil when there is none. Each tile once, and only with nothing typed in it.
func parkedJob(open []string, sessions []*session.ExternalSession, done map[string]bool) *daemonJob {
	for _, p := range open {
		if !autoEnabled(p) {
			continue
		}
		for _, e := range sessions {
			n := session.IssueNumberOf(e.Name)
			if e.Path != p || n == 0 || e.Status != "" || done[e.Name] ||
				session.SessionAge(e.Name) < issueJobTimeout+time.Minute { // the window's own job may still be on it
				continue
			}
			if line, alive := session.PaneLastLine(e.Name); !alive || !extraPromptUntouched(line) {
				continue
			}
			done[e.Name] = true
			logEvent("daemon: #%d in %s still waits at gai's last question; answering it", n, filepath.Base(p))
			return &daemonJob{project: p, issue: session.Issue{Number: n}, name: e.Name, started: time.Now()}
		}
	}
	return nil
}

// stepDaemonJob answers one gai job's questions; true when it is done
// (Claude runs, gai stopped, or it timed out).
func stepDaemonJob(j *daemonJob, issues []session.Issue) bool {
	line, alive := session.PaneLastLine(j.name)
	switch {
	case !alive || session.PaneDead(j.name):
		logEvent("daemon: gai issue #%d stopped before Claude started; its tile keeps what gai said: %s",
			j.issue.Number, gaiLastWords(session.PaneHistory(j.name)))
		gaiFailed[fmt.Sprint(j.project, "#", j.issue.Number)] = time.Now()
		return true
	case time.Since(j.started) > issueJobTimeout:
		logEvent("daemon: #%d taking long; leaving it in its tile", j.issue.Number)
		return true
	case gaiListLine(line):
		if j.answered != "pr" {
			j.answered = "pr"
			screen := session.PaneScreen(j.name)
			if !gaiAsksPR(screen) {
				return false
			}
			target := 0
			if room, pr := prRoom(j.project, issues); pr > 0 && room > 0 {
				target = pr
			}
			keys, ok := prKeys(screen, target)
			if !ok && target == 0 {
				keys, ok = lanePRKeys(screen, j.project) // a copy: its own PR or a new one
			}
			if ok {
				_ = session.SendKeys(j.name, keys...)
				logEvent("daemon: #%d picked %s", j.issue.Number, pickedLabel(target, j.project))
			} else {
				logEvent("daemon: #%d gai asks which PR; none of this project's in its list, left in its tile", j.issue.Number)
				prAsked[j.project] = time.Now()
				alertUser(fmt.Sprintf("%s #%d: pick a PR in its tile", filepath.Base(j.project), j.issue.Number))
			}
		}
	case isGaiPrompt(line) && promptKey(line) != j.answered:
		j.answered = promptKey(line)
		if strings.Contains(line, "Rewrite the PR title and body") && j.more {
			_ = session.PressKeys(j.name, "n")
		} else if note := siblingNote(j.project); note != "" && gaiExtraPrompt(line) {
			_ = session.PressKeys(j.name, note) // a copy: stay in this folder
		} else {
			_ = session.PressEnter(j.name)
		}
		logEvent("daemon: #%d answered %q", j.issue.Number, line)
	}
	// Claude started in the tile: gai is done with the PR.
	if sessions, _, err := session.ListExternalSessions(); err == nil {
		for _, e := range sessions {
			if e.Name == j.name && e.Status != "" {
				logEvent("daemon: #%d: Claude is working", j.issue.Number)
				session.KeepOnExit(j.name, false)
				return true
			}
		}
	}
	return false
}

// autoEnabled reports whether the auto issue loop runs for project.
func autoEnabled(project string) bool {
	f := autoOffFile(project)
	if f == "" {
		return false
	}
	_, err := os.Stat(f)
	return err != nil
}

func modTime(path string) time.Time {
	if st, err := os.Stat(path); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

// onDefaultBranch reports whether project has its default branch (origin's
// HEAD, else main) checked out.
func onDefaultBranch(project string) bool {
	def := "main"
	if out, err := exec.Command("git", "-C", project, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output(); err == nil {
		if d, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "origin/"); ok {
			def = d
		}
	}
	out, err := exec.Command("git", "-C", project, "branch", "--show-current").Output()
	return err == nil && strings.TrimSpace(string(out)) == def
}

// staleDev says why an existing local "dev" would change files if gai
// switched to it (it has work that isn't in the checked-out main), or "".
// A dev that is only an older copy of main is deleted instead. gai cuts the
// batch's branch as dev and reuses one that exists; with sessions open that
// switch must not touch their files.
func staleDev(project string) string {
	if exec.Command("git", "-C", project, "rev-parse", "--verify", "-q", "refs/heads/dev").Run() != nil {
		return "" // no dev: gai makes it from main, nothing changes
	}
	if exec.Command("git", "-C", project, "diff", "--quiet", "HEAD", "dev").Run() == nil {
		return "" // same files as main
	}
	// Only an older copy of main (its files equal one of main's last 50
	// commits, e.g. before the release commits): nothing of its own, so it is
	// deleted (the user agreed, 9 Oct) and gai makes a fresh dev from main.
	out, _ := exec.Command("git", "-C", project, "rev-list", "--first-parent", "-50", "HEAD").Output()
	for _, c := range strings.Fields(string(out)) {
		if exec.Command("git", "-C", project, "diff", "--quiet", c, "dev").Run() == nil {
			if exec.Command("git", "-C", project, "branch", "-D", "dev").Run() == nil {
				logEvent("daemon: %s: deleted the old local dev (same files as main at %.8s, nothing of its own)", filepath.Base(project), c)
				return ""
			}
		}
	}
	return "an old local dev branch has work that isn't in main; gai would switch to it under the open sessions. Merge or delete it, or close the sessions"
}

// tilesAwaitingReopen says why issues must wait for cs: the tiles open before
// a restart (live-tiles.json) belong to an older tmux server than the one
// running now (or none runs), so cs hasn't reopened them yet. "" = go ahead.
func tilesAwaitingReopen() string {
	saved, ok := loadLiveTiles()
	if !ok || saved.Server == "" || len(saved.Tiles) == 0 {
		return ""
	}
	if server := tmuxServerID(); server != saved.Server {
		return fmt.Sprintf("%d tile(s) open before the restart aren't reopened yet; open cs to reopen them", len(saved.Tiles))
	}
	return ""
}
