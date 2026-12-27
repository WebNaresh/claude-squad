package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-squad/config"
	"claude-squad/session"

	"github.com/charmbracelet/x/ansi"
)

func TestNewPRKeys(t *testing.T) {
	screen := "Multiple open PRs — select one:\n  ▶ #4116: @me · dev · 2026-12-21 · 5 issues · x\n    #4117: @me · dev2 · 2026-12-21 · 0 issues · y\n    Create a new PR\n"
	keys, ok := newPRKeys(screen)
	if !ok || len(keys) != 3 || keys[0] != "Down" || keys[2] != "Enter" {
		t.Fatalf("keys %v %v", keys, ok)
	}
	if m := prRowBranchRe.FindStringSubmatch("    #4117: @me · dev2 · 2026-12-21 · 0 issues · y"); m == nil || m[1] != "4117" || m[2] != "dev2" {
		t.Fatalf("row branch: %v", m)
	}
}

func gitA(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
}

// TestPrepareLane: before gai runs in a copy, the copy gets its own PR
// (gai would put the issue on the other copy's lone PR), never while it
// shares the other copy's branch; a project without copies is untouched.
func TestPrepareLane(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", filepath.Join(root, "cs"))
	origin := filepath.Join(root, "origin.git")
	gitA(t, root, "init", "-q", "--bare", "-b", "main", origin)
	seed := filepath.Join(root, "seed")
	gitA(t, root, "clone", "-q", origin, seed)
	gitA(t, seed, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init")
	gitA(t, seed, "push", "-q", "origin", "HEAD:main")
	a, b, solo := filepath.Join(root, "proj"), filepath.Join(root, "proj copy"), filepath.Join(root, "solo")
	for _, d := range []string{a, b} {
		gitA(t, root, "clone", "-q", origin, d)
		gitA(t, d, "switch", "-q", "-c", "dev")
	}
	gitA(t, root, "init", "-q", solo)
	cfg := config.LoadConfig()
	cfg.OpenProjects = []string{a, b, solo}
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	var ran [][]string
	oldRun, oldPR := runLanePR, openPRFrom
	defer func() { runLanePR, openPRFrom = oldRun, oldPR }()
	runLanePR = func(p string, args []string) error {
		ran = append(ran, append([]string{filepath.Base(p)}, args...))
		return nil
	}
	prs := map[string]string{"dev": "4116"}
	openPRFrom = func(p, br string) (string, error) { return prs[br], nil }

	if err := prepareLane(solo, cfg.OpenProjects); err != nil || len(ran) != 0 {
		t.Fatalf("no copies: %v %v", err, ran)
	}
	if err := prepareLane(b, cfg.OpenProjects); err == nil {
		t.Fatal("copy on the original's dev: started")
	}
	if err := prepareLane(a, cfg.OpenProjects); err != nil || len(ran) != 0 {
		t.Fatalf("original with its PR: %v %v", err, ran)
	}
	gitA(t, b, "switch", "-q", "-c", "dev2")
	if err := prepareLane(b, cfg.OpenProjects); err != nil || len(ran) != 1 || ran[0][0] != "proj copy" {
		t.Fatalf("copy on dev2 with no PR: %v %v", err, ran)
	}
	prs["dev2"] = "4117"
	gitA(t, b, "switch", "-q", "main")
	ran = nil
	if err := prepareLane(b, cfg.OpenProjects); err != nil || len(ran) != 1 || !strings.Contains(strings.Join(ran[0], " "), "--branch=dev3") {
		t.Fatalf("copy on main: %v %v", err, ran)
	}
}

// Issues running in a copy go to the copy's PR: they must not make this
// project's PR look full (2026-12-26: 6 of 10, shown as "PR full" because 7
// had been queued in the other folder).
func TestStripIgnoresCopysIssues(t *testing.T) {
	m, project := autoHome(t, 4, 6, 20)
	other := t.TempDir()
	for _, d := range []string{project, other} {
		gitA(t, d, "init", "-q")
		gitA(t, d, "remote", "add", "origin", "https://example.com/x/y.git")
	}
	cfg := config.LoadConfig()
	cfg.OpenProjects = []string{project, other}
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := (sessionLimits{PerPR: 10}).write(); err != nil {
		t.Fatal(err)
	}
	perPRCache.at = time.Time{}
	defer func() { perPRCache.at = time.Time{} }()
	ext := m.list.ExternalSessions()
	for i := 0; i < 7; i++ {
		ext = append(ext, &session.ExternalSession{Kind: session.KindTmux, Name: fmt.Sprintf("%sq_i%d", session.ExternalPrefix, 200+i), Path: other})
	}
	m.list.SetExternal(ext)
	m.progress = loadProgress()
	if len(m.busyIssues(project)) != 11 {
		t.Fatalf("the copy's issues aren't seen: %v", m.busyIssues(project))
	}
	if s := m.projectStats(project); s.prFull || s.inPR != 6 {
		t.Errorf("6 of 10 with a busy copy: %+v", s)
	}
	m.projectTabs.SetProjects([]string{project, other}, project)
	if got := ansi.Strip(m.renderProgress(240)); strings.Contains(got, "first)") {
		t.Errorf("nothing queued elsewhere: %q", got)
	}
	for _, e := range ext[len(ext)-3:] {
		e.QueuedBy = os.Getpid() // no runner in tests: the window's queue counts
	}
	want := fmt.Sprintf("4/6 running (next: %s starts 3 first)", filepath.Base(other))
	if got := ansi.Strip(m.renderProgress(240)); !strings.Contains(got, want) {
		t.Errorf("want %q in %q", want, got)
	}
	// With the runner up, issues picked by hand don't hold it up; its own do.
	was := daemonRunning
	daemonRunning = func() bool { return true }
	defer func() { daemonRunning = was }()
	if got := ansi.Strip(m.renderProgress(240)); strings.Contains(got, "first)") {
		t.Errorf("the window's queue doesn't delay the runner: %q", got)
	}
	for _, e := range ext[len(ext)-3:] {
		e.QueuedBy = os.Getpid() + 1
	}
	if got := ansi.Strip(m.renderProgress(240)); !strings.Contains(got, want) {
		t.Errorf("runner's queue: want %q in %q", want, got)
	}
}

// A skip belongs to the repo: skipped in the copy, the original's runner must
// not start it (practice-stack #4017-#4021), and taking it back in either
// folder takes it back in both. Another repo keeps its own list.
func TestSkipSharedByCopies(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", filepath.Join(root, "cs"))
	a, b, solo := filepath.Join(root, "proj"), filepath.Join(root, "proj copy"), filepath.Join(root, "solo")
	for d, url := range map[string]string{a: "https://github.com/o/r.git", b: "git@github.com:o/r.git", solo: "https://github.com/o/solo"} {
		gitA(t, root, "init", "-q", d)
		gitA(t, d, "remote", "add", "origin", url)
	}
	cfg := config.LoadConfig()
	cfg.OpenProjects = []string{a, b, solo}
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	// /skip writes only the file of the folder it runs in.
	if err := os.MkdirAll(filepath.Dir(skippedFile(b)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skippedFile(b), []byte("[4017, 4018]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := readSkipped(a); !s[4017] || !s[4018] {
		t.Fatalf("skipped in the copy, free in the original: %v", s)
	}
	if s := readSkipped(solo); len(s) != 0 {
		t.Fatalf("another repo got the skips: %v", s)
	}
	// The runner's scan keeps them when the copy's tab is closed.
	keepCopySkips(a)
	cfg.OpenProjects = []string{a, solo}
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if s := readSkipped(a); !s[4017] || !s[4018] {
		t.Fatalf("skips lost with the copy's tab: %v", s)
	}
	cfg.OpenProjects = []string{a, b, solo}
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	writeSkipped(a, []int{4018}) // #4017 taken back in the original
	for _, p := range []string{a, b} {
		if s := readSkipped(p); s[4017] || !s[4018] {
			t.Fatalf("%s after taking #4017 back: %v", filepath.Base(p), s)
		}
	}
}
