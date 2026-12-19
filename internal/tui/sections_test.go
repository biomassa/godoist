package tui

import (
	"strings"
	"testing"
)

// onHeader opens the work project and puts the cursor on the "urgent" header (row 4).
func onHeader(t *testing.T) Model {
	t.Helper()
	m := openWork(t)
	x := m.layout().mid.x + 10
	m = send(t, m, click(x, 5), release(x, 5))
	if m.headerSection() == nil || m.headerSection().ID != "s1" {
		t.Fatalf("cursor is not on the urgent header: row %d", m.rowCur)
	}
	return m
}

func TestAddSection(t *testing.T) {
	m := onHeader(t)
	m = send(t, m, key("A"))
	if m.inputMode != inputAddSection {
		t.Fatalf("inputMode = %d, want the new section dialog", m.inputMode)
	}
	m = send(t, m, key("n"), key("e"), key("w"), key("enter"))
	if m.pending != 1 {
		t.Errorf("pending = %d, want one write", m.pending)
	}
}

// N on a task opens the new section dialog. A on a task adds a sub-task, so a project
// without a section header needs N.
func TestAddSectionFromTask(t *testing.T) {
	m := send(t, onRow(t, 1), key("N"))
	if m.inputMode != inputAddSection {
		t.Fatalf("inputMode = %d, want the new section dialog", m.inputMode)
	}
	m = send(t, onRow(t, 1), key("A"))
	if m.inputMode == inputAddSection {
		t.Error("A on a task opened the section dialog, want the sub-task dialog")
	}
}

func TestRenameSection(t *testing.T) {
	m := send(t, onHeader(t), key("e"))
	if m.inputMode != inputRenameSection || m.dialogValue() != "urgent" || m.targetSection != "s1" {
		t.Errorf("inputMode = %d value = %q target = %q", m.inputMode, m.dialogValue(), m.targetSection)
	}
}

func TestDeleteSectionAsks(t *testing.T) {
	m := send(t, onHeader(t), key("delete"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "1 task") {
		t.Fatalf("confirm = %+v, want a prompt with the task count", m.confirm)
	}
	m = send(t, m, key("y"))
	if m.sections["s1"] != nil || len(m.laterDeletes) != 1 {
		t.Errorf("section still shown or no waiting delete (%d) after y", len(m.laterDeletes))
	}
	m = send(t, m, deleteNowMsg{n: m.laterN})
	if m.pending != 1 {
		t.Errorf("pending = %d after the wait, want 1", m.pending)
	}
}

func TestMoveSectionDown(t *testing.T) {
	m := send(t, onHeader(t), key("]"))
	if got := m.projectSections("p1"); got[0] != "s2" || got[1] != "s1" {
		t.Errorf("order = %v, want [s2 s1]", got)
	}
	if s := m.headerSection(); s == nil || s.ID != "s1" || !m.moves.waiting() {
		t.Errorf("cursor section = %+v waiting = %v, want the cursor on urgent and the move waiting", s, m.moves.waiting())
	}
	m = send(t, m, key("]"))
	if !strings.Contains(m.status, "edge") {
		t.Errorf("status = %q, want an edge message", m.status)
	}
	if m = send(t, m, moveNowMsg{gen: m.moves.gen}); m.pending != 1 {
		t.Errorf("pending = %d after the wait, want one write", m.pending)
	}
}

func TestSectionMenu(t *testing.T) {
	m := onHeader(t)
	m = send(t, m, rightClick(m.layout().mid.x+10, 5))
	if m.menu == nil || m.menu.items[0].key != "A" {
		t.Fatalf("menu = %+v, want the section menu", m.menu)
	}
	r := m.menuRect()
	m = send(t, m, click(r.x+3, r.y+2)) // row 1 is "Rename"
	if m.inputMode != inputRenameSection {
		t.Errorf("inputMode = %d, want the rename section dialog", m.inputMode)
	}
}

func TestDeleteTaskAsks(t *testing.T) {
	m := openWork(t)
	x := m.layout().mid.x + 10
	m = send(t, m, click(x, 2), release(x, 2), key("delete"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "alpha") {
		t.Fatalf("confirm = %+v, want a prompt for alpha", m.confirm)
	}
	m = send(t, m, key("n"))
	if m.pending != 0 || m.confirm != nil {
		t.Fatalf("n did not cancel: pending = %d", m.pending)
	}
	m = send(t, m, key("backspace"), key("y"))
	if m.pending != 0 || len(m.laterDeletes) != 1 {
		t.Errorf("pending = %d waiting = %d after y, want the delete to wait", m.pending, len(m.laterDeletes))
	}
	for _, task := range m.snap.Tasks {
		if task.ID == "t1" {
			t.Error("deleted task is still in the list")
		}
	}
}

func TestMenuDelete(t *testing.T) {
	m := openWork(t)
	m = send(t, m, rightClick(m.layout().mid.x+10, 2))
	last := len(m.menu.items) - 1
	if m.menu.items[last].key != "delete" {
		t.Fatalf("last menu item = %+v, want Delete", m.menu.items[last])
	}
	r := m.menuRect()
	m = send(t, m, click(r.x+3, r.y+1+last))
	if m.confirm == nil {
		t.Error("menu Delete did not ask")
	}
}
