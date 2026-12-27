package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A project folder typed on the connected Mac (cs remote): a typo is refused,
// not made into a new project.
func TestTypedProjectFolder(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "repo")
	if out, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for _, typed := range []string{"~/repo", repo, repo + "/ "} {
		if got, err := typedProjectFolder(typed, home); err != nil || got != repo {
			t.Errorf("%q = %q, %v", typed, got, err)
		}
	}
	for _, typed := range []string{"", "repo", "~/rep", home + "/nope"} {
		if got, err := typedProjectFolder(typed, home); err == nil {
			t.Errorf("%q accepted as %q", typed, got)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "rep")); err == nil {
		t.Error("typo created a folder")
	}
}
