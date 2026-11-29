package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/biomassa/godoist/internal/todoist"
	"github.com/biomassa/godoist/internal/version"
)

const wideWidth = 110

// wide reports whether the terminal has space for the details pane.
func (m Model) wide() bool { return m.width >= wideWidth }

// navWidth is the width of the sidebar, borders included.
func (m Model) navWidth() int {
	if m.width < 80 {
		return 22
	}
	return 28
}

// paneHeight is the inner (content) height of each pane.
func (m Model) paneHeight() int { return max(1, m.height-2-2) } // two bottom lines, two borders

// fixScroll keeps the cursors of the sidebar and the task list on the screen.
func (m *Model) fixScroll() {
	h := m.paneHeight()
	scroll := func(cur, off, n int) int {
		if cur < off {
			off = cur
		}
		if cur >= off+h {
			off = cur - h + 1
		}
		return max(0, min(off, n-h))
	}
	// A note title and its preview line scroll into view together.
	cur := m.rowCur
	if cur+1 < len(m.rows) && m.rows[cur+1].preview != "" && cur+1 >= m.rowOff+h {
		m.rowOff = cur + 2 - h
	}
	m.rowOff = scroll(cur, m.rowOff, len(m.rows))
	m.navOff = scroll(m.navCur, m.navOff, len(m.nav))
	m.clampDetail()
}

// View renders the full screen. While wheel events are held (see holdsWheel), it gives
// the last frame again.
func (m Model) View() tea.View {
	fc := m.fc
	if fc != nil && fc.held {
		return fc.last
	}
	v := m.view()
	if fc != nil {
		fc.last, fc.built = v, time.Now()
	}
	return v
}

// view builds a frame.
func (m Model) view() tea.View {
	m.fc.frame()
	screen := m.render()
	if m.width > 0 {
		screen = m.overlays(screen)
	}
	if strings.Contains(screen, keyOpen) || strings.Contains(screen, keyClose) {
		// A key mark that no withKeys drew: the terminal must not get it, because these
		// control characters switch the character set of some terminals.
		screen = plainKeys(screen)
	}
	v := tea.NewView(screen)
	v.MouseMode = tea.MouseModeCellMotion // clicks, wheel, and motion while a button is down
	v.AltScreen = true
	v.WindowTitle = "godoist"
	if themeBg != "" { // a palette theme sets the terminal background while godoist runs
		v.BackgroundColor = c(themeBg)
	}
	v.ReportFocus = true // a FocusMsg triggers a sync
	return v
}

func (m Model) render() string {
	if m.width == 0 {
		return ""
	}
	h := m.paneHeight()
	l := m.layout()
	navW, midW, detW := l.nav.w, l.mid.w, l.detail.w

	borderFor := func(p pane) string {
		if m.focus == p && m.inputMode == inputNone {
			if cur := m.currentNav(); cur != nil {
				return fg(cur.color)
			}
			return hexAccent
		}
		return hexBorder
	}

	nav := boxLines(st(hexMuted).Bold(true).Render("godoist"), m.navLines(navW-2, h), navW, borderFor(paneNav))

	detailTitle := st(hexMuted).Bold(true).Render("Details")
	if m.notesMode() {
		detailTitle = st(hexMuted).Bold(true).Render("Reader")
	}
	// On narrow terminals the editor and the details replace the task list.
	var mid []string
	switch {
	case m.showHelp:
		// The help spans the task list and the details pane.
		helpW := midW + detW
		return joinPanes(nav,
			boxLines(st(hexText).Bold(true).Render("Help")+withKeys(" · godoist "+version.String()+keyed(" · {j/k} scroll · {esc} close"), st(hexMuted)), padLines(m.helpWindow(helpW-2, h), helpW-2, h), helpW, hexAccent)) +
			"\n" + m.bottomBar()
	case m.note != nil && !m.wide():
		mid = boxLines(m.noteTitle(), m.noteLines(midW-2, h), midW, fg(hexAccent))
	case m.pick != nil && !m.wide():
		mid = strings.Split(m.pickerBox(midW, h), "\n")
	case m.detailOpen && !m.wide():
		mid = boxLines(detailTitle, m.detailLines(midW-2, h), midW, borderFor(paneDetail))
	default:
		mid = boxLines(m.taskTitle(), m.taskLines(midW-2, h), midW, borderFor(paneTasks))
	}

	panes := [][]string{nav, mid}
	switch {
	case detW > 0 && m.note != nil:
		panes = append(panes, boxLines(m.noteTitle(), m.noteLines(detW-2, h), detW, fg(hexAccent)))
	case detW > 0 && m.pick != nil:
		panes = append(panes, strings.Split(m.pickerBox(detW, h), "\n"))
	case detW > 0:
		panes = append(panes, boxLines(detailTitle, m.detailLines(detW-2, h), detW, borderFor(paneDetail)))
	}
	return joinPanes(panes...) + "\n" + m.bottomBar()
}

// joinPanes puts the panes side by side. All panes have the same number of lines, and the
// lines of a pane have the same width, so the join does not measure them again.
func joinPanes(panes ...[]string) string {
	var sb strings.Builder
	for i := range panes[0] {
		if i > 0 {
			sb.WriteByte('\n')
		}
		for _, p := range panes {
			if i < len(p) {
				sb.WriteString(p[i])
			}
		}
	}
	return sb.String()
}

// cutStatus cuts the drawn status to w cells. If the status has an end to keep
// (statusKeep), the text before it gets shorter, and the end stays.
func (m Model) cutStatus(status string, w int) string {
	if lipgloss.Width(status) <= w || m.statusErr || m.statusKeep == "" || !strings.HasSuffix(m.status, m.statusKeep) {
		return trunc(status, w)
	}
	mark := st(hexToday).Render("✓ ")
	keep := withKeys(m.statusKeep, st(hexText))
	room := w - lipgloss.Width(mark) - lipgloss.Width(keep)
	if room < 1 {
		return trunc(status, w)
	}
	head := withKeys(strings.TrimSuffix(m.status, m.statusKeep), st(hexText))
	return mark + trunc(head, room) + keep
}

// ---- helpers ----

func st(hex string) lipgloss.Style { return lipgloss.NewStyle().Foreground(c(hex)) }

// wrapHint wraps a hint to lines at most w cells wide, each with a one-space indent.
// It breaks lines only between items (at " · "), so that an item such as "1–5 picks"
// stays on one line. An item that is wider than a line wraps at spaces.
func wrapHint(text, hex string, w int) []string {
	const sep = " · "
	var lines []string
	cur := ""
	for _, item := range strings.Split(text, sep) {
		switch {
		case cur == "":
			cur = item
		case lipgloss.Width(cur+sep+item) <= w-1:
			cur += sep + item
		default:
			lines = append(lines, cur)
			cur = item
		}
	}
	lines = append(lines, cur)
	var out []string
	for _, l := range lines {
		for _, part := range strings.Split(lipgloss.NewStyle().Width(max(1, w-1)).Render(withKeys(l, st(hex))), "\n") {
			out = append(out, " "+part)
		}
	}
	return out
}

// trunc cuts s to w cells and adds an ellipsis.
func trunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

// pad makes a styled string exactly w cells wide. It truncates or fills with the fill style.
func pad(s string, w int, fill lipgloss.Style) string {
	if lipgloss.Width(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if n := w - lipgloss.Width(s); n > 0 {
		s += fill.Render(strings.Repeat(" ", n))
	}
	return s
}

// padLines returns exactly h lines, each w cells wide.
func padLines(lines []string, w, h int) []string {
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = pad(lines[i], w, lipgloss.NewStyle())
		} else {
			out[i] = strings.Repeat(" ", w)
		}
	}
	return out
}

// box draws a rounded border with the title embedded in the top edge.
func box(title string, lines []string, w int, borderHex string) string {
	return strings.Join(boxLines(title, lines, w, borderHex), "\n")
}

// boxLines is box as lines.
func boxLines(title string, lines []string, w int, borderHex string) []string {
	b := st(borderHex)
	inner := w - 2
	out := make([]string, 0, len(lines)+2)
	if title == "" {
		out = append(out, b.Render("╭"+strings.Repeat("─", inner)+"╮"))
	} else {
		title = trunc(title, max(0, inner-4))
		fill := max(0, inner-3-lipgloss.Width(title))
		out = append(out, b.Render("╭─ ")+title+b.Render(" "+strings.Repeat("─", fill)+"╮"))
	}
	side := b.Render("│")
	for _, l := range lines {
		out = append(out, side+l+side)
	}
	return append(out, b.Render("╰"+strings.Repeat("─", inner)+"╯"))
}

var mdLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// plain strips markdown links and bold markers for single-line display.
func plain(s string) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "**", "")
	return strings.ReplaceAll(s, "\n", " ")
}

// ---- sidebar ----

// navLines renders the sidebar. The selected project gets a tint of its own color.
func (m Model) navLines(w, h int) []string {
	lines := make([]string, 0, h)
	for i := m.navOff; i < len(m.nav) && len(lines) < h; i++ {
		n := m.nav[i]
		k := navLine{n: n, w: w, cur: i == m.navCur, focus: m.focus == paneNav, glow: m.fxGlowing(i), theme: themeGen}
		lines = append(lines, m.fc.navRow(k))
	}
	return m.fc.padLines(lines, w, h)
}

// navRow renders a sidebar row. The selected item gets a tint of its own color. The
// sidebar cache keeps its result: a new input must also go into navLine.
func navRow(k navLine) string {
	n, w := k.n, k.w
	if n.header != "" {
		if strings.TrimSpace(n.header) == "" {
			return strings.Repeat(" ", w)
		}
		return pad(" "+st(hexMuted).Bold(true).Render(n.header), w, lipgloss.NewStyle())
	}
	base := lipgloss.NewStyle()
	nameHex := hexText
	if n.kind == vkLabelHint {
		nameHex = hexDim
	}
	if k.cur {
		if k.focus {
			base = base.Background(c(tint(n.color)))
		} else {
			base = base.Background(c(hexSelBgDim))
		}
		nameHex = fg(n.color)
	}
	if k.glow { // a completed or reopened task arrived
		base = base.Background(c(mix(hexAccent, baseBg, 0.4)))
		nameHex = hexText
	}
	count := ""
	if n.count > 0 {
		ch := n.countHex
		if ch == "" {
			ch = hexMuted
		}
		count = base.Foreground(c(ch)).Render(n.countText()) + base.Render(" ")
	}
	left := base.Render(" ") + base.Foreground(c(hexMuted)).Render(n.tree) +
		base.Foreground(c(fg(n.color))).Render(n.glyph) + base.Render(" ")
	name := base.Foreground(c(nameHex)).Render(navName(n, w))
	if n.inTree && n.hasKids {
		name += base.Foreground(c(hexMuted)).Render(" " + strings.TrimSpace(collapseMark(n.collapsed)))
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(name) - lipgloss.Width(count)
	return left + name + base.Render(strings.Repeat(" ", max(0, gap))) + count
}

// countText is the count of a sidebar row: "41", or "3/41" for Upcoming.
func (n navItem) countText() string {
	if n.kind == vkUpcoming {
		return fmt.Sprintf("%d/%d", n.countPre, n.count)
	}
	return fmt.Sprint(n.count)
}

// navLeftWidth is the width of a sidebar row before the name: a space, the tree lines,
// the glyph, and a space.
func navLeftWidth(n navItem) int {
	return 1 + lipgloss.Width(n.tree) + lipgloss.Width(n.glyph) + 1
}

// navName is the name of a sidebar row, cut to the space that is free in a pane of width w.
// The space for the count and, in My Projects, for the ▾/▸ marker stays free.
func navName(n navItem, w int) string {
	nameW := w - navLeftWidth(n) - 1
	if n.count > 0 {
		nameW -= lipgloss.Width(n.countText()) + 1
	}
	if n.inTree && n.hasKids {
		nameW -= 2
	}
	return trunc(n.name, nameW)
}

// navMarkCol is the column of the ▾/▸ marker in a sidebar row of width w, or -1 if the
// row has no marker.
func navMarkCol(n navItem, w int) int {
	if !n.inTree || !n.hasKids {
		return -1
	}
	return navLeftWidth(n) + lipgloss.Width(navName(n, w)) + 1
}

// ---- task list ----

// taskTitle is the title of the task list pane: the view name and the item count.
func (m Model) taskTitle() string {
	cur := m.currentNav()
	if cur == nil {
		return ""
	}
	n := 0
	for _, r := range m.rows {
		if r.task != nil && r.preview == "" && !r.doneSub { // completed sub-tasks do not count
			n++
		}
	}
	t := st(fg(cur.color)).Bold(true).Render(cur.glyph+" "+cur.name) + st(hexMuted).Render(fmt.Sprintf(" %d", n)) +
		m.selectionTitle()
	if m.notesMode() {
		t += st(hexMuted).Render(" · notebook")
	}
	if m.find != "" {
		t += st(hexTomorrow).Render("  / " + m.find)
	}
	return t
}

// taskLines renders the visible rows of the task list.
func (m Model) taskLines(w, h int) []string {
	if !m.loaded {
		msg := "Loading…"
		if m.statusErr {
			msg = keyed("Could not load tasks — press {r} to retry")
		}
		return padLines([]string{"", "  " + withKeys(msg, st(hexMuted))}, w, h)
	}
	cur := m.currentNav()
	// Views that group tasks by project have project headers, so rows need no project badge.
	crossProject := cur != nil && cur.kind != vkProject && cur.kind != vkAll && cur.kind != vkLabel && cur.kind != vkCompleted
	notes := m.notesMode()
	now := time.Now()

	minute := now.Unix() / 60
	lines := make([]string, 0, h)
	for i := m.rowOff; i < len(m.rows) && len(lines) < h; i++ {
		r := m.rows[i]
		base := lipgloss.NewStyle()
		look := 0
		// A preview line shares the highlight of the note above it.
		if i == m.rowCur || (r.preview != "" && i-1 == m.rowCur) {
			if m.focus == paneTasks {
				base = base.Background(c(hexSelBg))
				look = 1
			} else {
				base = base.Background(c(hexSelBgDim))
				look = 2
			}
		}
		// key is the cache key of a row that is not a task: the row has all that it shows.
		key := rowKey{r: r, w: w, look: look, notes: notes, theme: themeGen}
		switch {
		case r.spacer:
			lines = append(lines, "")
		case r.task == nil:
			lines = append(lines, m.fc.row(key, func() string { return headerLine(r, w, base) }))
		case r.preview != "":
			key.r.task = nil
			lines = append(lines, m.fc.row(key, func() string { return previewLine(r, w, base, notes) }))
		case notes:
			lines = append(lines, m.selectedLook(m.noteLine(r, w, base, i == m.rowCur), r, i, w))
		default:
			key.r.task, key.task, key.cross, key.minute = nil, m.taskText(r, crossProject), crossProject, minute
			line := m.fc.row(key, func() string { return m.taskLine(r, w, base, crossProject, now) })
			lines = append(lines, m.fxRow(r.task.ID, m.selectedLook(line, r, i, w), w))
		}
	}
	if len(m.rows) == 0 || (len(lines) == 0 && h > 1) {
		msg := keyed("Nothing here · {a} to add a task")
		switch {
		case m.notesMode():
			msg = keyed("No notes · {a} to add a note")
		case cur != nil && cur.kind == vkLabelHint:
			msg = keyed("No labels yet · {A} in the sidebar adds one")
		case cur != nil && cur.kind == vkCompleted && m.completedLoading:
			msg = "Loading completed tasks…"
		case cur != nil && cur.kind == vkCompleted:
			msg = fmt.Sprintf("No tasks completed in the last %d days", completedDays)
		}
		if m.find != "" {
			msg = keyed("No matches · {esc} to clear")
		}
		lines = append(lines, "", "  "+withKeys(msg, st(hexMuted)))
	}
	return m.fc.padLines(lines, w, h)
}

// previewLine is the preview line under a note, or under a task in notebook view. The row
// cache keeps its result: a new input must also go into rowKey.
func previewLine(r row, w int, base lipgloss.Style, notes bool) string {
	indent := "    " + strings.Repeat("  ", r.depth)
	if notes { // under a note: its tree lines
		indent = "   " + r.tree + " "
	}
	text := hexMuted
	if r.doneSub { // under a completed note
		text = hexDim
	}
	return pad(base.Foreground(c(hexBorder)).Render(indent)+base.Foreground(c(text)).Render(trunc(r.preview, w-lipgloss.Width(indent)-1)), w, base)
}

// taskText is the text of the task fields that taskLine shows, for the key of the row
// cache. Some changes edit a task in place, so the pointer of the task is not a key.
func (m Model) taskText(r row, crossProject bool) string {
	t := r.task
	var b strings.Builder
	b.Grow(len(t.Content) + 64)
	b.WriteString(t.Content)
	b.WriteByte(0)
	b.WriteString(strconv.Itoa(t.Priority))
	for _, l := range t.Labels {
		b.WriteByte(0)
		b.WriteString(l)
	}
	b.WriteByte(1)
	if strings.TrimSpace(t.Description) != "" {
		b.WriteByte('d')
	}
	if m.pendingIDs[t.ID] {
		b.WriteByte('p')
	}
	b.WriteString(strconv.Itoa(len(m.snap.Comments[t.ID])))
	b.WriteByte(0)
	if d := t.Due; d != nil {
		b.WriteString(d.Date)
		if d.IsRecurring {
			b.WriteByte('r')
		}
		if d.Timezone != nil {
			b.WriteString(*d.Timezone)
		}
	}
	b.WriteByte(0)
	b.WriteString(t.CompletedAt)
	if crossProject && r.depth == 0 {
		if p := m.projects[t.ProjectID]; p != nil {
			b.WriteByte(0)
			b.WriteString(p.Name)
			b.WriteByte(0)
			b.WriteString(p.Color)
			if s := m.sections[t.Section()]; s != nil {
				b.WriteByte(0)
				b.WriteString(s.Name)
			}
		}
	}
	return b.String()
}

// noteLine is a note title in notebook view. It has no checkbox. A sub-note has tree
// lines before its title, and a note with sub-notes has ▾ or ▸ after it.
func (m Model) noteLine(r row, w int, base lipgloss.Style, selected bool) string {
	left, title, mark, right := m.noteParts(r, w, base, selected)
	gap := w - lipgloss.Width(left) - lipgloss.Width(title) - lipgloss.Width(mark) - lipgloss.Width(right)
	return left + title + mark + base.Render(strings.Repeat(" ", max(0, gap))) + right
}

// noteParts returns the parts of a note row: the margin with the cursor mark and the tree
// lines, the title, the ▾/▸ mark with the number of hidden sub-notes, and the labels and
// the comment count at the right.
func (m Model) noteParts(r row, w int, base lipgloss.Style, selected bool) (left, title, mark, right string) {
	cursor := "  "
	if selected {
		cursor = "▸ "
	}
	left = base.Render(" ") + base.Foreground(c(fg(hexAccent))).Render(cursor) + base.Foreground(c(hexBorder)).Render(r.tree)
	var parts []string
	for _, l := range r.task.Labels {
		parts = append(parts, base.Foreground(c(hexTomorrow)).Render("@"+l))
	}
	if n := len(m.snap.Comments[r.task.ID]); n > 0 && firstLine(r.task.Description) != "" {
		parts = append(parts, base.Foreground(c(hexMuted)).Render(fmt.Sprintf("✎%d", n)))
	}
	if len(parts) > 0 {
		right = strings.Join(parts, base.Render("  ")) + base.Render(" ")
		if lipgloss.Width(right) > w/2 { // a long label list: the title keeps half the row
			right = trunc(right, w/2)
		}
	}
	if r.hasKids {
		m := strings.TrimSpace(collapseMark(r.collapsed))
		if n := subCount(r); n != "" {
			m += " " + n
		}
		mark = base.Foreground(c(hexMuted)).Render(" " + m)
	}
	style := base.Foreground(c(hexText)).Bold(true)
	if r.doneSub {
		style = base.Foreground(c(hexMuted)).Strikethrough(true)
	}
	title = titleLine(r.task.Content, w-lipgloss.Width(left)-lipgloss.Width(mark)-lipgloss.Width(right)-1, style)
	return left, title, mark, right
}

// selectedLook draws a selected task row inverted (reverse video). On the cursor row it is
// also bold and has a ▸ in the left margin.
func (m Model) selectedLook(line string, r row, i, w int) string {
	if r.task == nil || !m.isSelected(r.task.ID) {
		return line
	}
	text := []rune(ansi.Strip(line))
	style := lipgloss.NewStyle().Reverse(true)
	if i == m.rowCur {
		style = style.Bold(true)
		if len(text) > 0 {
			text[0] = '▸'
		}
	}
	return pad(style.Render(string(text)), w, style)
}

// collapseMark is the ▾ (expanded) or ▸ (collapsed) marker of an item that can collapse.
func collapseMark(collapsed bool) string {
	if collapsed {
		return "▸ "
	}
	return "▾ "
}

// headerLine renders a section or day header with a count and a rule. The row cache keeps
// its result: a new input must also go into rowKey.
func headerLine(r row, w int, base lipgloss.Style) string {
	mark := ""
	if r.hasKids {
		mark = collapseMark(r.collapsed)
	}
	indent := " "
	if r.inGroup {
		indent = "   "
	}
	name := base.Foreground(c(r.headerHex)).Bold(true).Render(indent + mark + trunc(r.header, w-10))
	count := ""
	if r.count > 0 {
		count = base.Foreground(c(hexMuted)).Render(fmt.Sprintf(" %d", r.count))
	}
	used := lipgloss.Width(name) + lipgloss.Width(count) + 1
	rule := base.Render(" ") + base.Foreground(c(hexBorder)).Render(strings.Repeat("─", max(0, w-used-1)))
	return pad(name+count+rule, w, base)
}

// taskLine renders a task: the priority circle, the content, and the meta items at the right.
// The row cache keeps its result: a new input must also go into taskText or rowKey.
func (m Model) taskLine(r row, w int, base lipgloss.Style, crossProject bool, now time.Time) string {
	t := r.task
	prio := t.UIPriority()
	circle := base.Foreground(c(priorityHex[prio])).Render("○")
	if r.done {
		circle = base.Foreground(c(hexToday)).Render("✓")
	}
	left := base.Render(" "+strings.Repeat("  ", r.depth)) + circle + base.Render(" ")
	if r.hasKids {
		left += base.Foreground(c(hexMuted)).Render(collapseMark(r.collapsed))
	}

	// The meta items are in display order. If the line is too narrow, the item with the
	// lowest keep value goes first.
	type item struct {
		s    string
		keep int
	}
	var meta []item
	if r.done { // a completed task shows only when it was completed
		if r.upName != "" {
			meta = append(meta, item{base.Foreground(c(hexMuted)).Render("↳ " + trunc(plain(r.upName), 20)), 4})
		}
		meta = append(meta, item{base.Foreground(c(hexMuted)).Render(completedLabel(t.CompletedAt, now)), 5})
	} else {
		if n := subCount(r); n != "" {
			meta = append(meta, item{base.Foreground(c(hexMuted)).Render(n), 4})
		}
		dimS := base.Foreground(c(hexMuted))
		for _, l := range t.Labels {
			meta = append(meta, item{base.Foreground(c(hexTomorrow)).Render("@" + l), 1})
		}
		if strings.TrimSpace(t.Description) != "" {
			meta = append(meta, item{dimS.Render("≡"), 2})
		}
		if n := len(m.snap.Comments[t.ID]); n > 0 {
			meta = append(meta, item{dimS.Render(fmt.Sprintf("✎%d", n)), 3})
		}
		if t.Due != nil {
			d := todoist.FormatDue(t.Due, now)
			if t.Due.IsRecurring {
				d += " ↻"
			}
			meta = append(meta, item{base.Foreground(c(dueHex(t.Due, now))).Render(d), 5})
		}
		if crossProject && r.depth == 0 { // sub-tasks are in the project of their root
			if p := m.projects[t.ProjectID]; p != nil {
				name := p.Name
				if s := m.sections[t.Section()]; s != nil {
					name += "/" + s.Name
				}
				meta = append(meta, item{base.Foreground(c(fg(todoist.ColorHex(p.Color)))).Render("# " + trunc(name, 20)), 4})
			}
		}
	}
	var right string
	contentW := 0
	for {
		parts := make([]string, len(meta))
		for i, it := range meta {
			parts[i] = it.s
		}
		right = strings.Join(parts, base.Render("  "))
		if right != "" {
			right += base.Render(" ")
		}
		contentW = w - lipgloss.Width(left) - lipgloss.Width(right) - 1
		if contentW >= min(24, lipgloss.Width(plain(t.Content))) || len(meta) == 0 {
			break
		}
		drop := 0
		for i, it := range meta {
			if it.keep < meta[drop].keep {
				drop = i
			}
		}
		meta = append(meta[:drop], meta[drop+1:]...)
	}
	contentHex := hexText
	if r.done || r.pulled {
		contentHex = hexMuted
	}
	mark := ""
	if m.pendingIDs[t.ID] { // a queued change that only Todoist can finish
		mark = base.Render(" ⏳")
	}
	style := base.Foreground(c(contentHex)).Bold(r.hasKids || r.kids) // a task with sub-tasks is bold
	if r.doneSub {
		style = style.Strikethrough(true)
	}
	content := titleLine(t.Content, contentW-lipgloss.Width(mark), style) + mark
	gap := w - lipgloss.Width(left) - lipgloss.Width(content) - lipgloss.Width(right)
	return left + content + base.Render(strings.Repeat(" ", max(0, gap))) + right
}

// plural is "1 change" or "3 changes".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// dueHex is the color of a due label, as in the Todoist app.
func dueHex(d *todoist.Due, now time.Time) string {
	if todoist.PastDue(d, now) {
		return hexOverdue
	}
	switch todoist.Classify(d, now) {
	case todoist.Overdue:
		return hexOverdue
	case todoist.DueToday:
		return hexToday
	case todoist.DueTomorrow:
		return hexTomorrow
	case todoist.DueThisWeek:
		return hexWeek
	}
	return hexMuted
}

// attachmentLine describes a comment attachment in one line.
func attachmentLine(a *todoist.Attachment) string {
	name := a.FileName
	if name == "" {
		name = a.Title
	}
	link := a.FileURL
	if link == "" {
		link = a.URL
	}
	switch {
	case name != "" && link != "":
		return "📎 " + name + " · " + link
	case name != "":
		return "📎 " + name
	}
	if link == "" {
		return ""
	}
	return "📎 " + link
}

// ---- bottom bar ----

// bottomBar renders the input line, a y/n prompt, or the key legend with the status.
func (m Model) bottomBar() string {
	bar, _ := m.bottomBarLayout()
	return bar
}

// legendHit is the x range of one legend item in the bottom bar, its line, and the key it runs.
type legendHit struct {
	x0, x1 int
	y      int // 0 is the legend line, 1 is the status line
	key    string
}

// legendKey converts a legend label to the key string that runs it. Labels for a
// group of keys, such as "1-4" or "j/k", return "".
func legendKey(label string) string {
	switch label {
	case "^z":
		return "ctrl+z"
	case "^s":
		return "ctrl+s"
	case "^enter":
		return "ctrl+enter"
	case "^e":
		return "ctrl+e"
	case "^b", "^i", "^k", "^t", "^y", "^f", "^r", "^a", "^q":
		return "ctrl+" + label[1:]
	case "enter", "esc", "tab", "space":
		return label
	case "del":
		return "delete"
	}
	if len([]rune(label)) == 1 {
		return label
	}
	return ""
}

// legendKeys returns the legend items for the current mode and focus. "? help" is first.
func (m Model) legendKeys() [][2]string {
	var keys [][2]string
	switch {
	case m.themes != nil:
		keys = [][2]string{{"↑/↓", "preview"}, {"enter", "keep"}, {"esc", "back"}}
	case m.note != nil && m.note.search != nil:
		keys = [][2]string{{"enter", "next"}, {"shift+enter", "previous"}, {"^r", "replace"}, {"^a", "replace all"}, {"tab", "next field"}, {"esc", "close"}}
	case m.note != nil:
		keys = [][2]string{{"esc", "done"}, {"^q", "discard"}, {"^e", "$EDITOR"}, {"^f", "find"}, {"^b", "bold"}, {"^i", "italic"}, {"^k", "link"}, {"^t", "checkbox"}, {"^z", "undo"}, {"^y", "redo"}, {"alt+←/→", "word"}}
	case m.cal != nil:
		keys = [][2]string{{"tab", "text / calendar / time"}, {"enter", "save"}, {"esc", "cancel"}}
	case m.menu != nil:
		keys = [][2]string{{"↑/↓", "select"}, {"enter", "run"}, {"esc", "close"}}
	case isDialog(m.inputMode):
		keys = [][2]string{{"enter", "save"}, {"esc", "cancel"}, {"←/→", "move cursor"}}
	case m.pick != nil && m.pick.kind == pickLabels:
		keys = [][2]string{{"type", "filter"}, {"↑/↓", "select"}, {"space", "check"}, {"enter", "save"}, {"esc", "cancel"}}
	case m.pick != nil && m.pick.kind == pickGoto:
		keys = [][2]string{{"type", "filter"}, {"↑/↓", "select"}, {"enter", "go"}, {"esc", "cancel"}}
	case m.pick != nil:
		keys = [][2]string{{"type", "filter"}, {"↑/↓", "select"}, {"enter", "move"}, {"esc", "cancel"}}
	case m.focus == paneDetail && !m.notesMode() && m.noteChecks() > 0:
		keys = [][2]string{{"tab", "next checkbox"}, {"space", "toggle"}, {"j/k", "select comment"}, {"c", "comment"}, {"e", "edit comment/name"}, {"d", "delete comment"}, {"E", "description"}, {"h", "back"}}
	case m.focus == paneDetail:
		keys = [][2]string{{"j/k", "select comment"}, {"c", "comment"}, {"e", "edit comment/name"}, {"d", "delete comment"}, {"y", "copy"}, {"E", "description"}, {"t", "due"}, {"p", "postpone"}, {"1-4", "priority"}, {"@", "labels"}, {"m", "move"}, {"h", "back"}}
	case m.focus == paneNav && m.inLabels() && m.navLabel() == nil:
		keys = [][2]string{{"A", "new label"}, {"j/k", "move"}}
	case m.focus == paneNav && m.navLabel() != nil:
		keys = [][2]string{{"A", "new label"}, {"e", "rename"}, {"C", "color"}, {"*", "favorite"}, {"[", "up"}, {"]", "down"}, {"del", "delete"}, {"enter", "open"}}
	case m.focus == paneNav && m.navProject() != nil && !m.navProject().InboxProject:
		keys = [][2]string{{"A", "new project"}, {"e", "rename"}, {"C", "color"}, {"*", "favorite"}, {"[", "up"}, {"]", "down"}, {">", "indent"}, {"<", "outdent"}, {"m", "move under"}, {"z", "collapse"}, {"del", "delete/archive"}, {"a", "add task"}, {"v", "notes view"}, {"enter", "open"}}
	case m.focus == paneNav:
		keys = [][2]string{{"j/k", "move"}, {"enter", "open"}, {"A", "new project"}, {"tab", "next pane"}, {"a", "add"}, {"f", "filter"}, {"r", "sync"}, {"q", "quit"}}
	case m.headerSection() != nil:
		keys = [][2]string{{"a", "add task here"}, {"A", "new section"}, {"e", "rename section"}, {"[", "move up"}, {"]", "move down"}, {"z", "collapse"}, {"del", "delete section"}}
	case m.inCompleted(), m.focus == paneTasks && m.onDoneSub():
		keys = [][2]string{{"x", "reopen"}, {"enter", "details"}, {"j/k", "move"}}
	case len(m.selectedTasks()) > 0:
		keys = [][2]string{{"x", "complete all"}, {"t", "due"}, {"1-4", "priority"}, {"m", "move"}, {"@", "labels"}, {"del", "delete all"}, {"s", "select"}, {"S", "range"}, {"esc", "clear"}}
	case m.notesMode() && m.focus == paneDetail && m.noteChecks() > 0:
		keys = [][2]string{{"enter", "edit note"}, {"tab", "next checkbox"}, {"space", "toggle"}, {"j/k", "comments"}, {"h", "back"}}
		if m.noteSubnotes() > 0 {
			keys = [][2]string{{"enter", "edit or open"}, {"tab", "next item"}, {"space", "toggle"}, {"A", "sub-note"}, {"j/k", "comments"}, {"h", "back"}}
		}
	case m.notesMode() && m.focus == paneDetail:
		keys = [][2]string{{"enter", "edit note"}, {"A", "sub-note"}, {"j/k", "comments"}, {"c", "comment"}, {"y", "copy"}, {"h", "back"}}
		if m.noteSubnotes() > 0 {
			keys = [][2]string{{"enter", "edit or open"}, {"tab", "next sub-note"}, {"A", "sub-note"}, {"j/k", "comments"}, {"c", "comment"}, {"h", "back"}}
		}
	case m.notesMode():
		keys = [][2]string{{"a", "new note"}, {"A", "sub-note"}, {"E", "edit inline"}, {"e", "rename"}, {">", "nest"}, {"<", "unnest"}, {"z", "fold"}, {"m", "move under"}, {"p", "postpone"}, {"[", "up"}, {"]", "down"}, {"c", "comment"}, {"y", "copy"}, {"v", "tasks view"}, {"/", "find"}}
	default:
		keys = [][2]string{{"a", "add"}, {"A", "sub-task"}, {"x", "done"}, {"e", "edit"}, {"o", "open link"}, {"y", "copy"}, {"t", "due"}, {"p", "postpone"}, {"1-4", "priority"}, {"@", "labels"}, {"m", "move"}, {"s", "select"}, {"[", "up"}, {"]", "down"}, {">", "indent"}, {"<", "outdent"}, {"z", "collapse"}, {"E", "description"}, {"c", "comment"}, {"del", "delete"}, {"u", "undo"}, {"v", "notes view"}, {"/", "find"}, {"f", "filter"}}
	}
	// In the task list and the sidebar, esc clears an active find or filter.
	if m.inputMode == inputNone && m.cal == nil && m.menu == nil && m.pick == nil && m.note == nil && m.focus != paneDetail {
		switch {
		case m.find != "" && m.focus == paneTasks:
			keys = append([][2]string{{"esc", "clear find"}}, keys...)
		case m.inFilterView():
			keys = append([][2]string{{"esc", "clear filter"}}, keys...)
		}
	}
	if m.confirm != nil {
		keys = [][2]string{{"←/→", "select"}, {"enter", "push"}}
		for _, b := range m.confirm.buttons {
			if b.key != "esc" {
				keys = append(keys, [2]string{b.key, strings.ToLower(b.label)})
			}
		}
		keys = append(keys, [2]string{"esc", "close"})
	}
	if m.inputMode == inputFind {
		keys = [][2]string{{"enter", "keep the find"}, {"esc", "clear the find"}}
	}
	// { } and T work in the panes, not in an editor, a dialog, or a picker. They are at the
	// end of the legend, before "q quit". { } is there only when the details pane is next to
	// the task list.
	if m.themes == nil && m.note == nil && m.cal == nil && m.menu == nil && m.pick == nil &&
		m.confirm == nil && m.inputMode == inputNone {
		tail := [][2]string{{"T", "theme"}}
		if m.wide() {
			tail = append([][2]string{{"{ }", "resize"}}, tail...)
		}
		if n := len(keys); n > 0 && keys[n-1][0] == "q" {
			keys = append(append(keys[:n-1:n-1], tail...), keys[n-1])
		} else {
			keys = append(keys, tail...)
		}
	}
	return append([][2]string{{"?", "help"}}, keys...)
}

// bottomBarLayout renders the two bottom lines and returns the positions of the legend items.
// Line 1 is the key legend. Line 2 is the last operation at the left and the sync state at
// the right. Legend items that do not fit on line 1 go to the free space on line 2.
// Line 2 shows the find input or a y/n prompt instead of the last operation while they are open.
func (m Model) bottomBarLayout() (string, []legendHit) {
	keys := m.legendKeys()
	parts := m.fc.legend(keys)
	sep := st(hexDim).Render(" · ")
	var hits []legendHit

	// Line 1: as many items as fit.
	line1, x, n := " ", 1, 0
	for i, part := range parts {
		w := lipgloss.Width(part)
		extra := w
		if i > 0 {
			extra += 3
		}
		if x+extra > m.width-1 {
			break
		}
		if i > 0 {
			line1 += sep
			x += 3
		}
		if k := legendKey(keys[i][0]); k != "" {
			hits = append(hits, legendHit{x0: x, x1: x + w, y: 0, key: k})
		}
		line1 += part
		x += w
		n++
	}

	// Line 2: the sync state at the right.
	sync := m.syncLabel()
	room := m.width - lipgloss.Width(sync) - 1
	if m.inputMode == inputFind {
		in := m.findBarInput()
		line2 := in.View()
		if in.Value() == "" { // the hint right after the cursor
			line2 = in.emptyView() + withKeys(m.inputHint, st(hexDim))
		}
		line2 = trunc(line2, room)
		gap := m.width - lipgloss.Width(line2) - lipgloss.Width(sync)
		return pad(line1, m.width, lipgloss.NewStyle()) + "\n" + line2 + strings.Repeat(" ", max(0, gap)) + sync, hits
	}
	var status string
	switch {
	case m.status != "" && m.statusErr:
		status = withKeys("✗ "+m.status, st(hexOverdue))
	case m.status != "":
		status = st(hexToday).Render("✓ ") + withKeys(m.status, st(hexText))
	}
	// The status keeps some room after the keys: 30 cells, or 50 for an error.
	reserve := 0
	if status != "" {
		reserve = min(lipgloss.Width(status), 30) + 3
		if m.statusErr {
			reserve = min(lipgloss.Width(status), 50) + 3
		}
	}

	// Line 2 starts with the legend items that did not fit on line 1, at column 1
	// under "? help". The status follows them.
	x = 1
	var rest string
	for i := n; i < len(parts); i++ {
		w := lipgloss.Width(parts[i])
		extra := w
		if rest != "" {
			extra += 3
		}
		if x+extra > room-reserve {
			break
		}
		if rest != "" {
			rest += sep
			x += 3
		}
		if k := legendKey(keys[i][0]); k != "" {
			hits = append(hits, legendHit{x0: x, x1: x + w, y: 1, key: k})
		}
		rest += parts[i]
		x += w
	}
	line2 := " " + rest
	if status != "" {
		if rest != "" {
			line2 += "   "
		}
		line2 += m.cutStatus(status, max(0, room-lipgloss.Width(line2)))
	}
	gap := m.width - lipgloss.Width(line2) - lipgloss.Width(sync)
	line2 += strings.Repeat(" ", max(0, gap)) + sync
	return pad(line1, m.width, lipgloss.NewStyle()) + "\n" + line2, hits
}

// helpSections is the content of the help overlay, one list of lines per section.
func helpSections() [][]string {
	k := func(key, desc string) string {
		return "  " + st(fg(hexAccent)).Bold(true).Render(fmt.Sprintf("%-12s", key)) + withKeys(desc, st(hexText))
	}
	h := func(s string) string { return " " + st(hexMuted).Bold(true).Render(s) }
	return [][]string{
		{h("Navigation"),
			k("tab", "next pane: sidebar → list → details"),
			k("", "details with checkboxes or sub-notes: the next one"),
			k("h / l", "previous / next pane"),
			k("j / k", "move down / up"),
			k("gg / G", "top / bottom"),
			k("gt gu gi", "go to Today / Upcoming / Inbox"),
			k("gp ctrl+k", "go to a view, project, or label"),
			k("ctrl+d/u", "half page down / up"),
			k("enter", "open the project · open the details")},
		{h("Tasks"),
			k("a", "quick add: tomorrow 9am #proj @label p1"),
			k("", "goes to the section under the cursor"),
			k("x / space", "complete"),
			k("", "a sub-task stays under its task,"),
			k("", keyed("struck through · {x} reopens it")),
			k("u", "undo: completion, priority, date, labels,"),
			k("", keyed("move with {m} or the mouse, and a delete")),
			k("", "for 10 seconds"),
			k("", keyed("also {ctrl+z}")),
			k("e", "edit name and description (#, /, @, p1–p4)"),
			k("", keyed("{tab} field · {enter} in description: new line")),
			k("", keyed("{ctrl+enter} save")),
			k("E", "edit the description / note body (markdown editor)"),
			k("o", "open the first link of the task"),
			k("O / Y", "open the task in Todoist / copy its link"),
			k("D", "duplicate the task (not its sub-tasks)"),
			k("y", "copy the name (task list), the description or"),
			k("", "the selected comment (details) to the clipboard"),
			k("t", "due date: text, calendar, time"),
			k("", "text: fri 9am · every mon · no date"),
			k("p", "postpone: today, 1, 2, 3 days, a week, or a date"),
			k("1 – 4", "priority p1 – p4"),
			k("@", "labels picker"),
			k("m", "move to a project or section"),
			k("c", "add a comment"),
			k("A", "add a sub-task (on a task)"),
			k("> / <", "indent / outdent"),
			k("[ / ]", "move up / down (crosses sections)"),
			k("z", "collapse / expand sub-tasks"),
			k("s / S", "select / select a range"),
			k("ctrl+a", "select all shown tasks · again: none"),
			k("", keyed("then {x} {t} {p} {1–4} {m} {@} {del} act on all · {esc} clears")),
			k("del", "delete the task (asks first)")},
		{h("Labels (sidebar)"),
			k("A", "new label"),
			k("e / C", "rename / change the color"),
			k("* · [ ]", "favorite · move up / down"),
			k("del", "delete (asks)")},
		{h("Projects (sidebar)"),
			k("A", "new project: name, color, sub-project"),
			k("e / C", "rename / change the color"),
			k("*", "add to / remove from Favorites"),
			k("[ / ]", "move up / down among its siblings"),
			k("> / <", "indent / outdent (sub-project)"),
			k("m", "move under another project"),
			k("z", "collapse / expand sub-projects"),
			k("del", "delete or archive (asks)"),
			k("right-click", "project menu")},
		{h("Sections (cursor on a header)"),
			k("A / N", "new section after the cursor's section"),
			k("", keyed("{N} works on a task too")),
			k("e", "rename the section"),
			k("[ / ]", "move the section up / down"),
			k("z", "collapse / expand the section"),
			k("del", "delete the section and its tasks"),
			k("right-click", "section menu")},
		{h("Notebook view"),
			k("E", "edit the note inline (saves by itself)"),
			k("^b ^i ^k", "bold · italic · link"),
			k("^t", "checkbox on the line"),
			k("^f", "find and replace"),
			k("^z / ^y", "undo / redo in the editor and in text fields"),
			k("tab", keyed("reader: next checkbox or sub-note · {space} toggles · {enter} opens")),
			k("A", "new sub-note under the note"),
			k("> / <", "nest under the note above / move one level up"),
			k("z", "fold or unfold the sub-notes"),
			k("m", "move under another note, to the top level, or to a project"),
			k("esc", "leave the editor")},
		{h("Details pane"),
			k("j / k", "select a comment"),
			k("e / del", keyed("edit / delete the selected comment (also {d})")),
			k("del", "no comment selected: delete the task"),
			k("space", keyed("select the first checkbox · {x} completes")),
			k("", keyed("no comment selected: {e} edits the name"))},
		{h("Editor and pickers"),
			k("esc", "save the editor text and close"),
			k("", keyed("{ctrl+enter} and {ctrl+s} do the same")),
			k("ctrl+q", "close and drop the changes"),
			k("ctrl+e", "open the text in $EDITOR"),
			k("shift+arrows", keyed("select · {ctrl+a} select all · drag")),
			k("ctrl+c/x/v", "copy / cut / paste (system clipboard)"),
			k("type", "filter a picker list"),
			k("↑ / ↓", "select in a picker"),
			k("space", "check a label"),
			k("enter", "save the picker choice"),
			k("esc", "cancel")},
		{h("Date dialog (t)"),
			k("tab", "text → calendar → time"),
			k("type", keyed("replaces the old date · {←} {→} or a click edit it")),
			k("arrows", keyed("day / week · {PgUp/PgDn} month")),
			k("Home", keyed("today · {1–5} quick picks")),
			k("enter", "save the input you changed last"),
			k("o / w / r", "recurring: this occurrence / shift / replace")},
		{h("Mouse"),
			k("click", "select · click ○ to complete"),
			k("click", "in a text field: put the cursor · drag selects"),
			k("dbl-click", "rename a task · edit a comment"),
			k("right-click", "task menu"),
			k("drag", "task to a project or section header"),
			k("wheel", keyed("scroll · {shift}+drag selects text")),
			k("legend", "click a key hint to run it")},
		{h("Views"),
			k("v", "project: tasks / notebook view"),
			k("/", keyed("find in this view ({esc} clears)")),
			k("f", "Todoist filter: today | overdue"),
			k("esc", "clear the filter or the find"),
			k("r", "sync now (also every 60 s, on focus)"),
			k("T", keyed("theme: preview, {enter} keeps it")),
			k("{ / }", "narrow / widen the task list"),
			k("?", keyed("this help · {j/k} scroll")),
			k("q", "quit (waits for pending saves)")},
	}
}

// helpLines lays out the help sections in one or two columns for a w-wide pane.
func helpLines(w int) []string {
	secs := helpSections()
	cols := 1
	if w >= 90 {
		cols = 2
	}
	colW := w / cols
	var col [2][]string
	total := 0
	for _, sec := range secs {
		total += len(sec) + 1
	}
	i := 0
	for _, sec := range secs {
		// Start the second column after about half of the lines.
		if cols == 2 && i == 0 && len(col[0]) >= total/2 {
			i = 1
		}
		col[i] = append(col[i], "")
		col[i] = append(col[i], sec...)
	}
	n := max(len(col[0]), len(col[1]))
	out := make([]string, 0, n+2)
	for r := 0; r < n; r++ {
		var line string
		for c := 0; c < cols; c++ {
			cell := ""
			if r < len(col[c]) {
				cell = col[c][r]
			}
			line += pad(cell, colW, lipgloss.NewStyle())
		}
		out = append(out, line)
	}
	return append(out, "", " "+withKeys(keyed("{j/k} scroll · {esc}, {?} or {q} close"), st(hexDim)))
}

// syncLabel is the sync state at the right of the status line.
func (m Model) syncLabel() string {
	sync := st(hexDim).Render("synced " + m.st.SyncedAt.Format("15:04") + " ")
	waiting := m.client.Queue().Len()
	switch {
	case m.pending > 0:
		sync = st(hexTomorrow).Render(fmt.Sprintf("saving %d… ", m.pending))
	case waiting > 0 && m.offline:
		sync = st(hexTomorrow).Render("offline · " + plural(waiting, "change") + " waiting ")
	case waiting > 0:
		sync = st(hexTomorrow).Render("sending " + plural(waiting, "change") + "… ")
	case m.offline:
		sync = st(hexTomorrow).Render("offline ")
	case m.syncing > 0:
		sync = st(hexTomorrow).Render("syncing… ")
	}
	return sync
}

// findBarInput is the find input as the status line draws it: as wide as the line
// without the sync state.
func (m Model) findBarInput() lineInput {
	in := *m.input
	in.SetWidth(m.width - lipgloss.Width(m.syncLabel()) - 1 - lipgloss.Width(in.Prompt) - 1)
	return in
}
