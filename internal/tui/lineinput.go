package tui

import (
	"strings"
	"unicode/utf8"

	keys "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// lineInput is a one-line text field: the find bar, the picker filters, the date and the
// time fields, and the find box of the editor. A textarea does the editing, so that these
// fields have the keys and the mouse selection of the name field in the task dialog:
// shift+arrows and a drag select, ctrl+a selects all, and ctrl+c, ctrl+x, and ctrl+v use
// the clipboard. The textarea is wide enough that it never wraps. lineInput draws the
// line itself and scrolls it sideways, so that the cursor stays on the screen.
type lineInput struct {
	Prompt      string
	Placeholder string
	CharLimit   int // the most runes, or 0 for no limit of its own
	ta          textarea.Model
	allKey      string // the key that selects all, for the hint of ctrl+c without a selection
	undo        fieldUndo
	width       int // the text cells after the prompt. One more cell holds the cursor at the end.
	off         int // the first rune on the screen
}

// lineInputWrap is the width of the textarea in a lineInput. It is more than the cells of
// the longest text, so that the text stays on one line.
const lineInputWrap = 4096

// newLineInput returns an empty one-line field with a steady cursor.
func newLineInput() lineInput {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.MaxHeight = 0
	km := &ta.KeyMap
	// One line: the keys that go to other lines, or that a one-line field did not have
	// before, do nothing, so that the dialog or the list around the field can use them.
	for _, b := range []*keys.Binding{&km.InsertNewline, &km.Paste, &km.LineNext, &km.LinePrevious, &km.PageUp, &km.PageDown,
		&km.SelectLineUp, &km.SelectLineDown, &km.TransposeCharacterBackward, &km.UppercaseWordForward,
		&km.LowercaseWordForward, &km.CapitalizeWordForward} {
		b.SetEnabled(false)
	}
	clipboardKeys(&ta)
	ta.SetWidth(lineInputWrap)
	ta.SetHeight(1)
	return lineInput{ta: ta, width: 20, allKey: "ctrl+a"}
}

// Value returns the text of the field.
func (l lineInput) Value() string { return l.ta.Value() }

// SetValue sets the text and puts the cursor at its end. Line breaks become spaces. The
// undo history starts again: SetValue gives the field a new text, not an edit.
func (l *lineInput) SetValue(s string) {
	l.undo = fieldUndo{}
	l.ta.SetValue(oneLine(s))
	l.ta.ClearSelection()
	l.off = 0
	l.fit()
}

// CursorEnd puts the cursor after the last rune.
func (l *lineInput) CursorEnd() {
	l.ta.CursorEnd()
	l.fit()
}

// Position returns the rune index of the cursor.
func (l lineInput) Position() int { return l.ta.Column() }

// Focus gives the field the keys.
func (l *lineInput) Focus() tea.Cmd { return l.ta.Focus() }

// Blur takes the keys from the field. Its selection goes.
func (l *lineInput) Blur() {
	l.ta.Blur()
	l.ta.ClearSelection()
}

// Focused reports whether the field gets the keys.
func (l lineInput) Focused() bool { return l.ta.Focused() }

// SetWidth sets the text cells after the prompt.
func (l *lineInput) SetWidth(w int) {
	l.width = max(1, w)
	l.fit()
}

// HasSelection reports whether some text is selected.
func (l lineInput) HasSelection() bool { return l.ta.HasSelection() }

// SelectedText returns the selected text.
func (l lineInput) SelectedText() string { return l.ta.SelectedText() }

// DeleteSelection removes the selected text.
func (l *lineInput) DeleteSelection() {
	l.ta.DeleteSelection()
	l.fit()
}

// Update handles a key or a paste. A paste loses its line breaks. ctrl+c, ctrl+x, and
// ctrl+v use the system clipboard (see clipKey).
func (l lineInput) Update(msg tea.Msg) (lineInput, tea.Cmd) {
	before := snapField(&l.ta)
	switch msg := msg.(type) {
	case tea.PasteMsg:
		l, cmd := l.send(tea.PasteMsg{Content: oneLine(msg.Content)})
		l.undo.record(&l.ta, before, false)
		return l, cmd
	case tea.KeyPressMsg:
		if l.undo.key(&l.ta, msg.String()) {
			l.fit()
			return l, nil
		}
		typing := typedKey(msg) && !l.ta.HasSelection()
		if cmd, status, ok := clipKey(&l, msg.String(), l.allKey); ok {
			l.undo.record(&l.ta, before, false)
			l.fit()
			if status != "" { // the status line is not in the field: a message sets it
				cmd = tea.Batch(cmd, func() tea.Msg { return clipStatusMsg(status) })
			}
			return l, cmd
		}
		l, cmd := l.send(msg)
		l.undo.record(&l.ta, before, typing)
		return l, cmd
	}
	return l.send(msg)
}

// clearText empties the field as an edit that undo takes back. With join, the typing
// that follows is part of the same step, so that one ctrl+z brings the old text back.
func (l *lineInput) clearText(join bool) {
	before := snapField(&l.ta)
	l.ta.SetValue("")
	l.undo.record(&l.ta, before, false)
	l.undo.typing = join
	l.fit()
}

// send sends msg to the textarea.
func (l lineInput) send(msg tea.Msg) (lineInput, tea.Cmd) {
	if l.CharLimit > 0 {
		l.ta.CharLimit = l.CharLimit
	}
	var cmd tea.Cmd
	l.ta, cmd = l.ta.Update(msg)
	l.fit()
	return l, cmd
}

// runes returns the text as runes.
func (l lineInput) runes() []rune { return []rune(l.ta.Value()) }

// cells returns the screen width of rs.
func cells(rs []rune) int { return ansi.StringWidth(string(rs)) }

// view is the cells that the text has on the screen: the width and the cell of the
// cursor at the end.
func (l lineInput) view() int { return l.width + 1 }

// fit moves the first rune on the screen so that the cursor is on the screen, and so that
// no cells stay empty at the end while text is hidden at the start.
func (l *lineInput) fit() {
	rs, col := l.runes(), l.ta.Column()
	l.off = min(l.off, col, len(rs))
	cur := 1 // the cell of the cursor
	if col < len(rs) {
		cur = cells(rs[col : col+1])
	}
	for l.off < col && cells(rs[l.off:col])+cur > l.view() {
		l.off++
	}
	// The cell after the text stays free for the cursor, so that a click does not move
	// the text.
	for l.off > 0 && cells(rs[l.off-1:])+1 <= l.view() {
		l.off--
	}
}

// View draws the prompt and the text, with the selection and the cursor. The colors are
// those of the text inputs before.
func (l lineInput) View() string {
	styles := textinput.DefaultStyles(darkTheme)
	s := styles.Blurred
	focused := l.ta.Focused()
	if focused {
		s = styles.Focused
	}
	prompt := s.Prompt.Render(l.Prompt)
	// The cursor is a block in the cursor color, as in the text inputs before.
	cursor := func(st lipgloss.Style) lipgloss.Style {
		if focused {
			return st.Foreground(styles.Cursor.Color).Reverse(true)
		}
		return st
	}
	rs := l.runes()
	if len(rs) == 0 {
		ph := []rune(l.Placeholder)
		if len(ph) == 0 {
			return prompt + cursor(s.Text).Render(" ") + s.Text.Render(strings.Repeat(" ", l.width))
		}
		first := s.Placeholder.Render(string(ph[:1]))
		if focused {
			first = lipgloss.NewStyle().Reverse(true).Render(string(ph[:1]))
		}
		rest := ansi.Truncate(string(ph[1:]), l.width, "")
		return prompt + first + s.Placeholder.Render(rest+strings.Repeat(" ", max(0, l.width-ansi.StringWidth(rest))))
	}
	col := l.ta.Column()
	a, b, sel := l.ta.Selection()
	selStyle := selectionStyle(s.Text)
	var out strings.Builder
	used := 0
	var run []rune
	runStyle := -1 // 0 text, 1 selected, 2 cursor
	flush := func() {
		if len(run) == 0 {
			return
		}
		switch runStyle {
		case 0:
			out.WriteString(s.Text.Render(string(run)))
		case 1:
			out.WriteString(selStyle.Render(string(run)))
		case 2:
			base := s.Text
			if sel && col >= a.Col && col < b.Col {
				base = selStyle
			}
			out.WriteString(cursor(base).Render(string(run)))
		}
		run = run[:0]
	}
	for i := l.off; i < len(rs); i++ {
		w := cells(rs[i : i+1])
		if used+w > l.view() {
			break
		}
		kind := 0
		switch {
		case i == col && focused:
			kind = 2
		case sel && i >= a.Col && i < b.Col:
			kind = 1
		}
		if kind != runStyle || kind == 2 {
			flush()
			runStyle = kind
		}
		run = append(run, rs[i])
		used += w
	}
	flush()
	if col == len(rs) && used < l.view() {
		out.WriteString(cursor(s.Text).Render(" "))
		used++
	}
	if used < l.view() {
		out.WriteString(s.Text.Render(strings.Repeat(" ", l.view()-used)))
	}
	return prompt + out.String()
}

// emptyView draws an empty field as the prompt and the cursor, without the placeholder
// and the space after it, so that a hint can follow.
func (l lineInput) emptyView() string {
	styles := textinput.DefaultStyles(darkTheme)
	s := styles.Blurred
	if l.ta.Focused() {
		s = styles.Focused
		return s.Prompt.Render(l.Prompt) + s.Text.Foreground(styles.Cursor.Color).Reverse(true).Render(" ")
	}
	return s.Prompt.Render(l.Prompt) + " "
}

// textX returns the textarea column of screen cell x of the field, where x 0 is the first
// cell of the prompt. A cell left of the text is the rune before the first rune on the
// screen, so that a drag over the edge scrolls the text. A cell after the text is its end.
func (l lineInput) textX(x int) int {
	rs := l.runes()
	cx := x - lipgloss.Width(l.Prompt)
	i := l.off
	if cx < 0 {
		i = max(0, l.off-1)
	} else {
		for used := 0; i < len(rs); i++ {
			w := cells(rs[i : i+1])
			if used+w > cx {
				break
			}
			used += w
		}
	}
	return cells(rs[:i])
}

// press puts the cursor at screen cell x of the field and starts a selection there.
func (l *lineInput) press(x int) {
	l.undo.typing = false // typing after a click is a new undo step
	l.ta.BeginSelection(l.textX(x), 0)
	l.fit()
}

// drag moves the end of the selection to screen cell x of the field.
func (l *lineInput) drag(x int) {
	l.ta.ExtendSelection(l.textX(x), 0)
	l.fit()
}

// release ends a drag. A click without a drag leaves no selection.
func (l *lineInput) release() { l.ta.EndSelection() }

// fieldUndo is the undo history of a text field, as in the markdown editor: ctrl+z
// undoes, ctrl+y redoes, and a run of typed keys is one step.
type fieldUndo struct {
	undo, redo []fieldState
	typing     bool // the last step is a run of typed keys that the next typed key joins
}

// fieldState is the text of a field and the place of its cursor.
type fieldState struct {
	value string
	col   int
}

// typedKey reports whether msg types one character: an undo step joins such keys.
func typedKey(msg tea.KeyPressMsg) bool {
	k := msg.String()
	return msg.Text != "" && (k == "space" || utf8.RuneCountInString(k) == 1)
}

// fieldUndoMax is the most steps that undo keeps.
const fieldUndoMax = 200

func snapField(ta *textarea.Model) fieldState { return fieldState{ta.Value(), ta.Column()} }

// restore puts state s in ta. The fields have one line.
func restoreField(ta *textarea.Model, s fieldState) {
	ta.SetValue(s.value)
	ta.ClearSelection()
	ta.SetCursorColumn(s.col)
}

// key handles ctrl+z and ctrl+y in ta. ok is false for other keys.
func (u *fieldUndo) key(ta *textarea.Model, key string) (ok bool) {
	from, to := &u.undo, &u.redo
	switch key {
	case "ctrl+z":
	case "ctrl+y":
		from, to = &u.redo, &u.undo
	default:
		return false
	}
	if n := len(*from); n > 0 {
		*to = append(*to, snapField(ta))
		restoreField(ta, (*from)[n-1])
		*from = (*from)[:n-1]
	}
	u.typing = false
	return true
}

// record keeps state before as an undo step if the text of ta changed. A typed key joins
// the step of the typed keys before it. A key that changes nothing ends such a run, as
// a move of the cursor does.
func (u *fieldUndo) record(ta *textarea.Model, before fieldState, typing bool) {
	if ta.Value() == before.value {
		if !typing && ta.Column() != before.col {
			u.typing = false
		}
		return
	}
	if !typing || !u.typing {
		u.undo = append(u.undo, before)
		if len(u.undo) > fieldUndoMax {
			u.undo = u.undo[1:]
		}
	}
	u.redo = nil
	u.typing = typing
}
