package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestMain turns the status timer off: a test gets one only if it asks (see recordTicks).
func TestMain(m *testing.M) {
	statusTick = func(time.Duration, int) tea.Cmd { return nil }
	os.Exit(m.Run())
}

// tickCall is a timer that the model asked for.
type tickCall struct {
	d   time.Duration
	gen int
}

// recordTicks replaces statusTick until the test ends. It records each timer, and the
// command of the timer gives its statusClearMsg at once.
func recordTicks(t testing.TB) *[]tickCall {
	t.Helper()
	var calls []tickCall
	old := statusTick
	statusTick = func(d time.Duration, gen int) tea.Cmd {
		calls = append(calls, tickCall{d, gen})
		return func() tea.Msg { return statusClearMsg{gen: gen} }
	}
	t.Cleanup(func() { statusTick = old })
	return &calls
}

// updateCmd is Update with the command that it returns.
func updateCmd(t testing.TB, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

// errModel is a model that shows an error from a key press, with the timers that it asked
// for. The cursor is on a task with a date, and [ does not move such a task in a project.
func errModel(t *testing.T) (Model, tea.Cmd, *[]tickCall) {
	t.Helper()
	calls := recordTicks(t)
	m, cmd := updateCmd(t, taskWithDate(t), key("["))
	if !m.statusErr || m.status == "" {
		t.Fatalf("status = %q error = %v, want an error", m.status, m.statusErr)
	}
	return m, cmd, calls
}

// taskWithDate puts the cursor on a task with a date in the work project.
func taskWithDate(t *testing.T) Model {
	t.Helper()
	m := onRow(t, 1)
	for r := 0; r < 8 && (m.currentRow() == nil || m.currentRow().task == nil || m.currentRow().task.Due == nil); r++ {
		m = onRow(t, r)
	}
	if m.currentRow() == nil || m.currentRow().task == nil || m.currentRow().task.Due == nil {
		t.Fatal("no task with a date in the list")
	}
	return m
}

// An error from a key press asks for a timer of errorStatusFor, and the end of it clears
// the status.
func TestErrorStatusClears(t *testing.T) {
	m, cmd, calls := errModel(t)
	if len(*calls) != 1 || (*calls)[0] != (tickCall{errorStatusFor, m.statusGen}) {
		t.Fatalf("timers = %v, want one of %v for gen %d", *calls, errorStatusFor, m.statusGen)
	}
	m = send(t, m, cmd()) // the end of the timer
	if m.status != "" || m.statusErr {
		t.Errorf("status = %q error = %v, want it cleared", m.status, m.statusErr)
	}
}

// The same error again starts a new timer, and the end of the old one does not clear it.
func TestErrorStatusAgainRestarts(t *testing.T) {
	m, _, calls := errModel(t)
	old := m.statusGen
	m, cmd := updateCmd(t, m, key("["))
	if len(*calls) != 2 || (*calls)[1] != (tickCall{errorStatusFor, m.statusGen}) || m.statusGen == old {
		t.Fatalf("timers = %v, gen %d -> %d, want a new timer", *calls, old, m.statusGen)
	}
	m = send(t, m, statusClearMsg{gen: old})
	if m.status == "" {
		t.Error("the old timer cleared the new error")
	}
	m = send(t, m, cmd())
	if m.status != "" {
		t.Errorf("status = %q, want it cleared by its own timer", m.status)
	}
}

// A newer status, an error or not, stays when the timer of the older error ends.
func TestErrorStatusNewerStays(t *testing.T) {
	for _, isErr := range []bool{false, true} {
		m, _, _ := errModel(t)
		old := m.statusGen
		m.setStatus("newer", isErr)
		m = send(t, m, statusClearMsg{gen: old})
		if m.status != "newer" || m.statusErr != isErr {
			t.Errorf("error = %v: status = %q, want the newer status", isErr, m.status)
		}
	}
}

// A status that is not an error starts a timer of statusFor, and the end of it clears the
// status.
func TestStatusClears(t *testing.T) {
	calls := recordTicks(t)
	m, cmd := updateCmd(t, taskWithDate(t), key("z")) // "this task has no sub-tasks"
	if m.status == "" || m.statusErr {
		t.Fatalf("status = %q error = %v, want a status that is not an error", m.status, m.statusErr)
	}
	if len(*calls) != 1 || (*calls)[0] != (tickCall{statusFor, m.statusGen}) {
		t.Fatalf("timers = %v, want one of %v for gen %d", *calls, statusFor, m.statusGen)
	}
	m = send(t, m, statusClearMsg{gen: m.statusGen - 1})
	if m.status == "" {
		t.Error("an older timer cleared the status")
	}
	m = send(t, m, cmd())
	if m.status != "" {
		t.Errorf("status = %q, want it cleared", m.status)
	}
}

// The countdown of a waiting delete sets its status again each second. The timer of an
// older status does not clear it.
func TestDeleteCountNotCleared(t *testing.T) {
	m := send(t, onRow(t, 1), key("delete"), key("enter"))
	if m.status == "" || !strings.Contains(plainKeys(m.status), "u to undo") {
		t.Fatalf("status = %q, want the countdown", m.status)
	}
	old := m.statusGen
	m = send(t, m, deleteTickMsg{n: m.laterN})
	if m.statusGen == old || !strings.Contains(plainKeys(m.status), "u to undo") {
		t.Fatalf("gen %d -> %d status = %q, want the countdown set again", old, m.statusGen, m.status)
	}
	m = send(t, m, statusClearMsg{gen: old})
	if !strings.Contains(plainKeys(m.status), "u to undo") {
		t.Errorf("status = %q, an older timer cleared the countdown", m.status)
	}
}

// A status stays while the tasks are not loaded (the task list shows a hint for an error)
// and while godoist quits.
func TestErrorStatusStays(t *testing.T) {
	for name, set := range map[string]func(*Model){
		"not loaded": func(m *Model) { m.loaded = false },
		"quitting":   func(m *Model) { m.quitting = true },
	} {
		m, _, _ := errModel(t)
		set(&m)
		m = send(t, m, statusClearMsg{gen: m.statusGen})
		if m.status == "" {
			t.Errorf("%s: the error was cleared", name)
		}
	}
	calls := recordTicks(t)
	m := taskWithDate(t)
	m.loaded = false
	fail := shareSavedMsg{err: errors.New("disk full")}
	updateCmd(t, m, fail)
	if len(*calls) != 0 {
		t.Errorf("timers = %v while the tasks are not loaded, want none", *calls)
	}
	m.loaded = true
	updateCmd(t, m, fail)
	if len(*calls) != 1 || (*calls)[0].d != errorStatusFor {
		t.Errorf("timers = %v for an error while the tasks are loaded, want one of %v", *calls, errorStatusFor)
	}
}

// A status that New set (a theme or queue error) gets its timer from Init, because it was
// set before the cached tasks made the model loaded.
func TestInitStartsStatusTimer(t *testing.T) {
	calls := recordTicks(t)
	m := testModel(t)
	m.setStatus("theme x not found", true)
	m.Init()
	if len(*calls) != 1 || (*calls)[0] != (tickCall{errorStatusFor, m.statusGen}) {
		t.Errorf("timers = %v, want one of %v for gen %d", *calls, errorStatusFor, m.statusGen)
	}
	m.loaded = false // no cache: the first sync starts the timer
	*calls = nil
	m.Init()
	if len(*calls) != 0 {
		t.Errorf("timers = %v while the tasks are not loaded, want none", *calls)
	}
}

// When the Quit dialog opens, quitting ends with the old status still there. The status
// gets its timer then.
func TestQuitDialogStartsStatusTimer(t *testing.T) {
	m := offlineModel(t)
	x := m.layout().mid.x + 10
	m = press(t, send(t, m, click(x, 2), release(x, 2)), "x") // a change waits in the queue
	if m.client.Queue().Len() != 1 {
		t.Fatalf("queue = %d, want a waiting change", m.client.Queue().Len())
	}
	calls := recordTicks(t)
	m.quitting, m.pending = true, 1
	m.setStatus(fmt.Sprintf(keyed("saving %d change(s) before quitting… ({ctrl+c} to force)"), 1), false) // the text of quit
	m = send(t, m, actionMsg{})                                                                           // the last write ended, with no new status
	if m.confirm == nil || m.quitting {
		t.Fatalf("confirm = %v quitting = %v, want the Quit dialog", m.confirm, m.quitting)
	}
	if len(*calls) != 1 || (*calls)[0] != (tickCall{statusFor, m.statusGen}) {
		t.Errorf("timers = %v, want one of %v for gen %d", *calls, statusFor, m.statusGen)
	}
}

// The hint of a mouse drag stays during the drag. When the drag ends, the status that is
// there gets its timer and goes.
func TestDragHintExpiresAfterDrag(t *testing.T) {
	calls := recordTicks(t)
	m := openWork(t)
	x := m.layout().mid.x + 10
	m = send(t, m, click(x, 2), motion(x, 3))
	if m.drag == nil || !m.drag.active || !strings.Contains(m.status, "moving") {
		t.Fatalf("drag = %+v status = %q, want a drag with its hint", m.drag, m.status)
	}
	if len(*calls) != 0 {
		t.Fatalf("timers = %v during the drag, want none", *calls)
	}
	m = send(t, m, statusClearMsg{gen: m.statusGen})
	if !strings.Contains(m.status, "moving") {
		t.Fatalf("status = %q, the drag hint was cleared during the drag", m.status)
	}
	m = send(t, m, release(x, 3))
	if m.drag != nil || m.status == "" { // the drop on a row cancels the move and says so
		t.Fatalf("drag = %+v status = %q, want the drag over and a status", m.drag, m.status)
	}
	if len(*calls) != 1 || (*calls)[0] != (tickCall{statusFor, m.statusGen}) {
		t.Fatalf("timers = %v, want one of %v for gen %d", *calls, statusFor, m.statusGen)
	}
	m = send(t, m, statusClearMsg{gen: m.statusGen})
	if m.status != "" {
		t.Errorf("status = %q, want it cleared", m.status)
	}
}

// A write that Todoist refuses (for example the move of > on a task) shows an error that
// goes after errorStatusFor.
func TestFailedWriteErrorClears(t *testing.T) {
	calls := recordTicks(t)
	m := send(t, onRow(t, 1), actionMsg{err: errors.New("Todoist: 400 bad request")})
	if !m.statusErr || !strings.Contains(m.status, "bad request") {
		t.Fatalf("status = %q error = %v, want the error", m.status, m.statusErr)
	}
	if len(*calls) != 1 || (*calls)[0] != (tickCall{errorStatusFor, m.statusGen}) {
		t.Fatalf("timers = %v, want one of %v for gen %d", *calls, errorStatusFor, m.statusGen)
	}
	m = send(t, m, statusClearMsg{gen: m.statusGen})
	if m.status != "" {
		t.Errorf("status = %q, want it cleared", m.status)
	}
}

// A status of work in progress (it ends with "…") and the hint of g stay until the work
// or the wait ends. The end of the filter clears its status.
func TestProgressStatusStays(t *testing.T) {
	calls := recordTicks(t)
	m, _ := updateCmd(t, taskWithDate(t), key("g"))
	if !m.gPrefix || len(*calls) != 0 {
		t.Fatalf("gPrefix = %v timers = %v, want the g hint and no timer", m.gPrefix, *calls)
	}
	m = send(t, m, statusClearMsg{gen: m.statusGen})
	if m.status != gotoHint {
		t.Errorf("status = %q, the timer cleared the g hint", m.status)
	}
	m = send(t, m, key("esc"))
	for _, s := range []string{"syncing…", filtering, "moving to #work…"} {
		m.setStatus(s, false)
		m, _ = updateCmd(t, m, statusClearMsg{gen: m.statusGen})
		if m.status != s {
			t.Errorf("status = %q, the timer cleared %q", m.status, s)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("timers = %v for statuses of work in progress, want none", *calls)
	}
	m.setStatus(filtering, false)
	m = send(t, m, filterMsg{query: "today"})
	if m.status != "" {
		t.Errorf("status = %q after the filter, want it cleared", m.status)
	}
}
