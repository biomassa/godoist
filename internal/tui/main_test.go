package tui

import (
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestMain points the cache, state and config dirs at a temp dir, so no test writes the
// real ~/.cache/godoist. It also turns the status timer off: a test gets one only if it
// asks (see recordTicks).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "godoist-test-")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		os.Setenv(k, dir)
	}
	statusTick = func(time.Duration, int) tea.Cmd { return nil }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
