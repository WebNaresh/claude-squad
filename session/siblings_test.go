package session

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNormalizeRemote(t *testing.T) {
	a := normalizeRemote("git@github.com:Navibyte/practise_stack.git\n")
	b := normalizeRemote("https://github.com/navibyte/practise_stack/")
	if a != b || a != "github.com/navibyte/practise_stack" {
		t.Fatalf("%q vs %q", a, b)
	}
}

// TestChoosePRSkipsCopysBranch: a copy of the repo never takes the PR whose
// branch the original has checked out (2026-12-21: the copy's 6 issues went
// onto the original's #4116).
func TestChoosePRSkipsCopysBranch(t *testing.T) {
	orig := PRInfo{Number: 4116, Author: "me", Head: "dev"}
	lane := PRInfo{Number: 4117, Author: "me", Head: "dev2"}
	if pr, unclear := ChoosePR([]PRInfo{orig, lane}, "me", "dev2", map[string]bool{"dev": true}); pr != 4117 || unclear {
		t.Fatalf("copy on dev2: %d %v, want 4117", pr, unclear)
	}
	if pr, unclear := ChoosePR([]PRInfo{orig}, "me", "dev2", map[string]bool{"dev": true}); pr != 0 || unclear {
		t.Fatalf("copy with no PR yet: %d %v, want a new one (0, false)", pr, unclear)
	}
	if pr, _ := ChoosePR([]PRInfo{orig, lane}, "me", "dev", map[string]bool{"dev2": true}); pr != 4116 {
		t.Fatalf("original on dev: %d, want 4116", pr)
	}
}

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
}

// TestSharedBranchAndOwnLane: a copied folder on the original's branch is
// seen, and moves onto dev2 cut from origin's main.
func TestSharedBranchAndOwnLane(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	gitT(t, root, "init", "-q", "--bare", "-b", "main", origin)
	seed := filepath.Join(root, "seed")
	gitT(t, root, "clone", "-q", origin, seed)
	gitT(t, seed, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init")
	gitT(t, seed, "push", "-q", "origin", "HEAD:main")
	a, b := filepath.Join(root, "proj"), filepath.Join(root, "proj copy")
	for _, d := range []string{a, b} {
		gitT(t, root, "clone", "-q", origin, d)
		gitT(t, d, "switch", "-q", "-c", "dev")
	}
	old := openProjects
	openProjects = func() []string { return []string{a, b} }
	defer func() { openProjects = old }()
	remoteMu.Lock()
	remoteCache = map[string]remoteEntry{}
	remoteMu.Unlock()

	if got := RepoSiblings(b); len(got) != 1 || got[0] != a {
		t.Fatalf("siblings of copy: %v", got)
	}
	if SharedBranch(b) != a {
		t.Fatal("copy on dev like the original: not seen")
	}
	nb, err := OwnLaneBranch(b)
	if err != nil || nb != "dev2" || CheckedOutBranch(b) != "dev2" {
		t.Fatalf("own lane: %q %v on %q", nb, err, CheckedOutBranch(b))
	}
	if SharedBranch(b) != "" {
		t.Fatal("still shared after the move")
	}
}
