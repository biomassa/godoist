package tui

import (
	"context"
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/biomassa/godoist/internal/todoist"
)

// calFocus is the part of the date dialog that gets the keys.
type calFocus int

const (
	calText calFocus = iota // the text field, parsed by Todoist
	calGrid                 // the month calendar
	calTime                 // the time field
)

// calSource is the input that enter saves: the input that the user changed last.
type calSource int

const (
	srcNone calSource = iota
	srcText
	srcCal // the calendar, the quick picks, or the time field
)

// Line numbers inside the date dialog border. The mouse handler uses them too.
const (
	calLineText  = 1
	calLineNote  = 2
	calLinePicks = 3
	calLineMonth = 5
	calLineDays  = 6
	calLineWeek0 = 7 // six week rows follow
	calLineTime  = 14
	calLineHint  = 16 // two lines: a long hint wraps
	calLineSave  = 18
	calLines     = 19
	calWidth     = 54 // outer width
	calGridWidth = 28 // seven cells of four columns
)

// calDialog is the date dialog: a text field that Todoist parses when the dialog saves, a
// month calendar, and a time field.
type calDialog struct {
	taskIDs   []string
	rules     map[string][2]string // recurring tasks: ID → {rule, lang}
	title     string
	text      lineInput
	origText  string
	fresh     bool // the text field still holds the old due string: a typed key replaces it
	timeIn    lineInput
	focus     calFocus
	source    calSource
	day       time.Time // selected day, local midnight
	month     time.Time // first day of the shown month
	cleared   bool      // "No date" is selected
	saving    bool
	askRecur  bool   // waiting for o, w, or r after enter on a recurring task
	shiftRule string // the rule for w (the repeat moved to the picked day), or "" if w is not possible
	recurring bool   // at least one task repeats
	note      string // a note or an error, under the text
	noteErr   bool
}

type (
	calSavedMsg struct {
		text string
		err  error
		undo *undoStep // the dates before the save, for u. Pushed only if the save worked.
	}
)

func dayOf(t time.Time) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.Local)
}

func monthOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
}

// openCalendar opens the date dialog for t with text in the text field.
func (m *Model) openCalendar(t *todoist.Task, text string) tea.Cmd {
	return m.openCalendarWith([]*todoist.Task{t}, text)
}

// mixedDue is the text field value when the tasks have different due dates.
// The user removes it and pushes enter to remove all the dates.
const mixedDue = "(mixed)"

// mixedHint shows in the empty text field after the user removes mixedDue.
const mixedHint = "Clear dates for selected tasks"

// openCalendarFor opens the date dialog for several tasks. The text field has the due
// string if all tasks have the same one, and mixedDue if not.
func (m *Model) openCalendarFor(ts []*todoist.Task) tea.Cmd {
	// dueKey is the same for two tasks only if they have the same due text, and for
	// one-time dates also the same date. Todoist can keep an empty text on a date.
	dueKey := func(t *todoist.Task) string {
		switch {
		case t.Due == nil:
			return ""
		case t.Due.IsRecurring:
			return "↻" + t.Due.String
		}
		return t.Due.String + "|" + t.Due.Date
	}
	text := ""
	if ts[0].Due != nil {
		text = ts[0].Due.String
	}
	for _, t := range ts[1:] {
		if dueKey(t) != dueKey(ts[0]) {
			text = mixedDue
			break
		}
	}
	cmd := m.openCalendarWith(ts, text)
	if text == mixedDue {
		m.cal.text.Placeholder = mixedHint
	}
	return cmd
}

// openCalendarWith opens the date dialog for ts. The calendar starts on the first task's day.
func (m *Model) openCalendarWith(ts []*todoist.Task, text string) tea.Cmd {
	t := ts[0]
	title := "Due date · " + plain(t.Content)
	if len(ts) > 1 {
		title = fmt.Sprintf("Due date · %d tasks", len(ts))
	}
	c := &calDialog{taskIDs: joinIDs(ts), rules: map[string][2]string{}, title: title, origText: text}
	for _, x := range ts {
		if x.Due != nil && x.Due.IsRecurring {
			c.recurring = true
			c.rules[x.ID] = [2]string{x.Due.String, x.Due.Lang}
		}
	}
	c.text = newLineInput()
	c.text.Prompt = " "
	c.text.Placeholder = "fri 9am · every mon · jan 15 · no date"
	c.text.CharLimit = 200
	c.text.SetWidth(calWidth - 6)
	c.text.SetValue(text)
	c.text.CursorEnd()
	// Not for a repeat: one typed key would drop it.
	c.fresh = text != "" && text != mixedDue && !c.recurring
	c.timeIn = newLineInput()
	c.timeIn.Prompt = ""
	c.timeIn.Placeholder = "all day"
	c.timeIn.CharLimit = 5
	c.timeIn.SetWidth(8)
	c.day = dayOf(time.Now())
	if due, hasTime, ok := t.Due.Time(); ok {
		c.day = dayOf(due)
		if hasTime {
			c.timeIn.SetValue(due.Format("15:04"))
		}
	}
	c.month = monthOf(c.day)
	m.cal = c
	return c.text.Focus()
}

// setCalFocus moves the keys to part f of the dialog.
func (c *calDialog) setCalFocus(f calFocus) tea.Cmd {
	c.focus = f
	c.fresh = false
	c.text.Blur()
	c.timeIn.Blur()
	switch f {
	case calText:
		return c.text.Focus()
	case calTime:
		return c.timeIn.Focus()
	}
	return nil
}

// selectDay selects d in the calendar and makes the calendar the input that enter saves.
func (c *calDialog) selectDay(d time.Time) {
	c.day, c.month, c.cleared, c.source = dayOf(d), monthOf(d), false, srcCal
}

// calTab moves the focus by d. The text is not parsed here: Todoist parses it when the
// dialog saves, on the real task. A parse here needs a temporary task, and the Google
// Calendar sync of Todoist can keep an event of it.
func (m Model) calTab(d int) (tea.Model, tea.Cmd) {
	c := m.cal
	next := c.setCalFocus(calFocus((int(c.focus) + d + 3) % 3))
	return m, next
}

// quickPick is a shortcut in the row above the calendar.
type quickPick struct {
	label string
	day   time.Time
	none  bool // "No date"
}

// nextWeekday returns the first day after from that is wd.
func nextWeekday(from time.Time, wd time.Weekday) time.Time {
	d := dayOf(from).AddDate(0, 0, 1)
	for d.Weekday() != wd {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// quickPicks uses the "next week" and "weekend" days from the Todoist settings.
func (m Model) quickPicks() []quickPick {
	now := time.Now()
	u := m.snap.User
	return []quickPick{
		{label: "Today", day: dayOf(now)},
		{label: "Tomorrow", day: dayOf(now).AddDate(0, 0, 1)},
		{label: "Next week", day: nextWeekday(now, todoist.Weekday(u.NextWeek, time.Monday))},
		{label: "Weekend", day: nextWeekday(now, todoist.Weekday(u.WeekendStartDay, time.Saturday))},
		{label: "No date", none: true},
	}
}

func (m Model) applyPick(i int) {
	picks := m.quickPicks()
	if i < 0 || i >= len(picks) {
		return
	}
	c := m.cal
	if picks[i].none {
		c.cleared, c.source = true, srcCal
		return
	}
	c.selectDay(picks[i].day)
}

// updateCalendar handles keys while the date dialog is open.
func (m Model) updateCalendar(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := m.cal
	key := msg.String()
	if c.saving {
		return m, nil
	}
	if c.askRecur {
		switch key {
		case "o":
			c.askRecur = false
			return m.saveCalDate(true)
		case "w":
			if c.shiftRule == "" {
				return m, nil
			}
			c.askRecur = false
			return m.saveShiftedRule()
		case "r":
			c.askRecur = false
			return m.saveCalDate(false)
		case "esc":
			c.askRecur = false
		}
		return m, nil
	}
	switch key {
	case "esc":
		m.cal = nil
		m.setStatus("cancelled", false)
		return m, nil
	case "enter":
		return m.saveCalendar()
	case "tab":
		return m.calTab(1)
	case "shift+tab":
		return m.calTab(-1)
	}
	var cmd tea.Cmd
	switch c.focus {
	case calText:
		before := c.text.Value()
		// The first typed character replaces the old due string, so "tod" gives "tod" and
		// not "12 Novtod". Any other key first (an arrow, backspace) edits it instead.
		if c.fresh && msg.Text != "" && key != "space" {
			c.text.clearText(true) // one ctrl+z brings the old date back
		}
		c.fresh = false
		// One backspace or delete removes all of mixedDue. Typed text replaces it.
		erase := key == "backspace" || key == "delete"
		if before == mixedDue && (erase || msg.Text != "") {
			c.text.clearText(!erase)
		}
		if before != mixedDue || !erase {
			c.text, cmd = c.text.Update(msg)
		}
		if c.text.Value() != before {
			c.source = srcText
		}
	case calTime:
		before := c.timeIn.Value()
		c.timeIn, cmd = c.timeIn.Update(msg)
		if c.timeIn.Value() != before {
			c.source, c.cleared = srcCal, false
		}
	case calGrid:
		switch key {
		case "left":
			c.selectDay(c.day.AddDate(0, 0, -1))
		case "right":
			c.selectDay(c.day.AddDate(0, 0, 1))
		case "up":
			c.selectDay(c.day.AddDate(0, 0, -7))
		case "down":
			c.selectDay(c.day.AddDate(0, 0, 7))
		case "pgup":
			c.selectDay(c.day.AddDate(0, -1, 0))
		case "pgdown":
			c.selectDay(c.day.AddDate(0, 1, 0))
		case "home":
			c.selectDay(time.Now())
		case "1", "2", "3", "4", "5":
			m.applyPick(int(key[0] - '1'))
		}
	}
	return m, cmd
}

// parseClock reads "9", "9:30", "0930", or "21:05". An empty string means all day.
func parseClock(s string) (h, min int, allDay, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, true, true
	}
	hs, ms, found := strings.Cut(s, ":")
	if !found {
		switch len(s) {
		case 1, 2:
			hs, ms = s, "0"
		case 3, 4:
			hs, ms = s[:len(s)-2], s[len(s)-2:]
		default:
			return 0, 0, false, false
		}
	}
	h, err1 := strconv.Atoi(hs)
	min, err2 := strconv.Atoi(ms)
	if err1 != nil || err2 != nil || h < 0 || h > 23 || min < 0 || min > 59 {
		return 0, 0, false, false
	}
	return h, min, false, true
}

// saveCalendar saves the input that the user changed last.
func (m Model) saveCalendar() (tea.Model, tea.Cmd) {
	c := m.cal
	switch {
	case c.source == srcNone, c.source == srcText && strings.TrimSpace(c.text.Value()) == mixedDue:
		m.cal = nil
		m.setStatus("no changes", false)
		return m, nil
	case c.source == srcText:
		text := strings.TrimSpace(c.text.Value())
		if text == "" {
			text = "no date"
		}
		return m.calSave(func(ctx context.Context) (string, error) { return dueByTextAll(ctx, m.client, c.taskIDs, text) })
	case c.cleared:
		return m.calSave(func(ctx context.Context) (string, error) { return dueByTextAll(ctx, m.client, c.taskIDs, "no date") })
	}
	if _, _, _, ok := parseClock(c.timeIn.Value()); !ok {
		c.note, c.noteErr = "the time must look like 9:30 or 21:00, or be empty for all day", true
		return m, nil
	}
	if c.recurring {
		c.askRecur, c.shiftRule = true, ""
		if len(c.taskIDs) == 1 {
			if r, ok := c.rules[c.taskIDs[0]]; ok {
				c.shiftRule, _ = todoist.ShiftRule(r[0], c.day)
			}
		}
		return m, nil
	}
	return m.saveCalDate(false)
}

// atTime is the time part of a repeat rule, for example " at 9am".
var atTime = regexp.MustCompile(`(?i)\s+at\s+\d{1,2}(?::\d{2})?\s*(?:am|pm)?\b`)

// saveShiftedRule saves the repeat moved to the picked day (w): the new rule from the
// picked day, with the time of the dialog. godoist sends it as the due text of the real
// task, and Todoist parses it there.
func (m Model) saveShiftedRule() (tea.Model, tea.Cmd) {
	c := m.cal
	h, mi, allDay, _ := parseClock(c.timeIn.Value())
	text := atTime.ReplaceAllString(c.shiftRule, "")
	if !allDay {
		text += fmt.Sprintf(" at %02d:%02d", h, mi)
	}
	text += " starting " + c.day.Format("Jan 2 2006")
	id := c.taskIDs[0]
	return m.calSave(func(ctx context.Context) (string, error) { return dueByText(ctx, m.client, id, text) })
}

// saveCalDate saves the calendar day and time. If keepRepeat is true, only the current
// occurrence moves. If not, the task gets this date and loses its repeat.
func (m Model) saveCalDate(keepRepeat bool) (tea.Model, tea.Cmd) {
	c := m.cal
	h, mi, allDay, _ := parseClock(c.timeIn.Value())
	date := c.day.Format("2006-01-02")
	label := c.day.Format("Mon 2 Jan")
	fields := map[string]any{"due_date": date}
	if !allDay {
		date = time.Date(c.day.Year(), c.day.Month(), c.day.Day(), h, mi, 0, 0, time.Local).Format("2006-01-02T15:04:05")
		label += fmt.Sprintf(" %02d:%02d", h, mi)
		fields = map[string]any{"due_datetime": date}
	}
	client, ids, rules := m.client, c.taskIDs, c.rules
	return m.calSave(func(ctx context.Context) (string, error) {
		for _, id := range ids {
			if r, ok := rules[id]; ok && keepRepeat {
				if err := client.MoveOccurrence(ctx, id, date, r[0], r[1]); err != nil {
					return "", err
				}
				continue
			}
			if _, err := client.UpdateTask(ctx, id, fields); err != nil {
				return "", err
			}
		}
		switch {
		case len(ids) > 1:
			return fmt.Sprintf("Due → %s for %d task(s)", label, len(ids)), nil
		case keepRepeat:
			return "Moved this occurrence to " + label + " · repeats " + rules[ids[0]][0], nil
		}
		return "Due → " + label, nil
	})
}

// dueByTextAll sends one due string for all tasks.
func dueByTextAll(ctx context.Context, client *todoist.Client, ids []string, text string) (string, error) {
	var msg string
	for _, id := range ids {
		var err error
		if msg, err = dueByText(ctx, client, id, text); err != nil {
			return "", err
		}
	}
	if len(ids) > 1 {
		msg = fmt.Sprintf("%s for %d task(s)", msg, len(ids))
	}
	return msg, nil
}

// dueByText sends a due string for Todoist to parse. "no date" removes the date.
func dueByText(ctx context.Context, client *todoist.Client, id, text string) (string, error) {
	t, err := client.UpdateTask(ctx, id, map[string]any{"due_string": text})
	if err != nil {
		return "", err
	}
	if t.Due == nil {
		return "Due date removed", nil
	}
	msg := "Due → " + todoist.FormatDue(t.Due, time.Now())
	if t.Due.IsRecurring {
		msg += " ↻ " + t.Due.String
	}
	return msg, nil
}

// calSave runs a save. The dialog stays open until the save succeeds.
func (m Model) calSave(f func(context.Context) (string, error)) (tea.Model, tea.Cmd) {
	var undo *undoStep
	if s, ok := undoStepOf(undoDue, m.tasksByID(m.cal.taskIDs)); ok {
		undo = &s
	}
	m.cal.saving = true
	m.cal.note, m.cal.noteErr = "saving…", false
	m.pending++
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		text, err := f(ctx)
		return calSavedMsg{text: text, err: err, undo: undo}
	}
}

func (m Model) calSaved(msg calSavedMsg) (tea.Model, tea.Cmd) {
	m.pending = max(0, m.pending-1)
	if msg.err != nil {
		if m.cal != nil {
			m.cal.saving = false
			m.cal.note, m.cal.noteErr = "save failed: "+msg.err.Error(), true
		}
		return m, nil
	}
	if msg.undo != nil {
		m.pushUndo(*msg.undo)
	}
	m.cal = nil
	m.setStatus(msg.text, false)
	if m.quitting && m.pending == 0 {
		return m.endQuit()
	}
	next := m.startSync()
	return m, next
}

// ---- drawing and mouse ----

func (m Model) calRect() rect {
	w := min(calWidth, m.width)
	h := m.calLineCount(w-2) + 2
	return rect{max(0, (m.width-w)/2), max(0, (m.height-h)/3), w, h}
}

// calGridLeft is the inner x of the first calendar column.
func calGridLeft() int { return (calWidth - 2 - calGridWidth) / 2 }

// calGridStart is the first day in the first calendar row, from the Todoist week start.
func (m Model) calGridStart() time.Time {
	start := todoist.Weekday(m.snap.User.StartDay, time.Monday)
	first := m.cal.month
	off := (int(first.Weekday()) - int(start) + 7) % 7
	return first.AddDate(0, 0, -off)
}

// pickRanges returns the inner x range of each quick pick in the picks row.
func (m Model) pickRanges() [][2]int {
	var out [][2]int
	x := 1
	for _, p := range m.quickPicks() {
		w := lipgloss.Width(p.label)
		out = append(out, [2]int{x, x + w})
		x += w + 3
	}
	return out
}

// busyDays counts the tasks due on each day ("2006-01-02").
func (m Model) busyDays() map[string]int {
	busy := map[string]int{}
	for _, t := range m.snap.Tasks {
		if d, _, ok := t.Due.Time(); ok {
			busy[d.Format("2006-01-02")]++
		}
	}
	return busy
}

// calBox draws the date dialog.
func (m Model) calBox() string {
	cd := m.cal
	r := m.calRect()
	inner := r.w - 2
	lines := make([]string, m.calLineCount(inner))
	lines[calLineText] = cd.text.View()
	if cd.note != "" {
		hex := hexMuted
		if cd.noteErr {
			hex = hexOverdue
		}
		lines[calLineNote] = " " + st(hex).Render(trunc(cd.note, inner-2))
	}

	var picks []string
	for _, p := range m.quickPicks() {
		hex := hexText
		if p.none {
			hex = hexOverdue
		}
		label := st(hex).Render(p.label)
		if (p.none && cd.cleared) || (!p.none && !cd.cleared && cd.source == srcCal && p.day.Equal(cd.day)) {
			label = lipgloss.NewStyle().Background(cd.pickBg()).Foreground(c(fg(hexAccent))).Bold(true).Render(p.label)
		}
		picks = append(picks, label)
	}
	lines[calLinePicks] = " " + strings.Join(picks, st(hexDim).Render(" · "))

	gl := calGridLeft()
	name := cd.month.Format("January 2006")
	gap := calGridWidth - 2 - lipgloss.Width(name)
	lines[calLineMonth] = strings.Repeat(" ", gl) + st(fg(hexAccent)).Bold(true).Render("‹") +
		strings.Repeat(" ", gap/2) + st(hexText).Bold(true).Render(name) + strings.Repeat(" ", gap-gap/2) +
		st(fg(hexAccent)).Bold(true).Render("›")

	start := m.calGridStart()
	var head strings.Builder
	for i := 0; i < 7; i++ {
		head.WriteString(fmt.Sprintf("%-4s", start.AddDate(0, 0, i).Format("Mon")[:2]))
	}
	lines[calLineDays] = strings.Repeat(" ", gl) + st(hexMuted).Render(head.String())

	busy := m.busyDays()
	today := dayOf(time.Now())
	for w := 0; w < 6; w++ {
		var row strings.Builder
		row.WriteString(strings.Repeat(" ", gl))
		for col := 0; col < 7; col++ {
			d := start.AddDate(0, 0, w*7+col)
			if d.Month() != cd.month.Month() {
				row.WriteString("    ")
				continue
			}
			dot := " "
			if busy[d.Format("2006-01-02")] > 0 {
				dot = "•"
			}
			cell := fmt.Sprintf("%2d%s", d.Day(), dot)
			style := lipgloss.NewStyle().Foreground(c(hexText))
			switch {
			case d.Equal(today):
				style = style.Foreground(c(hexToday)).Bold(true)
			case d.Before(today):
				style = style.Foreground(c(hexDim))
			}
			if d.Equal(cd.day) && !cd.cleared {
				style = style.Background(cd.pickBg()).Foreground(c(fg(hexAccent))).Bold(true)
			}
			row.WriteString(style.Render(cell) + " ")
		}
		lines[calLineWeek0+w] = row.String()
	}

	lines[calLineTime] = " " + st(hexMuted).Render(calTimeLabel[1:]) + cd.timeIn.View()

	var hint string
	switch cd.focus {
	case calText:
		hint = keyed("{tab} moves to the calendar · Todoist reads the text when you save · {enter} save · {esc} cancel")
	case calGrid:
		hint = keyed("{arrows} day · {PgUp/PgDn} month · {Home} today · {1–5} picks · {enter} save")
	case calTime:
		hint = keyed("HH:MM, empty = all day · {enter} save · {tab} next")
	}
	if cd.askRecur { // the question has its own lines, from the hint line down
		for i, l := range m.recurQuestion(inner - 1) {
			lines[calLineHint+i] = l
		}
		return box(st(fg(hexAccent)).Bold(true).Render(cd.title), padLines(lines, inner, len(lines)), r.w, fg(hexAccent))
	}
	for i, l := range wrapHint(hint, hexDim, inner-1) {
		if i < 2 {
			lines[calLineHint+i] = l
		}
	}
	switch {
	case cd.source == srcText:
		lines[calLineSave] = " " + withKeys(keyed("{enter} saves the text"), st(hexMuted))
	case cd.cleared:
		lines[calLineSave] = " " + withKeys(keyed("{enter} removes the date"), st(hexMuted))
	case cd.source == srcCal:
		lines[calLineSave] = " " + withKeys(keyed("{enter} saves the calendar day and time"), st(hexMuted))
	}
	return box(st(fg(hexAccent)).Bold(true).Render(cd.title), padLines(lines, inner, len(lines)), r.w, fg(hexAccent))
}

// calLineCount is the number of lines inside the border, for the inner width w. The
// o / w / r question makes the dialog taller.
func (m Model) calLineCount(w int) int {
	if m.cal.askRecur {
		return calLineHint + len(m.recurQuestion(w-1))
	}
	return calLines
}

// recurLines are the lines of the o / w / r question, as a key and a text each. A line
// with an empty key continues the line above.
func (cd *calDialog) recurLines() [][2]string {
	date := cd.day.Format("Mon 2 Jan")
	if h, mi, allDay, ok := parseClock(cd.timeIn.Value()); ok && !allDay {
		date += fmt.Sprintf(" %02d:%02d", h, mi)
	}
	if len(cd.taskIDs) > 1 {
		return [][2]string{
			{"", "recurring tasks: what should " + date + " do?"},
			{"o", "move only these occurrences, keep the repeats"},
			{"r", "make them one-time tasks on " + date},
			{"", "(the repeats stop)"},
			{"esc", "cancel"},
		}
	}
	rule := ""
	for _, r := range cd.rules {
		rule = r[0]
	}
	out := [][2]string{
		{"", "recurring task: what should " + date + " do?"},
		{"o", "move only this occurrence, keep “" + rule + "”"},
	}
	if cd.shiftRule != "" {
		out = append(out, [2]string{"w", "repeat " + atTime.ReplaceAllString(cd.shiftRule, "") + " from " + cd.day.Format("Mon 2 Jan")})
	}
	return append(out, [2]string{"r", "make it a one-time task on " + date}, [2]string{"", "(the repeat stops)"}, [2]string{"esc", "cancel"})
}

// recurQuestion draws the o / w / r question for the inner width w.
func (m Model) recurQuestion(w int) []string {
	var out []string
	for i, l := range m.cal.recurLines() {
		switch {
		case i == 0:
			out = append(out, " "+st(hexOverdue).Bold(true).Render(trunc(l[1], w)))
		case l[0] == "esc":
			out = append(out, " "+st(fg(hexAccent)).Bold(true).Render("esc")+" "+st(hexDim).Render(l[1]))
		case l[0] == "":
			out = append(out, "     "+st(hexMuted).Render(trunc(l[1], w-5)))
		default: // a long line goes on under its text
			for k, part := range strings.Split(lipgloss.NewStyle().Width(w-5).Render(l[1]), "\n") {
				lead := "  " + st(fg(hexAccent)).Bold(true).Render(l[0]) + "  "
				if k > 0 {
					lead = "     "
				}
				out = append(out, lead+st(hexText).Render(strings.TrimRight(part, " ")))
			}
		}
	}
	return out
}

// pickBg is the background of the selected day and quick pick. It is stronger while the
// calendar has the focus.
func (cd *calDialog) pickBg() color.Color {
	if cd.focus == calGrid {
		return c(tint(hexAccent))
	}
	return c(hexSelBg)
}

// calClick handles a click in the date dialog. A click outside cancels the dialog.
// calTimeLabel is the label before the time field.
const calTimeLabel = " time › "

func (m Model) calClick(x, y int, dbl bool) (tea.Model, tea.Cmd) {
	c := m.cal
	r := m.calRect()
	if !r.has(x, y) {
		m.cal = nil
		m.setStatus("cancelled", false)
		return m, nil
	}
	if c.saving || c.askRecur {
		return m, nil
	}
	line, ix := y-r.y-1, x-r.x-1
	gl := calGridLeft()
	switch {
	case line == calLineText: // the field gets the keys, and the cursor goes to the click
		next := m.fieldPress(fieldCalText, x, y)
		return m, next
	case line == calLineTime:
		next := m.fieldPress(fieldCalTime, x, y)
		return m, next
	case line == calLinePicks:
		for i, pr := range m.pickRanges() {
			if ix >= pr[0] && ix < pr[1] {
				m.applyPick(i)
			}
		}
	case line == calLineMonth:
		if ix >= gl && ix <= gl+1 {
			c.month = c.month.AddDate(0, -1, 0)
		} else if ix >= gl+calGridWidth-3 && ix <= gl+calGridWidth-1 {
			c.month = c.month.AddDate(0, 1, 0)
		}
	case line >= calLineWeek0 && line < calLineWeek0+6:
		col := (ix - gl) / 4
		if ix < gl || col > 6 {
			return m, nil
		}
		d := m.calGridStart().AddDate(0, 0, (line-calLineWeek0)*7+col)
		if d.Month() != c.month.Month() {
			return m, nil
		}
		c.selectDay(d)
		c.setCalFocus(calGrid)
		if dbl {
			return m.saveCalendar()
		}
	}
	return m, nil
}
