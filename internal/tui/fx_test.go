package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/biomassa/godoist/internal/todoist"
)

// x on a one-time task starts a flight to Completed. The row stays, struck through, until
// the flight ends. Then the Completed item lights up, and the animation stops.
func TestCompleteFlight(t *testing.T) {
	m := onRow(t, 1) // alpha, a one-time task
	m.animations = true
	m = send(t, m, key("x"))
	fx := m.fx
	if fx == nil || fx.label != "✓ alpha" || fx.glow < 0 || m.nav[fx.glow].kind != vkCompleted || len(fx.ghosts) != 1 {
		t.Fatalf("fx = %+v", fx)
	}
	if !strings.Contains(rowNames(m), "alpha") {
		t.Fatalf("the row went before the flight ended: %q", rowNames(m))
	}
	if m.fxLayers() == nil {
		t.Error("no flying label")
	}
	fx.start = time.Now().Add(-fx.flight() - fxGlow/2) // the flight is over
	m = send(t, m, fxTickMsg{fx.gen})
	if strings.Contains(rowNames(m), "alpha") || !m.fxGlowing(fx.glow) || m.fx == nil {
		t.Fatalf("after the flight: rows = %q glow = %v", rowNames(m), m.fxGlowing(fx.glow))
	}
	m.fx.start = time.Now().Add(-fx.flight() - fxGlow)
	m = send(t, m, fxTickMsg{fx.gen})
	if m.fx != nil {
		t.Error("the animation did not stop")
	}
}

// A key during the flight removes the row at once, and the label flies on.
func TestFlightKeyDropsRow(t *testing.T) {
	m := onRow(t, 1)
	m.animations = true
	m = send(t, m, key("x"), key("j"))
	if strings.Contains(rowNames(m), "alpha") || m.fx == nil || m.fx.label == "" {
		t.Errorf("rows = %q fx = %+v", rowNames(m), m.fx)
	}
}

// A recurring task blinks in place and does not fly. With animations off, nothing runs.
func TestRecurringBlinksAndOff(t *testing.T) {
	m := onRow(t, 2) // beta, every day
	m.animations = true
	m = send(t, m, key("x"))
	if m.fx == nil || m.fx.label != "" || len(m.fx.blinks) != 1 {
		t.Fatalf("fx = %+v", m.fx)
	}
	line := m.fxRow("t2", "beta", 10)
	if line != "beta" && strings.TrimSpace(line) != "" {
		t.Errorf("blink row = %q", line)
	}
	m = send(t, onRow(t, 1), key("x")) // animations off
	if m.fx != nil || strings.Contains(rowNames(m), "alpha") {
		t.Errorf("off: fx = %v rows = %q", m.fx != nil, rowNames(m))
	}
}

// x in the Completed view flies the task from its row to its project, and the row stays
// until the flight ends. ctrl+z flies from the Completed item to the project.
func TestReopenFlight(t *testing.T) {
	m := send(t, testModel(t), click(5, 14)) // Completed
	m.animations = true
	m = send(t, m, completedMsg{tasks: []todoist.Task{{ID: "c1", ProjectID: "p1", Content: "old", CompletedAt: "2026-09-20T10:00:00Z"}}})
	m.focus, m.rowCur = paneTasks, len(m.rows)-1
	m = send(t, m, key("x"))
	fx := m.fx
	if fx == nil || fx.label != "○ old" || !fx.reopen || fx.glow < 0 || m.nav[fx.glow].projectID != "p1" {
		t.Fatalf("fx = %+v", fx)
	}
	if len(m.completed) != 1 {
		t.Fatal("the row went before the flight ended")
	}
	fx.start = time.Now().Add(-fx.flight())
	m = send(t, m, fxTickMsg{fx.gen})
	if len(m.completed) != 0 {
		t.Error("the row stayed after the flight")
	}

	m = onRow(t, 1)
	m.animations = true
	m = send(t, m, key("x"), key("j"), key("ctrl+z"))
	from, _ := m.navCell(func(n navItem) bool { return n.kind == vkCompleted })
	if fx := m.fx; fx == nil || fx.label != "○ alpha" || fx.from != from || m.nav[fx.glow].projectID != "p1" {
		t.Errorf("undo fx = %+v", m.fx)
	}
}

// The pieces of a flight (the label and its trail) that go into their lines give the same
// cells as a compositor over the whole screen.
func TestPutLayersMatchesCompositor(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {250, 70}} {
		m := flightModel(t, size[0], size[1]) // with the struck row of the task
		checkFlightCells(t, m)
	}
	checkFlightCells(t, reopenModel(t))
}

// reopenModel runs the flight of a task of the Completed view back to its project.
func reopenModel(t *testing.T) Model {
	t.Helper()
	m := send(t, testModel(t), click(5, 14)) // Completed
	m.animations = true
	m = send(t, m, completedMsg{tasks: []todoist.Task{{ID: "c1", ProjectID: "p1", Content: "old", CompletedAt: "2026-09-20T10:00:00Z"}}})
	m.focus, m.rowCur = paneTasks, len(m.rows)-1
	m = send(t, m, key("x"))
	if m.fx == nil || !m.fx.reopen {
		t.Fatalf("fx = %+v", m.fx)
	}
	return m
}

// checkFlightCells compares the frames of the flight of m at 40 points with the frames of
// a compositor. Some of the points must have a trail.
func checkFlightCells(t *testing.T, m Model) {
	t.Helper()
	screen, trails := m.render(), 0
	for i := range 40 {
		m.fx.start = time.Now().Add(-time.Duration(i) * m.fx.flight() / 40)
		ls := m.fxLayers()
		if len(ls) > 1 {
			trails++
		}
		got, ok := putLayers(screen, ls)
		if !ok {
			t.Fatalf("%dx%d frame %d: putLayers gave up", m.width, m.height, i)
		}
		want := lipgloss.NewCompositor(append([]*lipgloss.Layer{lipgloss.NewLayer(screen)}, ls...)...).Render()
		g, w := cellsOf(m, got), cellsOf(m, want)
		for y := range m.height {
			for x := range m.width {
				if gc, wc := g.CellAt(x, y), w.CellAt(x, y); !gc.Equal(wc) {
					t.Fatalf("%dx%d frame %d: cell %d,%d is %+v, the compositor gives %+v", m.width, m.height, i, x, y, gc, wc)
				}
			}
		}
	}
	if trails < 5 {
		t.Errorf("%dx%d: only %d frames with a trail", m.width, m.height, trails)
	}
}

// The frame of View has the label and its trail, and after the flight neither is left.
func TestFlightTrail(t *testing.T) {
	m := flightModel(t, 120, 40)
	fx := m.fx
	fx.start = time.Now().Add(-fx.flight() / 2) // fast: the trail is long
	trail := fx.trail(time.Since(fx.start), m.width)
	if len(trail) < 2 {
		t.Fatalf("trail = %+v", trail)
	}
	// The view comes a moment later, so count the trail cells, not their places.
	v, plain := cellsOf(m, m.view().Content), cellsOf(m, m.render())
	n := 0
	for y := range m.height {
		for x := range m.width {
			if g := v.CellAt(x, y).Content; (g == "•" || g == "·") && plain.CellAt(x, y).Content != g {
				n++
			}
		}
	}
	if n < 2 {
		t.Errorf("%d trail cells in the view", n)
	}
	fx.start = time.Now().Add(-fx.flight() - time.Millisecond) // the flight ended
	m = send(t, m, fxTickMsg{fx.gen})
	if m.fxLayers() != nil {
		t.Fatalf("fx = %+v", m.fx)
	}
	if got, want := m.view().Content, m.render(); got != want {
		t.Error("the frame after the flight is not the plain screen")
	}

	// In the glow after the flight, before the next tick, nothing of the flight is left.
	m = onRow(t, 1)
	m.animations = true
	m = send(t, m, key("x"))
	m.fx.start = time.Now().Add(-m.fx.flight() - time.Millisecond)
	if m.fx.glow < 0 || m.fxLayers() != nil {
		t.Fatalf("glow = %d, %d layers", m.fx.glow, len(m.fxLayers()))
	}
	if got, want := m.view().Content, m.render(); got != want {
		t.Error("a frame in the glow is not the plain screen")
	}
}

// cellsOf is the screen s as cells.
func cellsOf(m Model, s string) uv.ScreenBuffer {
	b := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(s).Draw(b, b.Bounds())
	return b
}

// A long way flies longer, up to fxFlyMax, and the label moves at most a few rows in a
// frame of the renderer.
func TestFlightTime(t *testing.T) {
	short := &taskFx{from: [2]int{30, 10}, to: [2]int{2, 12}}
	mid := &taskFx{from: [2]int{31, 9}, to: [2]int{2, 36}}
	long := &taskFx{from: [2]int{31, 9}, to: [2]int{2, 66}}
	if short.flight() != fxFlight || mid.flight() <= fxFlight || long.flight() <= mid.flight() || long.flight() > fxFlyMax {
		t.Errorf("flight times %v %v %v", short.flight(), mid.flight(), long.flight())
	}
	for _, fx := range []*taskFx{short, mid, long} {
		fx.label, fx.mark = "✓ x", "✓"
		px, py, _, _ := fx.at(0, 300)
		for d := frameTime; ; d += frameTime {
			x, y, _, ok := fx.at(d, 300)
			if !ok {
				break
			}
			if max(x-px, px-x) > 3 || max(y-py, py-y) > 3 {
				t.Errorf("%v to %v: a jump from %d,%d to %d,%d", fx.from, fx.to, px, py, x, y)
			}
			px, py = x, y
		}
		if x, y := fx.point(1); math.Round(x) != float64(fx.to[0]) || math.Round(y) != float64(fx.to[1]) {
			t.Errorf("the way ends at %v,%v, not %v", x, y, fx.to)
		}
	}
}

// A label that cuts a wide character gives up, and the compositor draws it.
func TestPutLabelWide(t *testing.T) {
	if _, ok := putLabel("ab\n世界xy", "Z", 1, 1); ok {
		t.Error("the label cut a wide character")
	}
	if _, ok := putLabel("ab\n世界xy", "Z", 2, 1); ok {
		t.Error("the label cut a wide character")
	}
	if s, ok := putLabel("ab\n世界xy", "Z", 4, 1); !ok || ansi.Strip(s) != "ab\n世界Zy" {
		t.Errorf("got %q, %v", s, ok)
	}
}
