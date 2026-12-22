package session

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"claude-squad/config"
)

// Sibling folders: two open projects that are clones of one GitHub repo
// (the user copies "practice-stack" to "practice-stack copy" so a second
// batch of issues runs while the first PR waits). Each folder is its own
// lane: its own branch, its own PR, and never an issue the other one is on.
// Before this the copy, still on the original's "dev", took the original's
// PR as its own and gai attached all its issues there (2026-12-21, #4116).

// remoteCache keeps each folder's origin URL for a minute: the issue loops
// ask every 20 s for every project.
var (
	remoteMu    sync.Mutex
	remoteCache = map[string]remoteEntry{}
)

type remoteEntry struct {
	url string
	at  time.Time
}

// OriginURL is dir's origin remote, normalised (no ".git", no trailing
// slash, lower case, ssh and https forms alike), or "".
func OriginURL(dir string) string {
	remoteMu.Lock()
	e, ok := remoteCache[dir]
	remoteMu.Unlock()
	if ok && time.Since(e.at) < time.Minute {
		return e.url
	}
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	url := ""
	if err == nil {
		url = normalizeRemote(string(out))
	}
	remoteMu.Lock()
	remoteCache[dir] = remoteEntry{url, time.Now()}
	remoteMu.Unlock()
	return url
}

func normalizeRemote(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
	for _, p := range []string{"https://", "http://", "ssh://", "git@"} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.Replace(s, ":", "/", 1) // git@github.com:o/r → github.com/o/r
}

// openProjects is the saved tab list; a var so tests set it.
var openProjects = func() []string { return config.LoadConfig().OpenProjects }

// RepoSiblings returns the other open projects that are clones of dir's repo.
func RepoSiblings(dir string) []string {
	url := OriginURL(dir)
	if url == "" {
		return nil
	}
	var out []string
	for _, p := range openProjects() {
		if p != dir && OriginURL(p) == url {
			out = append(out, p)
		}
	}
	return out
}

// siblingBranches is the set of branches checked out in dir's siblings.
func siblingBranches(dir string) map[string]bool {
	out := map[string]bool{}
	for _, s := range RepoSiblings(dir) {
		if b := checkedOutBranch(s); b != "" {
			out[b] = true
		}
	}
	return out
}

// SharedBranch names the sibling that has dir's branch checked out too (a
// freshly copied folder), or "". Only a feature branch counts: two folders
// on main are fine, gai cuts each its own branch.
func SharedBranch(dir string) string {
	b := checkedOutBranch(dir)
	if b == "" || b == "main" || b == "master" || b == defaultBranch(dir) {
		return ""
	}
	for _, s := range RepoSiblings(dir) {
		if checkedOutBranch(s) == b {
			return s
		}
	}
	return ""
}

// CheckedOutBranch is dir's current branch, or "".
func CheckedOutBranch(dir string) string { return checkedOutBranch(dir) }

func defaultBranch(dir string) string {
	out, err := exec.Command("git", "-C", dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output()
	if err == nil {
		if d, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "origin/"); ok {
			return d
		}
	}
	return "main"
}

// OwnLaneBranch moves dir onto a branch of its own, cut from origin's
// default branch: dev2, dev3, … (the first name no folder, local branch or
// remote branch uses). Refused when dir has uncommitted changes. Returns
// the new branch.
func OwnLaneBranch(dir string) (string, error) {
	if out, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output(); len(strings.TrimSpace(string(out))) > 0 {
		return "", fmt.Errorf("it has uncommitted changes")
	}
	def := defaultBranch(dir)
	_ = exec.Command("git", "-C", dir, "fetch", "origin", def, "--quiet").Run()
	b, err := FreeLaneName(dir)
	if err != nil {
		return "", err
	}
	if out, err := exec.Command("git", "-C", dir, "switch", "-c", b, "origin/"+def).CombinedOutput(); err != nil {
		return "", fmt.Errorf("git switch: %s", strings.TrimSpace(string(out)))
	}
	return b, nil
}

// FreeLaneName is the first of dev2, dev3, … that no copy has checked out
// and that exists neither locally nor on origin.
func FreeLaneName(dir string) (string, error) {
	taken := siblingBranches(dir)
	remote, _ := exec.Command("git", "-C", dir, "ls-remote", "--heads", "origin").Output()
	for n := 2; n < 100; n++ {
		b := fmt.Sprint("dev", n)
		if taken[b] || strings.Contains(string(remote), "refs/heads/"+b+"\n") ||
			exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", "refs/heads/"+b).Run() == nil {
			continue
		}
		return b, nil
	}
	return "", fmt.Errorf("no free devN branch name")
}

// DefaultBranch is origin's default branch for dir (main when unknown).
func DefaultBranch(dir string) string { return defaultBranch(dir) }
