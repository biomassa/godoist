package tui

import (
	"math"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A completed task flies to "✓ Completed" in the sidebar. Its name flies on an arc with a
// short dim trail, and the sidebar item lights up when it arrives. The row of the task
// stays, dimmed and struck through, until the flight ends or the next key. A recurring
// task does not go to Completed: its row blinks three times in place. A reopened task
// flies the other way: from Completed (the row in the Completed view, or the sidebar item
// for ctrl+z) to its project. The config option "animations = false" turns this off.

const (
	fxFlight = 700 * time.Millisecond // the flight of the label on a short way
	fxFlyMax = time.Second            // the flight on a long way, see flight
	fxGlow   = 200 * time.Millisecond // the light of the Completed item after the flight
	fxBlink  = 75 * time.Millisecond  // one half of a blink of a recurring task
	fxBlinks = 3                      // the number of blinks
	fxFrame  = frameTime / 2          // the time between two frames, see fxTick
	fxLabelW = 20                     // the largest width of the flying label
)

// taskFx is a running completion animation.
type taskFx struct {
	gen      int
	start    time.Time
	label    string // "✓ name", "○ name", or "✓ 3 tasks", or "" for no flight
	mark     string // the first glyph of the label: only it flies at the end
	from, to [2]int // the screen cells where the flight starts and ends
	glow     int    // the sidebar item that lights up at the end, or -1
	ghosts   []string
	reopen   bool // the ghosts are rows of the Completed view
	blinks   []string
}

// fxTickMsg asks for the next frame of animation gen.
type fxTickMsg struct{ gen int }

// fxTick waits one frame. The renderer writes the last frame on its own clock. With two
// clocks at about the same rate, some renderer frames show the same place twice and others
// skip one, so the animation makes two frames per renderer frame.
func fxTick(gen int) tea.Cmd {
	return tea.Tick(fxFrame, func(time.Time) tea.Msg { return fxTickMsg{gen} })
}

// startFx starts the animation for completed tasks: once are one-time tasks, which fly to
// Completed, and recurring are recurring tasks, which blink. With animations off, the
// rows of the one-time tasks go at once.
func (m *Model) startFx(once, recurring []string, label string) tea.Cmd {
	m.endFx()
	if !m.animations {
		for _, id := range once {
			m.removeTask(id)
		}
		return nil
	}
	fx := m.newFx()
	fx.ghosts, fx.blinks = once, recurring
	if len(once) > 0 {
		fx.setLabel("✓", label)
		fx.from = m.cursorCell()
		fx.to, fx.glow = m.navCell(func(n navItem) bool { return n.kind == vkCompleted })
	}
	return fxTick(fx.gen)
}

// startReopenFx starts the flight of a reopened task to its project. A task of the
// Completed view flies from its row, which stays until the flight ends. A task of ctrl+z
// (row is false) flies from the Completed item.
func (m *Model) startReopenFx(id, projectID, label string, row bool) tea.Cmd {
	m.endFx()
	if !m.animations {
		if row {
			m.completed = removeByID(m.completed, id)
			m.buildRows(false)
		}
		return nil
	}
	fx := m.newFx()
	fx.setLabel("○", label)
	if row {
		fx.ghosts, fx.reopen = []string{id}, true
		fx.from = m.cursorCell()
	} else {
		fx.from, _ = m.navCell(func(n navItem) bool { return n.kind == vkCompleted })
	}
	fx.to, fx.glow = m.navCell(func(n navItem) bool { return n.kind == vkProject && n.projectID == projectID })
	return fxTick(fx.gen)
}

// newFx makes a new animation that starts now.
func (m *Model) newFx() *taskFx {
	m.fxGen++
	m.fx = &taskFx{gen: m.fxGen, start: time.Now(), glow: -1}
	return m.fx
}

// setLabel sets the flying text: the mark and the name, cut to fxLabelW cells.
func (fx *taskFx) setLabel(mark, name string) {
	fx.mark = mark
	fx.label = mark + " " + trunc(plain(name), fxLabelW-2)
}

// cursorCell is the screen cell of the start of the cursor row of the task list.
func (m Model) cursorCell() [2]int {
	l := m.layout()
	return [2]int{l.mid.x + 3, l.mid.y + 1 + max(0, min(m.rowCur-m.rowOff, m.paneHeight()-1))}
}

// navCell returns the screen cell of the glyph of the last sidebar item that is, and its
// index. An item that is scrolled away gives the top or the bottom row of the sidebar in
// its direction, and the index -1: it does not light up.
func (m Model) navCell(is func(navItem) bool) (cell [2]int, index int) {
	l := m.layout()
	top, bottom := l.nav.y+1, l.nav.y+l.nav.h-2
	index = -1
	for i, n := range m.nav {
		if n.header == "" && is(n) {
			index = i
		}
	}
	switch k := index - m.navOff; {
	case index < 0 || k >= m.paneHeight():
		return [2]int{l.nav.x + 2, bottom}, -1
	case k < 0:
		return [2]int{l.nav.x + 2, top}, -1
	default:
		return [2]int{l.nav.x + 2, top + k}, index
	}
}

// fxEnd is the time the animation takes.
func (fx *taskFx) fxEnd() time.Duration {
	var d time.Duration
	if fx.label != "" {
		d = fx.flight()
		if fx.glow >= 0 {
			d += fxGlow
		}
	}
	if len(fx.blinks) > 0 {
		d = max(d, 2*fxBlinks*fxBlink)
	}
	return d
}

// fxFrameMsg draws the next frame. The rows of the one-time tasks go when the flight ends.
func (m Model) fxFrameMsg(msg fxTickMsg) (tea.Model, tea.Cmd) {
	fx := m.fx
	if fx == nil || msg.gen != fx.gen {
		return m, nil
	}
	t := time.Since(fx.start)
	if t >= fx.flight() {
		m.dropGhosts()
	}
	if t >= fx.fxEnd() {
		m.fx = nil
		return m, nil
	}
	return m, fxTick(fx.gen)
}

// dropGhosts removes the rows that stay during the flight.
func (m *Model) dropGhosts() {
	if m.fx == nil || len(m.fx.ghosts) == 0 {
		return
	}
	ids := m.fx.ghosts
	m.fx.ghosts = nil
	for _, id := range ids {
		if m.fx.reopen {
			m.completed = removeByID(m.completed, id)
			m.buildRows(false)
		} else {
			m.removeTask(id)
		}
	}
}

// endFx stops the animation at once.
func (m *Model) endFx() {
	m.dropGhosts()
	m.fx = nil
}

// fxRow changes a task list row while the animation runs: a task that flies is dimmed
// and struck through, and a recurring task blinks.
func (m Model) fxRow(id, line string, w int) string {
	fx := m.fx
	if fx == nil {
		return line
	}
	for _, g := range fx.ghosts {
		if g == id {
			return st(hexDim).Strikethrough(true).Render(ansi.Strip(line))
		}
	}
	for _, b := range fx.blinks {
		if b == id && int(time.Since(fx.start)/fxBlink)%2 == 0 {
			return strings.Repeat(" ", w)
		}
	}
	return line
}

// fxGlowing reports whether sidebar item i lights up now.
func (m Model) fxGlowing(i int) bool {
	fx := m.fx
	if fx == nil || fx.glow < 0 || fx.glow != i {
		return false
	}
	t := time.Since(fx.start)
	return t >= fx.flight() && t < fx.flight()+fxGlow
}

// fxLayers are the flying label at its place now and its trail, or nil. The label goes on
// an arc above the line from the start to the end, slow at both ends. In the last quarter,
// only the mark flies.
func (m Model) fxLayers() []*lipgloss.Layer {
	fx := m.fx
	if fx == nil || fx.label == "" {
		return nil
	}
	t := time.Since(fx.start)
	x, y, text, ok := fx.at(t, m.width)
	if !ok {
		return nil
	}
	var ls []*lipgloss.Layer
	for _, c := range fx.trail(t, m.width) {
		ls = append(ls, lipgloss.NewLayer(st(c.hex).Render(c.glyph)).X(c.x).Y(c.y).Z(3))
	}
	return append(ls, lipgloss.NewLayer(st(fg(hexAccent)).Bold(true).Render(text)).X(x).Y(y).Z(3))
}

// flight is the time of the flight: fxFlight for a short way, up to fxFlyMax for a way
// across a tall screen, so a long way does not jump many rows per frame.
func (fx *taskFx) flight() time.Duration {
	d := math.Hypot(float64(fx.to[0]-fx.from[0]), 2*float64(fx.to[1]-fx.from[1])) // a row is about two columns high
	k := min(1, max(0, (d-30)/90))
	return fxFlight + time.Duration(k*float64(fxFlyMax-fxFlight))
}

// ease is the share of the way at share p of the time. The speed grows in the first
// quarter, stays, and falls in the last quarter: the top speed is 4/3 of the mean.
func ease(p float64) float64 {
	const a, v = 0.25, 1 / (1 - 0.25)
	switch {
	case p < a:
		return v * p * p / (2 * a)
	case p > 1-a:
		return 1 - v*(1-p)*(1-p)/(2*a)
	}
	return v * (p - a/2)
}

// point is the place at share s of the length of the arc. A step of the curve parameter
// is longer at one end of the arc, so the parameter comes from the measured length.
func (fx *taskFx) point(s float64) (x, y float64) {
	x0, y0 := float64(fx.from[0]), float64(fx.from[1])
	x1, y1 := float64(fx.to[0]), float64(fx.to[1])
	cx, cy := (x0+x1)/2, math.Max(0, math.Min(y0, y1)-6) // the top of the arc
	at := func(u float64) (float64, float64) {
		return (1-u)*(1-u)*x0 + 2*(1-u)*u*cx + u*u*x1, (1-u)*(1-u)*y0 + 2*(1-u)*u*cy + u*u*y1
	}
	const n = 32
	var lens [n + 1]float64
	px, py := x0, y0
	for i := 1; i <= n; i++ {
		qx, qy := at(float64(i) / n)
		lens[i] = lens[i-1] + math.Hypot(qx-px, 2*(qy-py))
		px, py = qx, qy
	}
	want := s * lens[n]
	i := 0
	for i < n-1 && lens[i+1] < want {
		i++
	}
	k := 0.0
	if d := lens[i+1] - lens[i]; d > 0 {
		k = min(1, max(0, (want-lens[i])/d))
	}
	return at((float64(i) + k) / n)
}

// at is the cell and the text of the flying label at time t of the flight, on a screen
// of width w. ok is false after the flight.
func (fx *taskFx) at(t time.Duration, w int) (x, y int, text string, ok bool) {
	p := float64(t) / float64(fx.flight())
	if p >= 1 {
		return 0, 0, "", false
	}
	s := ease(p)
	px, py := fx.point(s)
	text = fx.label
	if s > 0.75 {
		text = fx.mark
	}
	x = max(0, min(int(math.Round(px)), w-lipgloss.Width(text)))
	return x, max(0, int(math.Round(py))), text, true
}

// trailCell is a dim cell behind the flying label.
type trailCell struct {
	x, y       int
	glyph, hex string
}

// trail is the cells where the label was half a frame to two frames before t: long when the
// label is fast, and none when it is slow. The renderer shows a frame every frameTime, so
// the trail fills the jump between two frames. Cells under the label are left out.
func (fx *taskFx) trail(t time.Duration, w int) []trailCell {
	x, y, text, _ := fx.at(t, w)
	lw := lipgloss.Width(text)
	var cells []trailCell
	for k := 1; k <= 4; k++ {
		x1, y1, _, ok := fx.at(t-time.Duration(k)*frameTime/2, w)
		if t < time.Duration(k)*frameTime/2 || !ok {
			break
		}
		if y1 == y && x1 >= x && x1 < x+lw || slices.ContainsFunc(cells, func(c trailCell) bool { return c.x == x1 && c.y == y1 }) {
			continue
		}
		c := trailCell{x1, y1, "•", hexMuted}
		if k > 2 {
			c.glyph, c.hex = "·", hexDim
		}
		cells = append(cells, c)
	}
	return cells
}

// putLayers draws one-line layers with putLabel, in order. ok is false if one of them cuts
// a wide character.
func putLayers(screen string, ls []*lipgloss.Layer) (string, bool) {
	for _, l := range ls {
		var ok bool
		if screen, ok = putLabel(screen, l.GetContent(), l.GetX(), l.GetY()); !ok {
			return screen, false
		}
	}
	return screen, true
}

// putLabel draws the one-line label at cell x, y of screen. ok is false if the edges of
// the label cut a wide character: then the caller uses a compositor.
func putLabel(screen, label string, x, y int) (string, bool) {
	a := 0 // the start of line y
	for range y {
		i := strings.IndexByte(screen[a:], '\n')
		if i < 0 {
			return screen, true // no line y
		}
		a += i + 1
	}
	b := len(screen)
	if i := strings.IndexByte(screen[a:], '\n'); i >= 0 {
		b = a + i
	}
	line := screen[a:b]
	w, lw := ansi.StringWidth(label), ansi.StringWidth(line)
	if x+w > lw {
		return screen, false
	}
	left := ansi.Truncate(line, x, "")
	right := ansi.TruncateLeft(line, x+w, "") // keeps the styles of the cut part
	if ansi.StringWidth(left) != x || ansi.StringWidth(right) != lw-x-w {
		return screen, false
	}
	return screen[:a] + left + ansi.ResetStyle + label + right + screen[b:], true
}
