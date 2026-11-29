package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// screenOf is the screen as the program draws it, with the overlays.
func screenOf(m Model) []string {
	s := m.render()
	if m.width > 0 {
		s = m.overlays(s)
	}
	return strings.Split(s, "\n")
}

// cellOf returns the screen cell of the first rune of needle on line y of the screen,
// or on the first line that has it if y is -1.
func cellOf(t *testing.T, m Model, needle string, y int) (int, int) {
	t.Helper()
	for i, l := range screenOf(m) {
		if y >= 0 && i != y {
			continue
		}
		plain := ansi.Strip(l)
		if j := strings.Index(plain, needle); j >= 0 {
			return ansi.StringWidth(plain[:j]), i
		}
	}
	t.Fatalf("%q is not on the screen (line %d)", needle, y)
	return 0, 0
}

// dragOver presses at the first rune of needle, moves to its end, and releases.
func dragOver(t *testing.T, m Model, needle string, y int) Model {
	t.Helper()
	x, y := cellOf(t, m, needle, y)
	end := x + ansi.StringWidth(needle)
	return send(t, m, click(x, y), motion(end, y), release(end, y))
}

// A click in the name field of the task dialog puts the cursor at the clicked character,
// and a drag selects. A click on the name from the description gives the name the keys.
func TestDialogNameMouse(t *testing.T) {
	m := typeText(t, send(t, openWork(t), key("a")), "buy fresh milk")
	x, y := cellOf(t, m, "fresh", -1)
	m = send(t, m, click(x, y), release(x, y))
	if m.dlg.Column() != 4 || m.dlg.HasSelection() {
		t.Fatalf("click: column %d, selection %v, want 4 and none", m.dlg.Column(), m.dlg.HasSelection())
	}
	m = dragOver(t, m, "fresh", y)
	if got := m.dlg.SelectedText(); got != "fresh" {
		t.Errorf("drag selected %q, want fresh", got)
	}
	m = send(t, m, key("tab"))
	m = send(t, m, click(x+1, y), release(x+1, y))
	if m.dlgField != 0 || m.dlg.Column() != 5 {
		t.Errorf("a click on the name from the description: field %d column %d, want 0 and 5", m.dlgField, m.dlg.Column())
	}
}

// The second line of a wrapped name takes clicks too, and so does a one-field dialog.
func TestDialogWrappedAndOneField(t *testing.T) {
	m := send(t, openWork(t), key("a"))
	long := strings.Repeat("word ", 16) + "target end"
	m = typeText(t, m, long)
	x, y := cellOf(t, m, "target", -1)
	m = send(t, m, click(x, y), release(x, y))
	if want := strings.Index(long, "target"); m.dlg.Column() != want {
		t.Errorf("wrapped line: column %d, want %d", m.dlg.Column(), want)
	}

	m = openWork(t)
	m.openDialog(inputQuery, "today | overdue")
	x, y = cellOf(t, m, "overdue", -1)
	m = send(t, m, click(x, y), release(x, y))
	if m.dlg.Column() != 8 {
		t.Errorf("one-field dialog: column %d, want 8", m.dlg.Column())
	}
}

// The find bar takes clicks and drags, and the hint shows after the cursor while it is
// empty.
func TestFindBarMouse(t *testing.T) {
	m := openWork(t)
	ti := newLineInput()
	m.input = &ti
	m = send(t, m, key("/"))
	bar := m.layout().bar + 1
	hint := plainKeys(m.inputHint)
	if line := ansi.Strip(screenOf(m)[bar]); hint == "" || !strings.Contains(line, hint[:min(12, len(hint))]) {
		t.Errorf("empty find bar = %q, want the hint %q", line, hint)
	}
	m = typeText(t, m, "gam ma")
	x, _ := cellOf(t, m, "gam ma", bar)
	m = send(t, m, click(x+1, bar), release(x+1, bar))
	if m.inputMode != inputFind || m.input.Position() != 1 {
		t.Fatalf("click: mode %v position %d, want the bar open and 1", m.inputMode, m.input.Position())
	}
	m = dragOver(t, m, "ma", bar)
	if got := m.input.SelectedText(); got != "ma" {
		t.Errorf("drag selected %q, want ma", got)
	}
}

// The picker filter, the date and time fields, and the find box take clicks and drags.
// A click on the field without the keys gives it the keys.
func TestLineFieldsMouse(t *testing.T) {
	m := typeText(t, send(t, onRow(t, 1), key("m")), "work")
	_, fy := cellOf(t, m, "filter › ", -1)
	m = dragOver(t, m, "or", fy)
	if got := m.pick.filter.SelectedText(); got != "or" {
		t.Errorf("picker: selected %q, want or", got)
	}

	m = send(t, onRow(t, 1), key("t"))
	text := m.cal.text.Value()
	if !m.cal.fresh {
		t.Fatal("the date dialog opens without a fresh date")
	}
	x, y := cellOf(t, m, text, -1)
	i := strings.Index(text, " ") + 1
	m = send(t, m, click(x+i, y), release(x+i, y))
	if m.cal.focus != calText || m.cal.text.Position() != i || m.cal.fresh {
		t.Errorf("date text: focus %v position %d fresh %v, want the text, %d, false", m.cal.focus, m.cal.text.Position(), m.cal.fresh, i)
	}
	m = typeText(t, m, "X") // an edit, not a new date
	if want := text[:i] + "X" + text[i:]; m.cal.text.Value() != want {
		t.Errorf("typed after a click: %q, want %q", m.cal.text.Value(), want)
	}
	m = typeText(t, send(t, m, key("tab"), key("tab")), "9:30") // text, grid, time
	if m.cal.focus != calTime {
		t.Fatalf("tab: focus %v, want the time", m.cal.focus)
	}
	m = send(t, m, key("shift+tab"))
	tx, ty := cellOf(t, m, "9:30", -1)
	m = send(t, m, click(tx+2, ty), release(tx+2, ty))
	if m.cal.focus != calTime || m.cal.timeIn.Position() != 2 {
		t.Errorf("time field: focus %v position %d, want the time at 2", m.cal.focus, m.cal.timeIn.Position())
	}

	m = typeText(t, send(t, notesModel(t), key("E"), key("ctrl+f")), "one")
	m = typeText(t, send(t, m, key("tab")), "uno")
	f := m.note.search
	x, y = cellOf(t, m, "find    › one", -1)
	x += ansi.StringWidth("find    › ")
	m = send(t, m, click(x+1, y), release(x+1, y))
	if f.focus != findField || f.find.Position() != 1 || !f.find.Focused() || f.repl.Focused() {
		t.Errorf("find box: focus %d position %d, want the find field at 1", f.focus, f.find.Position())
	}
	m = dragOver(t, m, "uno", y+1)
	if f.focus != replaceField || f.repl.SelectedText() != "uno" {
		t.Errorf("replace field: focus %d selected %q", f.focus, f.repl.SelectedText())
	}
	row, col := m.note.row, m.note.col
	cx, cy := cellOf(t, m, "match case", -1)
	m = send(t, m, click(cx+4, cy), release(cx+4, cy))
	if m.note.row != row || m.note.col != col || m.note.search == nil {
		t.Errorf("a click on the find box moved the editor cursor under it: %d,%d -> %d,%d", row, col, m.note.row, m.note.col)
	}
}

// A long text scrolls sideways: the cursor stays on the screen, a click maps to the
// rune on the screen, and a drag over the left edge scrolls back.
func TestLineInputScroll(t *testing.T) {
	l := newLineInput()
	l.Prompt = "> "
	l.SetWidth(10)
	l.Focus()
	l.SetValue("abcdefghijklmnopqrstuvwxyz")
	if l.off == 0 || ansi.StringWidth(l.View()) != 2+11 {
		t.Fatalf("off %d, width %d, want a scroll and 13 cells", l.off, ansi.StringWidth(l.View()))
	}
	if got := ansi.Strip(l.View()); !strings.HasPrefix(got, "> "+string(rune('a'+l.off))) || !strings.HasSuffix(got, "z ") {
		t.Errorf("view = %q, want the end of the text and the cursor", got)
	}
	off := l.off
	l.press(2)
	l.release()
	if l.Position() != off {
		t.Errorf("a click on the first text cell: position %d, want %d", l.Position(), off)
	}
	l.press(5)
	l.drag(0) // over the prompt: one rune before the screen
	if l.off != off-1 || l.Position() != off-1 || l.SelectedText() != "abcdefghijklmnopqrstuvwxyz"[off-1:off+3] {
		t.Errorf("drag left: off %d position %d selected %q", l.off, l.Position(), l.SelectedText())
	}
}

// Wide runes take two cells: both cells of a rune map to it.
func TestLineInputWide(t *testing.T) {
	l := newLineInput()
	l.SetWidth(20)
	l.Focus()
	l.SetValue("日本語 ok")
	for _, tc := range []struct{ x, want int }{{0, 0}, {2, 1}, {3, 1}, {4, 2}, {6, 3}, {7, 4}, {30, 6}} {
		l.press(tc.x)
		l.release()
		if l.Position() != tc.want {
			t.Errorf("cell %d: position %d, want %d", tc.x, l.Position(), tc.want)
		}
	}
}

// Selected text shows in the selection color of the editors. ctrl+a selects all,
// ctrl+x cuts, and ctrl+c without a selection says how to select.
func TestLineInputSelection(t *testing.T) {
	l := newLineInput()
	l.SetWidth(20)
	l.Focus()
	l.SetValue("one two")
	l.press(4)
	l.drag(7)
	l.release()
	s := textinput.DefaultStyles(darkTheme).Focused
	if v := l.View(); !strings.Contains(v, selectionStyle(s.Text).Render("two")) && !strings.Contains(v, selectionStyle(s.Text).Render("tw")) {
		t.Errorf("view %q has no selected text", v)
	}
	l, _ = l.Update(key("ctrl+a"))
	var cmd tea.Cmd
	l, cmd = l.Update(key("ctrl+x"))
	if l.Value() != "" || cmd == nil {
		t.Errorf("ctrl+a, ctrl+x: value %q, cmd %v", l.Value(), cmd != nil)
	}
	_, cmd = l.Update(key("ctrl+c"))
	if got := statusOf(cmd); !strings.Contains(plainKeys(got), "select text first") {
		t.Errorf("ctrl+c without a selection: status %q", got)
	}
}

// statusOf runs cmd and returns the clipStatusMsg in it.
func statusOf(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	switch msg := cmd().(type) {
	case clipStatusMsg:
		return string(msg)
	case tea.BatchMsg:
		for _, c := range msg {
			if s := statusOf(c); s != "" {
				return s
			}
		}
	}
	return ""
}

// In the find box, ctrl+a is "replace all": ctrl+g selects all there, and ctrl+c without
// a selection names ctrl+g.
func TestFindBoxSelectAll(t *testing.T) {
	m := typeText(t, send(t, notesModel(t), key("E"), key("ctrl+f")), "one")
	f := m.note.search
	_, cmd := m.Update(key("ctrl+c"))
	if got := plainKeys(statusOf(cmd)); !strings.Contains(got, "ctrl+g") || strings.Contains(got, "ctrl+a") {
		t.Errorf("ctrl+c without a selection: status %q, want ctrl+g", got)
	}
	m = send(t, m, key("ctrl+g"))
	if got := f.find.SelectedText(); got != "one" {
		t.Errorf("ctrl+g selected %q, want one", got)
	}
}

// Only the left button puts the cursor in a field.
func TestFieldRightClick(t *testing.T) {
	m := typeText(t, send(t, onRow(t, 1), key("m")), "work")
	_, fy := cellOf(t, m, "filter › ", -1)
	x, y := cellOf(t, m, "work", fy)
	m = send(t, m, rightClick(x+1, y))
	if m.pick == nil || m.pick.filter.Position() != 4 {
		t.Fatalf("right-click: picker %v, want it open with the cursor at 4", m.pick != nil)
	}
}

// The name field has undo as the description: a run of typed keys is one step, a move
// of the cursor ends the run, a cut is a step, and ctrl+y redoes.
func TestDialogNameUndo(t *testing.T) {
	m := typeText(t, send(t, openWork(t), key("a")), "buy milk")
	m = typeText(t, send(t, m, tea.KeyPressMsg{Code: tea.KeyLeft}), "X")
	steps := []struct{ key, want string }{{"ctrl+z", "buy milk"}, {"ctrl+z", ""}, {"ctrl+y", "buy milk"}, {"ctrl+y", "buy milXk"}}
	for _, s := range steps {
		m = send(t, m, key(s.key))
		if m.dlg.Value() != s.want {
			t.Fatalf("%s: name %q, want %q", s.key, m.dlg.Value(), s.want)
		}
	}
	m = send(t, m, key("ctrl+a"), key("ctrl+x"), key("ctrl+z"))
	if m.dlg.Value() != "buy milXk" {
		t.Errorf("undo of a cut: %q", m.dlg.Value())
	}
	m = typeText(t, send(t, m, key("ctrl+y")), "ab") // the cut again, then typing
	m = send(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace}, key("ctrl+z"))
	if m.dlg.Value() != "ab" {
		t.Errorf("a backspace after typing is its own step: %q, want ab", m.dlg.Value())
	}
	m.openDialog(inputQuery, "today")
	m = send(t, m, key("ctrl+z"))
	if m.dlg.Value() != "today" {
		t.Errorf("a new dialog undid into the old one: %q", m.dlg.Value())
	}
}

// The one-line fields have undo too. In the date text, the first typed key replaces the
// old date, and one ctrl+z brings it back.
func TestLineFieldUndo(t *testing.T) {
	m := typeText(t, send(t, onRow(t, 1), key("m")), "work")
	m = send(t, m, key("ctrl+z"))
	if v := m.pick.filter.Value(); v != "" {
		t.Errorf("picker filter after ctrl+z: %q", v)
	}
	m = send(t, onRow(t, 1), key("t"))
	old := m.cal.text.Value()
	m = typeText(t, m, "tod")
	if m.cal.text.Value() != "tod" {
		t.Fatalf("typed into a fresh date: %q", m.cal.text.Value())
	}
	m = send(t, m, key("ctrl+z"))
	if m.cal.text.Value() != old {
		t.Errorf("ctrl+z: %q, want the old date %q", m.cal.text.Value(), old)
	}
	m = openWork(t)
	ti := newLineInput()
	m.input = &ti
	m = typeText(t, send(t, m, key("/")), "gam")
	m = send(t, m, key("ctrl+z"))
	if m.find != "" || m.input.Value() != "" {
		t.Errorf("find bar after ctrl+z: find %q value %q", m.find, m.input.Value())
	}
}
