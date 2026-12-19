package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/biomassa/godoist/internal/todoist"
)

// onRow opens the work project and puts the cursor on list row r (y = r+1).
func onRow(t testing.TB, r int) Model {
	t.Helper()
	m := openWork(t)
	x := m.layout().mid.x + 10
	return send(t, m, click(x, r+1), release(x, r+1))
}

// rowNames lists the rows of the task list: [header], name, or name(depth).
func rowNames(m Model) string {
	var out []string
	for _, r := range m.rows {
		switch {
		case r.task != nil && r.preview == "" && r.depth > 0:
			out = append(out, r.task.Content+"^")
		case r.task != nil && r.preview == "":
			out = append(out, r.task.Content)
		case r.header != "":
			mark := ""
			if r.collapsed {
				mark = "+"
			}
			out = append(out, "["+r.header+mark+"]")
		}
	}
	return strings.Join(out, " ")
}

func TestAddSubtask(t *testing.T) {
	m := send(t, onRow(t, 1), key("A"))
	if m.inputMode != inputAddSubtask || m.targetID != "t1" {
		t.Fatalf("inputMode = %d target = %q, want the sub-task dialog for alpha", m.inputMode, m.targetID)
	}
	m = send(t, m, key("x"), key("enter"))
	if m.pending != 1 {
		t.Errorf("pending = %d, want one write", m.pending)
	}
}

func TestIndentOutdent(t *testing.T) {
	m := send(t, onRow(t, 2), key(">")) // beta under alpha
	if got := rowNames(m); got != "alpha beta^ [urgent] gamma [later]" {
		t.Fatalf("after > rows = %q", got)
	}
	m = send(t, m, key("<"))
	if got := rowNames(m); got != "alpha beta [urgent] gamma [later]" {
		t.Errorf("after < rows = %q", got)
	}
	if m.pending != 0 || !m.moves.waiting() {
		t.Errorf("pending = %d waiting = %v, want the moves to wait", m.pending, m.moves.waiting())
	}
	if m = send(t, m, moveNowMsg{gen: m.moves.gen}); m.pending != 0 || m.moves.waiting() {
		t.Errorf("pending = %d after the wait, want no write: > < changes nothing", m.pending)
	}
	m = send(t, onRow(t, 1), key(">"))
	if !strings.Contains(m.status, "no task above") {
		t.Errorf("status = %q, want no task above", m.status)
	}
}

// undatedRow is onRow with no due dates, so that the project shows the manual order.
func undatedRow(t testing.TB, r int) Model {
	t.Helper()
	m := onRow(t, r)
	for _, id := range []string{"t1", "t2"} {
		m.taskByID(id).Due = nil
	}
	m.buildRows(false)
	return m
}

func TestReorderAndCrossSection(t *testing.T) {
	m := send(t, undatedRow(t, 2), key("[")) // beta above alpha
	if got := rowNames(m); got != "beta alpha [urgent] gamma [later]" {
		t.Fatalf("after [ rows = %q", got)
	}
	m = send(t, m, key("]"), key("]")) // back down, then into urgent
	if got := rowNames(m); got != "alpha [urgent] beta gamma [later]" {
		t.Fatalf("after ] ] rows = %q", got)
	}
	if m.currentTaskID() != "t2" {
		t.Errorf("cursor = %q, want it to stay on beta", m.currentTaskID())
	}
	m = send(t, undatedRow(t, 1), key("["))
	if !strings.Contains(m.status, "edge") {
		t.Errorf("status = %q, want an edge message", m.status)
	}
}

func TestCollapseSectionAndTask(t *testing.T) {
	m := send(t, onRow(t, 4), key("z")) // the urgent header
	if got := rowNames(m); got != "alpha beta [urgent+] [later]" {
		t.Fatalf("after z rows = %q", got)
	}
	m = send(t, m, key("z"))
	if got := rowNames(m); got != "alpha beta [urgent] gamma [later]" {
		t.Fatalf("after z z rows = %q", got)
	}
	m = send(t, onRow(t, 2), key(">")) // beta under alpha
	m = send(t, m, key("k"), key("z")) // collapse alpha
	if got := rowNames(m); got != "alpha [urgent] gamma [later]" {
		t.Errorf("collapsed alpha rows = %q", got)
	}
}

func TestSelectionAndBulk(t *testing.T) {
	m := send(t, onRow(t, 1), key("s"), key("j"), key("s"))
	if n := len(m.selectedTasks()); n != 2 || !strings.Contains(m.taskTitle(), "2 selected") {
		t.Fatalf("selected = %d title = %q", n, m.taskTitle())
	}
	m = send(t, m, key("1"))
	for _, id := range []string{"t1", "t2"} {
		if m.taskByID(id).Priority != 4 {
			t.Errorf("%s priority = %d, want 4 (P1)", id, m.taskByID(id).Priority)
		}
	}
	if len(m.selectedTasks()) != 2 {
		t.Error("the selection did not stay after a bulk priority")
	}
	m = send(t, m, key("x")) // alpha is one-time, beta repeats
	// The undo stack has the bulk priority and then the completion of the one-time task.
	if len(m.undos) != 2 || m.undos[0].kind != undoPriority || m.undos[1].kind != undoClose ||
		len(m.undos[1].ids) != 1 || m.undos[1].ids[0] != "t1" {
		t.Errorf("undo stack = %+v, want the priority change and one completion of t1", m.undos)
	}
	if len(m.selectedTasks()) != 0 {
		t.Error("the selection did not clear after a bulk complete")
	}
}

func TestSelectRangeAndClear(t *testing.T) {
	m := send(t, onRow(t, 1), key("s"), key("j"), key("j"), key("j"), key("S")) // alpha … gamma
	if n := len(m.selectedTasks()); n != 3 {
		t.Fatalf("range selected %d tasks, want 3", n)
	}
	m = send(t, m, key("esc"))
	if len(m.selectedTasks()) != 0 {
		t.Error("esc did not clear the selection")
	}
	m = send(t, m, key("s"), click(5, 4)) // Today
	if len(m.selected) != 0 {
		t.Error("the selection did not clear on a view change")
	}
}

func TestBulkLabelsPartial(t *testing.T) {
	m := send(t, onRow(t, 1), key("s"), key("j"), key("s"), key("@"))
	var home *pickItem
	for i := range m.pick.items {
		if m.pick.items[i].text == "home" {
			home = &m.pick.items[i]
		}
	}
	if home == nil || home.state != stateSome {
		t.Fatalf("home = %+v, want [~]", home)
	}
	m = send(t, m, key("space"), key("enter")) // [~] → [x]
	for _, id := range []string{"t1", "t2"} {
		if tk := m.taskByID(id); len(tk.Labels) != 1 || tk.Labels[0] != "home" {
			t.Errorf("%s labels = %v, want [home]", id, tk.Labels)
		}
	}
}

func TestCompletedView(t *testing.T) {
	m := send(t, testModel(t), click(5, 14))
	if !m.inCompleted() || !m.completedLoading {
		t.Fatalf("Completed view not open or not loading")
	}
	done := todoist.Task{ID: "c1", ProjectID: "p1", Content: "old", CompletedAt: "2026-09-20T10:00:00Z"}
	m = send(t, m, completedMsg{tasks: []todoist.Task{done}})
	if got := rowNames(m); got != "[# work] old" || !m.rows[len(m.rows)-1].done {
		t.Fatalf("rows = %q", got)
	}
	m.focus = paneTasks
	m.rowCur = len(m.rows) - 1
	m = send(t, m, key("e"))
	if !strings.Contains(m.status, "reopen the task first") {
		t.Errorf("status = %q, want the reopen hint", m.status)
	}
	// O and Y do not change the task, so they work on a completed task too.
	if y := send(t, m, key("Y")); strings.Contains(y.status, "reopen the task first") {
		t.Errorf("Y in Completed: status = %q, want the link copied", y.status)
	}
	// In the details pane too, del and p on a completed task only show the hint.
	d := m
	d.focus = paneDetail
	for _, k := range []string{"delete", "p"} {
		if d2 := send(t, d, key(k)); d2.confirm != nil || !strings.Contains(d2.status, "reopen the task first") {
			t.Errorf("details %s: confirm = %v status = %q", k, d2.confirm != nil, d2.status)
		}
	}
	m = send(t, m, key("x"))
	if m.pending != 1 || len(m.completed) != 0 {
		t.Errorf("pending = %d completed = %d, want a reopen", m.pending, len(m.completed))
	}
}

func TestLabelViewAndManagement(t *testing.T) {
	m := send(t, testModel(t), click(5, 11)) // @home
	if l := m.navLabel(); l == nil || l.Name != "home" {
		t.Fatalf("cursor is not on @home")
	}
	if got := rowNames(m); got != "[# work] alpha" {
		t.Errorf("label view rows = %q", got)
	}
	m = send(t, m, key("e"))
	if m.inputMode != inputRenameLabel || m.dialogValue() != "home" {
		t.Fatalf("inputMode = %d value = %q", m.inputMode, m.dialogValue())
	}
	m = send(t, m, key("esc"), key("*"))
	if !m.navLabel().IsFavorite || m.pending != 1 {
		t.Errorf("favorite = %v pending = %d", m.navLabel().IsFavorite, m.pending)
	}
	m = send(t, m, key("delete"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "1 task") {
		t.Errorf("confirm = %+v, want the task count", m.confirm)
	}
	m = send(t, m, key("esc"), key("C"))
	if m.pick == nil || m.pick.labelID != "l1" {
		t.Errorf("pick = %+v, want the color picker for home", m.pick)
	}
}

func TestAllTasksOrderRules(t *testing.T) {
	m := send(t, testModel(t), click(5, 13))
	m.focus = paneTasks
	for i, r := range m.rows {
		if r.task != nil && r.task.ID == "t2" { // beta has a due date
			m.rowCur = i
		}
	}
	m = send(t, m, key("["))
	if !strings.Contains(m.status, "sorted by date") {
		t.Errorf("status = %q, want the sorted-by-date hint", m.status)
	}
}

func TestMoveLabelKeepsName(t *testing.T) {
	c, _ := moveServer(t, 200)
	m := testModel(t)
	m.client = c
	m.snap.Labels = append(m.snap.Labels, todoist.Label{ID: "l2", Name: "work", Order: 2})
	m.st.Labels = append(m.st.Labels, todoist.Label{ID: "l2", Name: "work", Order: 2})
	m.buildNav()
	m = send(t, m, click(5, 12)) // @work
	m = send(t, m, key("["))
	m, cmd := moveNowCmd(t, m)
	if m.st.Labels[0].Name != "home" {
		t.Errorf("replica = %v, want the old order until the write ends", m.st.Labels)
	}
	m = send(t, m, runCmd(t, cmd))
	if m.snap.Labels[0].Name != "work" || m.st.Labels[0].Name != "work" {
		t.Errorf("order = %v / %v, want work first", m.snap.Labels, m.st.Labels)
	}
}

// Delete on a recurring task asks: skip only this date (selected first), or delete all.
func TestDeleteRecurringAsks(t *testing.T) {
	m := onRow(t, 2) // beta repeats every day
	if cur := m.currentTask(); cur == nil || cur.ID != "t2" {
		t.Fatalf("cursor on %v", cur)
	}
	m = send(t, m, key("delete"))
	if m.confirm == nil || m.confirm.title != "Delete recurring task" || m.confirm.buttons[0].key != "s" || m.confirm.sel != 0 {
		t.Fatalf("confirm = %+v", m.confirm)
	}
	m = send(t, m, key("s"))
	if m.confirm != nil || m.pending != 1 || m.taskByID("t2") == nil {
		t.Errorf("skip: confirm = %v pending = %d, want a write and the task kept", m.confirm != nil, m.pending)
	}
	m = send(t, onRow(t, 2), key("delete"), key("d"))
	if m.taskByID("t2") != nil || len(m.laterDeletes) != 1 {
		t.Errorf("delete all: the task is still there or no waiting delete (%d)", len(m.laterDeletes))
	}
}

// Bulk delete with a recurring task in the selection asks one time.
func TestBulkDeleteRecurringAsks(t *testing.T) {
	m := send(t, onRow(t, 1), key("s"), key("j"), key("s"), key("delete"))
	if m.confirm == nil || m.confirm.buttons[0].label != "Skip dates" || !strings.Contains(m.confirm.text, "1 of the 2 tasks repeat") {
		t.Fatalf("confirm = %+v", m.confirm)
	}
	m = send(t, m, key("s"))
	if m.taskByID("t1") != nil || m.taskByID("t2") == nil {
		t.Errorf("skip: the one-time task must go and the recurring task stay")
	}
}

// In a project, dated top-level tasks come before undated ones. Today and earlier come
// first, the closest to now first. Future dates follow, the nearest first. [ ] do not
// move a dated task.
func TestProjectDateOrder(t *testing.T) {
	m := openWork(t)
	day := func(d int) *todoist.Due {
		return &todoist.Due{Date: time.Now().AddDate(0, 0, d).Format("2006-01-02")}
	}
	add := func(id, name string, order int, due *todoist.Due) {
		m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: id, ProjectID: "p1", Content: name, Priority: 1, ChildOrder: order, Due: due})
	}
	m.st.Tasks[0].Due, m.st.Tasks[1].Due = nil, nil
	add("x1", "lastweek", 3, day(-7))
	add("x2", "tomorrow", 4, day(1))
	add("x3", "yesterday", 5, day(-1))
	add("x4", "nextweek", 6, day(7))
	add("x5", "today", 7, day(0))
	m.applyState(m.st)
	m.buildRows(false)
	if got := rowNames(m); got != "today yesterday lastweek tomorrow nextweek alpha beta [urgent] gamma [later]" {
		t.Fatalf("rows = %q", got)
	}
	m.focus, m.rowCur = paneTasks, 1 // yesterday
	m = send(t, m, key("]"))
	if !strings.Contains(m.status, "sorted by date") || m.pending != 0 {
		t.Errorf("] on a dated task: status = %q pending = %d", m.status, m.pending)
	}
}

// ctrl+d and ctrl+u move the sidebar cursor too, as the help says.
func TestNavHalfPage(t *testing.T) {
	m := testModel(t)
	m.focus = paneNav
	start := m.navCur
	m = send(t, m, key("ctrl+d"))
	if m.navCur <= start {
		t.Fatalf("ctrl+d: navCur %d, want more than %d", m.navCur, start)
	}
	mid := m.navCur
	m = send(t, m, key("ctrl+u"))
	if m.navCur >= mid {
		t.Errorf("ctrl+u: navCur %d, want less than %d", m.navCur, mid)
	}
}
