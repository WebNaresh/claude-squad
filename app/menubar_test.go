package app

import (
	"claude-squad/session"
	"claude-squad/ui"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/stretchr/testify/require"
)

func TestWaitingRowsForMenuBar(t *testing.T) {
	sp := spinner.New()
	m := &home{list: ui.NewList(&sp, false), projectTabs: ui.NewProjectTabs()}
	m.projectTabs.SetProjects([]string{"/p/shop", "/p/app"}, "/p/shop")
	m.list.SetExternal([]*session.ExternalSession{
		{Name: "cc_shop", Path: "/p/shop", Label: "🟢 fix-cart", Status: "waiting"},
		{Name: "cc_shop_2", Path: "/p/shop", Status: "idle"},  // finished, not a question
		{Name: "cc_app", Path: "/p/app", Prompted: true},      // question seen on screen only
		{Name: "cc_gone", Path: "/p/gone", Status: "waiting"}, // no tab to open it in
	})
	now := time.Unix(1000, 0)
	got := m.waitingRows([]waitingRow{{Key: "session:cc_shop", Since: 400}}, now)
	require.ElementsMatch(t, []waitingRow{
		{"session:cc_shop", "fix-cart", "shop", 400}, // keeps when it started
		{"session:cc_app", "app", "app", 1000},
	}, got)
}

func TestTakeMenuJump(t *testing.T) {
	file := filepath.Join(t.TempDir(), "menubar-jump")
	require.Empty(t, takeMenuJump(file, time.Now()))

	require.NoError(t, os.WriteFile(file, []byte("session:cc_shop\n"), 0o600))
	require.Equal(t, "session:cc_shop", takeMenuJump(file, time.Now()))
	require.Empty(t, takeMenuJump(file, time.Now()), "a click is used once")

	require.NoError(t, os.WriteFile(file, []byte("session:cc_shop"), 0o600))
	require.Empty(t, takeMenuJump(file, time.Now().Add(time.Minute)), "an old click is dropped")
	require.NoFileExists(t, file)
}
