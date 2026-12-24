package config

import (
	"slices"
	"testing"
)

func TestProjectOrderAndHidden(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	c := DefaultConfig()
	c.OpenProjects = []string{"/a", "/b", "/c"}
	c.ActiveProject = "/c"
	if err := c.SetProjectOrder([]string{"/c", "/temporary", "/a"}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetProjectHidden("/a", true); err != nil {
		t.Fatal(err)
	}
	got := LoadConfig()
	if !slices.Equal(got.OpenProjects, []string{"/c", "/a", "/b"}) || !slices.Equal(got.HiddenProjects, []string{"/a"}) {
		t.Fatalf("saved order %v, hidden %v", got.OpenProjects, got.HiddenProjects)
	}
	// Shown again, it counts as just added: a quiet project stays on the row.
	if err := c.SetProjectHidden("/b", false); err != nil || c.ProjectAdded["/b"].IsZero() {
		t.Fatalf("shown project not marked as added (%v)", err)
	}
	// Closing the selected tab doesn't land on a hidden one.
	if err := c.CloseProject("/c"); err != nil || c.ActiveProject != "/b" {
		t.Fatalf("active after close = %s (%v), want /b", c.ActiveProject, err)
	}
	if err := c.CloseProject("/a"); err != nil || len(c.HiddenProjects) != 0 {
		t.Fatalf("closed project still hidden: %v (%v)", c.HiddenProjects, err)
	}
}
