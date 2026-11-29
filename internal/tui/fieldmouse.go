package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// A click in a text field puts the cursor at the clicked character, and a drag selects
// text, in each field: the name field of the dialogs, the find bar, the picker filters,
// the date and the time fields, and the find box of the editor. A click in a field
// without the keys gives it the keys first. The description field and the editors have
// their own mouse code (see descClick and noteClick).

// fieldID names a text field for a drag.
type fieldID int

const (
	fieldNone    fieldID = iota
	fieldDialog          // the name field of a dialog (a textarea)
	fieldFindBar         // the find input in the status line
	fieldPicker          // the filter of the picker
	fieldCalText         // the date text of the date dialog
	fieldCalTime         // the time field of the date dialog
	fieldBoxFind         // the find field of the find box
	fieldBoxRepl         // the replace field of the find box
)

// lineField returns the one-line field id and the screen cell of the first cell of its
// prompt, or nil if the field is not on the screen.
func (m *Model) lineField(id fieldID) (l *lineInput, x, y int) {
	switch id {
	case fieldFindBar:
		if m.inputMode == inputFind && m.input != nil {
			return m.input, 0, m.layout().bar + 1
		}
	case fieldPicker:
		if m.pick != nil {
			r := m.sideRect()
			return &m.pick.filter, r.x + 1, r.y + 1 // after the border
		}
	case fieldCalText, fieldCalTime:
		if c := m.cal; c != nil {
			r := m.calRect()
			if id == fieldCalText {
				return &c.text, r.x + 1, r.y + 1 + calLineText
			}
			return &c.timeIn, r.x + 1 + lipgloss.Width(calTimeLabel), r.y + 1 + calLineTime
		}
	case fieldBoxFind, fieldBoxRepl:
		if m.note != nil && m.note.search != nil {
			f, r := m.note.search, m.sideRect()
			if id == fieldBoxFind {
				return &f.find, r.x + 2, r.y + 2 // the box is one cell in, and has a border
			}
			return &f.repl, r.x + 2, r.y + 3
		}
	}
	return nil, 0, 0
}

// dialogNameOrigin is the screen cell of the first cell of the name field of the dialog.
func (m Model) dialogNameOrigin() (x, y int) {
	r := m.dialogRect()
	x, y = r.x+2, r.y+2 // the border and the margin, the border and the empty line
	if m.hasDescField(m.inputMode) {
		y++ // the "Name" label
	}
	return x, y
}

// fieldAt returns the text field at screen cell x, y, or fieldNone.
func (m *Model) fieldAt(x, y int) fieldID {
	if isDialog(m.inputMode) && m.dlg != nil && m.dialogRect().has(x, y) {
		ox, oy := m.dialogNameOrigin()
		if y >= oy && y < oy+m.dlg.Height() && x >= ox-1 {
			return fieldDialog
		}
		return fieldNone
	}
	for _, id := range []fieldID{fieldFindBar, fieldPicker, fieldCalText, fieldCalTime, fieldBoxFind, fieldBoxRepl} {
		if l, fx, fy := m.lineField(id); l != nil && y == fy && x >= fx-1 && (id != fieldFindBar || x < m.width) {
			return id
		}
	}
	return fieldNone
}

// focusField gives field id the keys, as tab does.
func (m *Model) focusField(id fieldID) tea.Cmd {
	switch id {
	case fieldDialog:
		if m.hasDescField(m.inputMode) && m.dlgField != 0 {
			return m.setDialogField(0)
		}
	case fieldCalText:
		if m.cal.focus != calText {
			return m.cal.setCalFocus(calText)
		}
	case fieldCalTime:
		if m.cal.focus != calTime {
			return m.cal.setCalFocus(calTime)
		}
	case fieldBoxFind, fieldBoxRepl:
		f := m.note.search
		want, l, other := findField, &f.find, &f.repl
		if id == fieldBoxRepl {
			want, l, other = replaceField, &f.repl, &f.find
		}
		if f.focus != want {
			f.focus = want
			other.Blur()
			return l.Focus()
		}
	}
	return nil
}

// fieldPress gives field id the keys, puts its cursor at x, y, and starts a drag.
func (m *Model) fieldPress(id fieldID, x, y int) tea.Cmd {
	cmd := m.focusField(id)
	m.fieldDrag = id
	switch id {
	case fieldDialog:
		ox, oy := m.dialogNameOrigin()
		m.dlgUndo.typing = false // typing after a click is a new undo step
		m.dlg.BeginSelection(x-ox, clampInt(y-oy, 0, m.dlg.Height()-1))
		m.updateCompletion()
	case fieldFindBar:
		m.fitFindBar()
		m.input.press(x)
	case fieldCalText:
		m.cal.fresh = false // a click is for an edit of the date, not for a new one
		fallthrough
	default:
		if l, fx, _ := m.lineField(id); l != nil {
			l.press(x - fx)
		}
	}
	return cmd
}

// fieldMotion moves the end of the selection of the dragged field to x, y. The row
// stays the row of the field, so that a small move up or down does not select to the
// start or the end.
func (m *Model) fieldMotion(x, y int) {
	switch id := m.fieldDrag; id {
	case fieldNone:
	case fieldDialog:
		if m.dlg != nil {
			ox, oy := m.dialogNameOrigin()
			m.dlg.ExtendSelection(x-ox, clampInt(y-oy, 0, m.dlg.Height()-1))
		}
	default:
		if l, fx, _ := m.lineField(id); l != nil {
			l.drag(x - fx)
		}
	}
}

// fieldRelease ends the drag of a field.
func (m *Model) fieldRelease() {
	switch id := m.fieldDrag; id {
	case fieldNone:
	case fieldDialog:
		if m.dlg != nil {
			m.dlg.EndSelection()
			m.updateCompletion()
		}
	default:
		if l, _, _ := m.lineField(id); l != nil {
			l.release()
		}
	}
	m.fieldDrag = fieldNone
}

// fitFindBar gives the find input the width that the status line draws it with, so that
// a click maps to the character on the screen.
func (m *Model) fitFindBar() {
	in := m.findBarInput()
	m.input.width, m.input.off = in.width, in.off
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }
