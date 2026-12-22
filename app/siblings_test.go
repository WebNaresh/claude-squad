package app

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"claude-squad/config"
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
	runLanePR = func(p string, args []string) error { ran = append(ran, append([]string{filepath.Base(p)}, args...)); return nil }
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
