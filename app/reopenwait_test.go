package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// After a restart the issue runner waits until cs has reopened the tiles the
// restart closed, or it counts none open and starts new issues on top of them.
func TestIssuesWaitForTilesToReopen(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", dir)
	server := "100 1"
	old := tmuxServerID
	tmuxServerID = func() string { return server }
	defer func() { tmuxServerID = old }()

	write := func(l liveTiles) {
		data, _ := json.Marshal(l)
		if err := os.WriteFile(filepath.Join(dir, "live-tiles.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if why := tilesAwaitingReopen(); why != "" {
		t.Fatalf("no saved list: want go ahead, got %q", why)
	}
	tiles := []liveTile{{Project: "/p", Name: "cc_p_i1", SessionID: "a", Issue: 1}, {Project: "/p", Name: "cc_p", SessionID: "b"}}
	write(liveTiles{Server: "100 1", Tiles: tiles})
	if why := tilesAwaitingReopen(); why != "" {
		t.Fatalf("same tmux server: want go ahead, got %q", why)
	}
	server = "200 2" // restarted: cs hasn't run on the new server yet
	if why := tilesAwaitingReopen(); why == "" {
		t.Fatal("new tmux server, tiles not reopened: want wait")
	}
	server = "" // no tmux server at all after the restart
	if why := tilesAwaitingReopen(); why == "" {
		t.Fatal("no tmux server, tiles not reopened: want wait")
	}
	write(liveTiles{Server: "200 2"}) // cs reopened them / none were open
	server = "200 2"
	if why := tilesAwaitingReopen(); why != "" {
		t.Fatalf("cs noted the new server: want go ahead, got %q", why)
	}
}
