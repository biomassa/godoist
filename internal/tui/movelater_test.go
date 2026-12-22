package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/biomassa/godoist/internal/todoist"
)

// moveReq is one change that Todoist got: a Sync command, or a REST call.
type moveReq struct {
	kind string // the command type, or the method and the path
	args map[string]any
}

// ids returns the IDs of a reorder, in their order.
func (r moveReq) ids() []string {
	var out []string
	for _, key := range []string{"projects", "items", "sections"} {
		list, _ := r.args[key].([]any)
		for _, x := range list {
			out = append(out, x.(map[string]any)["id"].(string))
		}
	}
	return out
}

// moveServer is a Todoist that records the changes and accepts them, or refuses them
// with status.
func moveServer(t *testing.T, status int) (*todoist.Client, func() []moveReq) {
	t.Helper()
	// runAll runs the syncs too, and a sync saves the cache: keep it away from the user's.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var (
		mu  sync.Mutex
		got []moveReq
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		if r.URL.Path != "/sync" {
			var args map[string]any
			_ = json.Unmarshal(b, &args)
			got = append(got, moveReq{r.Method + " " + r.URL.Path, args})
			return
		}
		form, _ := url.ParseQuery(string(b))
		var cmds []struct {
			Type string         `json:"type"`
			UUID string         `json:"uuid"`
			Args map[string]any `json:"args"`
		}
		_ = json.Unmarshal([]byte(form.Get("commands")), &cmds)
		ok := map[string]string{}
		for _, c := range cmds {
			got = append(got, moveReq{c.Type, c.Args})
			ok[c.UUID] = "ok"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"sync_status": ok})
	}))
	t.Cleanup(srv.Close)
	c := todoist.New("tok")
	c.SetBaseURL(srv.URL)
	return c, func() []moveReq {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

// moveNowCmd ends the wait of the moves and returns the command of their write.
func moveNowCmd(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	nm, cmd := m.Update(moveNowMsg{gen: m.moves.gen})
	m = nm.(Model)
	if m.pending != 1 || !m.moves.sending {
		t.Fatalf("pending = %d sending = %v after the wait, want one write", m.pending, m.moves.sending)
	}
	return m, cmd
}

// withFourProjects has the top-level projects work, home, garden, and car, with the
// cursor on work.
func withFourProjects(t *testing.T) Model {
	t.Helper()
	m := testModel(t)
	m.st.Projects = append(m.st.Projects,
		todoist.Project{ID: "p2", Name: "home", Color: "teal", ChildOrder: 2},
		todoist.Project{ID: "p3", Name: "garden", Color: "teal", ChildOrder: 3},
		todoist.Project{ID: "p4", Name: "car", Color: "teal", ChildOrder: 4})
	m.applyState(m.st)
	return send(t, m, click(5, 8))
}

// withOrder returns st with the top-level projects in the order of ids.
func withOrder(st todoist.SyncState, ids ...string) todoist.SyncState {
	st = st.Clone()
	for i := range st.Projects {
		if n := slices.Index(ids, st.Projects[i].ID); n >= 0 {
			st.Projects[i].ChildOrder = n + 1
		}
	}
	return st
}

// Three ] in a row move the project three places. A sync that comes back after only the
// first move reached Todoist does not put the project back. The write after the wait has
// the order of all three moves.
func TestMovesSurviveEarlySync(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	if p := m.navProject(); p == nil || p.ID != "p1" {
		t.Fatalf("cursor is not on work: %+v", m.currentNav())
	}
	m = send(t, m, key("]"), key("]"), key("]"))
	want := []string{"p2", "p3", "p4", "p1"}
	if got := m.childProjects(""); !slices.Equal(got, want) {
		t.Fatalf("order after ] ] ] = %v, want %v", got, want)
	}
	m.syncSeq++
	m = send(t, m, syncMsg{st: withOrder(m.st, "p2", "p1", "p3", "p4"), seq: m.syncSeq})
	if got := m.childProjects(""); !slices.Equal(got, want) {
		t.Fatalf("order after an early sync = %v, want %v", got, want)
	}
	if p := m.navProject(); p == nil || p.ID != "p1" {
		t.Errorf("cursor = %+v, want it on work", m.currentNav())
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) != 1 || r[0].kind != "project_reorder" || !slices.Equal(r[0].ids(), want) {
		t.Errorf("requests = %+v, want one project_reorder of %v", r, want)
	}
}

// After the wait, one write sends the end order of the three moves. A sync that started
// before the write ended does not show. The next one does.
func TestMovesGoInOneWrite(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"), key("]"))
	if m.pending != 0 {
		t.Fatalf("pending = %d before the wait ended, want no write", m.pending)
	}
	old := m.moves.gen
	m = send(t, m, key("]"))
	m = send(t, m, moveNowMsg{gen: old}) // the wait of an older move
	if m.pending != 0 {
		t.Fatalf("pending = %d after an old wait, want no write", m.pending)
	}
	m, cmd := moveNowCmd(t, m)
	act := runCmd(t, cmd)
	r := got()
	if len(r) != 1 || r[0].kind != "project_reorder" || !slices.Equal(r[0].ids(), []string{"p2", "p3", "p4", "p1"}) {
		t.Fatalf("requests = %+v, want one project_reorder of [p2 p3 p4 p1]", r)
	}

	m.syncing, m.syncSeq = 1, 5 // sync 5 runs while the write ends
	m = send(t, m, act)
	if m.pending != 0 || m.moves.sending || m.status != "Moved project “work”" {
		t.Fatalf("pending = %d sending = %v status = %q, want the write done", m.pending, m.moves.sending, m.status)
	}
	stale := withOrder(m.st, "p2", "p1", "p3", "p4")
	stale.Projects[1].Name = "work2" // a change from elsewhere: the sync shows, the moves stay
	m = send(t, m, syncMsg{st: stale, seq: 5})
	want := []string{"p2", "p3", "p4", "p1"}
	if got := m.childProjects(""); !slices.Equal(got, want) || m.projects["p1"].Name != "work2" || len(m.moves.sent) != 1 {
		t.Fatalf("order = %v name = %q sent = %d after a stale sync, want %v, the new name, and the batch kept", got, m.projects["p1"].Name, len(m.moves.sent), want)
	}
	if m.syncSeq != 6 || m.syncing != 1 {
		t.Fatalf("syncSeq = %d syncing = %d, want a new sync after the stale one", m.syncSeq, m.syncing)
	}
	m = send(t, m, syncMsg{st: withOrder(m.st, want...), seq: 6})
	if got := m.childProjects(""); !slices.Equal(got, want) || len(m.moves.sent) != 0 {
		t.Errorf("order = %v sent = %d, want the order from Todoist and the batch gone", got, len(m.moves.sent))
	}
}

// taskRows has four tasks without dates at the top of work: alpha, beta, delta, eps.
// The cursor is on delta.
func taskRows(t *testing.T) Model {
	t.Helper()
	m := testModel(t)
	for i := range m.st.Tasks {
		m.st.Tasks[i].Due = nil
	}
	m.st.Tasks = append(m.st.Tasks,
		todoist.Task{ID: "t4", ProjectID: "p1", Content: "delta", Priority: 1, ChildOrder: 3},
		todoist.Task{ID: "t5", ProjectID: "p1", Content: "eps", Priority: 1, ChildOrder: 4})
	m.applyState(m.st)
	m = send(t, m, click(5, 8))
	x := m.layout().mid.x + 10
	m = send(t, m, click(x, 4), release(x, 4))
	if id := m.currentTaskID(); id != "t4" {
		t.Fatalf("cursor on %q, want delta", id)
	}
	return m
}

// > < > on a task makes one move to the end parent and one order of its new siblings.
func TestIndentsGoInOneWrite(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = send(t, m, key(">"), key("<"), key(">"))
	if got := rowNames(m); !strings.HasPrefix(got, "alpha beta delta^ eps ") {
		t.Fatalf("rows = %q, want delta under beta", got)
	}
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd))
	r := got()
	if len(r) != 2 || r[0].kind != "POST /tasks/t4/move" || r[0].args["parent_id"] != "t2" ||
		r[1].kind != "item_reorder" || !slices.Equal(r[1].ids(), []string{"t4"}) {
		t.Fatalf("requests = %+v, want one move of delta under beta and one order", r)
	}
	if m.status != "Indented “delta”" {
		t.Errorf("status = %q, want the status of the last move", m.status)
	}
}

// [ and ] that cancel out, then > < >, send the end place and the order under beta only.
func TestMixedTaskMovesGoInOneWrite(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = send(t, m, key("]"), key("["), key(">"), key("<"), key(">"))
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	if len(r) != 2 || r[0].kind != "POST /tasks/t4/move" || r[0].args["parent_id"] != "t2" ||
		r[1].kind != "item_reorder" || !slices.Equal(r[1].ids(), []string{"t4"}) {
		t.Fatalf("requests = %+v, want the move and the order under beta: the top did not change", r)
	}
}

// A move to the next section and back sends no move, only the order.
func TestMoveBackSendsNoMove(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = send(t, m, key("]"), key("]")) // past eps, into "urgent"
	if s := m.taskByID("t4").Section(); s != "s1" {
		t.Fatalf("section = %q, want urgent", s)
	}
	m = send(t, m, key("["))
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) != 1 || r[0].kind != "item_reorder" || !slices.Equal(r[0].ids(), []string{"t1", "t2", "t5", "t4"}) {
		t.Errorf("requests = %+v, want one order with delta at the end", r)
	}
}

// A wait that ends while a write runs sends right after that write.
func TestMovesWaitForTheRunningWrite(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"))
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, key("]"))
	nm, next := m.Update(moveNowMsg{gen: m.moves.gen})
	m = nm.(Model)
	if next != nil || m.pending != 1 || !m.moves.due {
		t.Fatalf("pending = %d due = %v, want the second write to wait", m.pending, m.moves.due)
	}
	nm, next = m.Update(runCmd(t, cmd))
	m = nm.(Model)
	if m.pending != 1 || !m.moves.sending {
		t.Fatalf("pending = %d sending = %v, want the second write to go", m.pending, m.moves.sending)
	}
	for _, msg := range runAll(t, next) {
		if _, ok := msg.(actionMsg); ok {
			m = send(t, m, msg)
		}
	}
	r := got()
	if len(r) != 2 || !slices.Equal(r[0].ids(), []string{"p2", "p1", "p3", "p4"}) || !slices.Equal(r[1].ids(), []string{"p2", "p3", "p1", "p4"}) {
		t.Errorf("requests = %+v, want two orders in turn", r)
	}
}

// runAll runs a command and the commands of a batch, and gives their messages. Batches
// with a timer must not go through it: a timer waits.
func runAll(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	b, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}
	var out []tea.Msg
	for _, c := range b {
		out = append(out, runAll(t, c)...)
	}
	return out
}

// q with waiting moves sends them, and godoist quits when the write ends.
func TestQuitSendsWaitingMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"))
	nm, cmd := m.Update(key("q"))
	m = nm.(Model)
	if !m.quitting || m.pending != 1 {
		t.Fatalf("quitting = %v pending = %d, want the moves sent before the quit", m.quitting, m.pending)
	}
	msgs := runAll(t, cmd)
	if r := got(); len(r) != 1 || !slices.Equal(r[0].ids(), []string{"p2", "p1", "p3", "p4"}) {
		t.Fatalf("requests = %+v, want the order", r)
	}
	nm, cmd = m.Update(msgs[0])
	if _, ok := runCmd(t, cmd).(tea.QuitMsg); !ok || nm.(Model).pending != 0 {
		t.Errorf("want a quit after the write")
	}
}

// A failed write shows its error and drops the moves made since. The next sync shows
// what Todoist has.
func TestFailedMovesShowTodoist(t *testing.T) {
	c, _ := moveServer(t, http.StatusForbidden)
	m := withFourProjects(t)
	m.client = c
	before := m.st
	m = send(t, m, key("]"))
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, key("]")) // made while the write runs
	m = send(t, m, runCmd(t, cmd))
	if !m.statusErr || m.moves.waiting() || m.moves.sending {
		t.Fatalf("status = %q waiting = %v sending = %v, want an error and no moves left", m.status, m.moves.waiting(), m.moves.sending)
	}
	m = send(t, m, syncMsg{st: before.Clone(), seq: m.syncSeq})
	if got := m.childProjects(""); !slices.Equal(got, []string{"p1", "p2", "p3", "p4"}) {
		t.Errorf("order = %v, want the order of Todoist", got)
	}
}

// cursorOn puts the cursor on the row of task id.
func cursorOn(t *testing.T, m Model, id string) Model {
	t.Helper()
	for i, r := range m.rows {
		if r.task != nil && r.task.ID == id && r.preview == "" {
			m.rowCur = i
			return m
		}
	}
	t.Fatalf("no row for %s: %s", id, rowNames(m))
	return m
}

// laneAct runs cmd and gives the result of the move write in it.
func laneAct(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	for _, msg := range runAll(t, cmd) {
		if a, ok := msg.(actionMsg); ok && a.lane {
			return msg
		}
	}
	t.Fatal("no move write")
	return nil
}

// u for a delete while a move write runs and newer moves wait for it: the screen keeps
// all moves, and the next write sends the order of both.
func TestUndoDeleteKeepsRunningMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t) // alpha beta delta eps
	m.client = c
	m.deleteLater("gamma", []hiddenItem{{hideTask, "t3"}}, func(context.Context) error { return nil })
	m = cursorOn(t, m, "t4")
	m = send(t, m, key("[")) // alpha delta beta eps
	m, w1 := moveNowCmd(t, m)
	m = send(t, m, key("[")) // delta alpha beta eps
	m = send(t, m, moveNowMsg{gen: m.moves.gen})
	m = send(t, m, key("u"))
	want := []string{"t4", "t1", "t2", "t5"}
	if got := m.groupIDs("p1", "", ""); !slices.Equal(got, want) || m.taskByID("t3") == nil {
		t.Fatalf("order = %v gamma shown = %v after u, want %v and gamma back", got, m.taskByID("t3") != nil, want)
	}
	nm, w2 := m.Update(runCmd(t, w1))
	m = send(t, nm.(Model), laneAct(t, w2))
	if r := got(); len(r) != 2 || !slices.Equal(r[1].ids(), want) {
		t.Errorf("requests = %+v, want the second order %v", r, want)
	}
}

// u for a delete with a waiting indent: the task stays under its new parent, and the
// write sends the indent.
func TestUndoDeleteKeepsWaitingMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m.deleteLater("gamma", []hiddenItem{{hideTask, "t3"}}, func(context.Context) error { return nil })
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">"), key("u"))
	if p := m.taskByID("t4").Parent(); p != "t2" || m.taskByID("t3") == nil || m.pending != 0 {
		t.Fatalf("parent = %q gamma shown = %v pending = %d, want delta under beta, gamma back, no write yet", p, m.taskByID("t3") != nil, m.pending)
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) == 0 || r[0].kind != "POST /tasks/t4/move" || r[0].args["parent_id"] != "t2" {
		t.Errorf("requests = %+v, want the indent", r)
	}
}

// A failed delete shows the items again, and the moves stay on the screen.
func TestFailedDeleteKeepsMoves(t *testing.T) {
	c, _ := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m.deleteLater("gamma", []hiddenItem{{hideTask, "t3"}}, func(context.Context) error { return errors.New("no") })
	m = cursorOn(t, m, "t4")
	m = send(t, m, key("["))
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd)) // the move went, no sync shows it yet
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = send(t, nm.(Model), runCmd(t, cmd))
	if got := m.groupIDs("p1", "", ""); !slices.Equal(got, []string{"t1", "t4", "t2", "t5"}) || m.taskByID("t3") == nil {
		t.Errorf("order = %v gamma shown = %v, want the move kept and gamma back", got, m.taskByID("t3") != nil)
	}
}

// delta is moved first, then its sub-task kid goes to the top level above it, and delta
// goes under kid. kid must leave delta in Todoist before delta goes under kid.
func TestMovesMakeNoCycle(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	kidParent := "t4"
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "t6", ProjectID: "p1", Content: "kid", Priority: 1, ChildOrder: 1, ParentID: &kidParent})
	m.applyState(m.st)
	m = cursorOn(t, m, "t4")
	m = send(t, m, key("]"), key("[")) // delta is first in the lane
	m = cursorOn(t, m, "t6")
	m = send(t, m, key("<"), key("[")) // kid at the top level, above delta
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">")) // delta under kid
	if p := m.taskByID("t4").Parent(); p != "t6" {
		t.Fatalf("delta parent = %q, want kid", p)
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	if len(r) < 2 || r[0].kind != "POST /tasks/t6/move" || r[0].args["project_id"] != "p1" ||
		r[1].kind != "POST /tasks/t4/move" || r[1].args["parent_id"] != "t6" {
		t.Errorf("requests = %+v, want kid to the top level first, then delta under kid", r)
	}
}

// The same for projects: home is under work in Todoist, and work goes under home.
func TestProjectMovesMakeNoCycle(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	work := "p1"
	m.st.Projects[2].ParentID = &work // home under work
	m.applyState(m.st)
	on := func(id string) {
		m.selectNav(func(n navItem) bool { return n.kind == vkProject && n.projectID == id })
	}
	on("p1")
	m = send(t, m, key("]"), key("[")) // work is first in the lane
	on("p2")
	m = send(t, m, key("<"), key("[")) // home at the top level, above work
	on("p1")
	m = send(t, m, key(">")) // work under home
	if p := m.projects["p1"].ParentID; p == nil || *p != "p2" {
		t.Fatalf("work parent = %v, want home", p)
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	if len(r) < 2 || r[0].kind != "project_move" || r[0].args["id"] != "p2" || r[0].args["parent_id"] != nil ||
		r[1].kind != "project_move" || r[1].args["id"] != "p1" || r[1].args["parent_id"] != "p2" {
		t.Errorf("requests = %+v, want home to the top level first, then work under home", r)
	}
}

// q while a move write runs and a newer move waits for it: the waiting move goes after
// the write, and godoist quits after that.
func TestQuitSendsDueMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"))
	m, w1 := moveNowCmd(t, m)
	m = send(t, m, key("]"))
	m = send(t, m, moveNowMsg{gen: m.moves.gen})
	nm, _ := m.Update(key("q"))
	m = nm.(Model)
	if !m.quitting || m.pending != 1 || !m.moves.due {
		t.Fatalf("quitting = %v pending = %d due = %v, want a wait for the write", m.quitting, m.pending, m.moves.due)
	}
	nm, w2 := m.Update(runCmd(t, w1))
	m = nm.(Model)
	if !m.quitting || m.pending != 1 {
		t.Fatalf("quitting = %v pending = %d, want the second write before the quit", m.quitting, m.pending)
	}
	_, cmd := m.Update(laneAct(t, w2))
	if _, ok := runCmd(t, cmd).(tea.QuitMsg); !ok {
		t.Error("want a quit after the second write")
	}
	if r := got(); len(r) != 2 || !slices.Equal(r[1].ids(), []string{"p2", "p3", "p1", "p4"}) {
		t.Errorf("requests = %+v, want two orders", r)
	}
}

// If the running write fails while godoist quits, it stays open and shows the error.
func TestQuitStaysOpenWhenMovesFail(t *testing.T) {
	c, _ := moveServer(t, http.StatusServiceUnavailable)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"))
	m, w1 := moveNowCmd(t, m)
	m = send(t, m, key("]"))
	m = send(t, m, moveNowMsg{gen: m.moves.gen})
	nm, _ := m.Update(key("q"))
	nm, cmd := nm.(Model).Update(runCmd(t, w1))
	m = nm.(Model)
	for _, msg := range runAll(t, cmd) {
		if _, ok := msg.(tea.QuitMsg); ok {
			t.Fatal("godoist quit after the failed write")
		}
	}
	if m.quitting || !m.statusErr {
		t.Errorf("quitting = %v status = %q, want open with the error", m.quitting, m.status)
	}
}

// A sync that comes back while the move write runs does not put the move back.
func TestSyncWhileMovesGo(t *testing.T) {
	c, _ := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	before := m.st
	m = send(t, m, key("]"))
	m, _ = moveNowCmd(t, m)
	m.syncSeq++
	m = send(t, m, syncMsg{st: before.Clone(), seq: m.syncSeq})
	if got := m.childProjects(""); !slices.Equal(got, []string{"p2", "p1", "p3", "p4"}) {
		t.Errorf("order = %v, want the move kept", got)
	}
}

// queueWith gives the client an offline queue that holds ops (JSON).
func queueWith(t *testing.T, c *todoist.Client, ops string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "queue.json")
	if err := os.WriteFile(p, []byte(`{"ops":[`+ops+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := todoist.OpenQueue(p)
	if err != nil {
		t.Fatal(err)
	}
	c.SetQueue(q)
}

// Online with changes left in the queue: the move write goes to Todoist, and the queued
// changes show without putting the projects back.
func TestQueueKeepsProjectMoves(t *testing.T) {
	c, _ := moveServer(t, http.StatusOK)
	queueWith(t, c, `{"uuid":"u1","kind":"command","type":"item_update","args":{"id":"t3","priority":4}}`)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"), key("]"))
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd))
	if got := m.childProjects(""); !slices.Equal(got, []string{"p2", "p3", "p1", "p4"}) || m.taskByID("t3").Priority != 4 {
		t.Errorf("order = %v priority = %d, want the moves and the queued change", got, m.taskByID("t3").Priority)
	}
}

// A move write that goes into the offline queue: the task stays where it moved, and the
// mark of a task added offline stays.
func TestMovesIntoQueue(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	queueWith(t, c, `{"uuid":"u1","kind":"quick","temp_id":"tmp-1","text":"new"}`)
	m := taskRows(t)
	m.client = c
	m.applyState(m.st)
	if !m.pendingIDs["tmp-1"] {
		t.Fatalf("pending = %v, want the added task marked", m.pendingIDs)
	}
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">"))
	m, cmd := moveNowCmd(t, m)
	act := runCmd(t, cmd).(actionMsg)
	if !act.queued || len(got()) != 0 || c.Queue().Len() != 3 {
		t.Fatalf("queued = %v requests = %d queue = %d, want the move and the order in the queue", act.queued, len(got()), c.Queue().Len())
	}
	m = send(t, m, act)
	if p := m.taskByID("t4").Parent(); p != "t2" || !m.pendingIDs["tmp-1"] || m.taskByID("tmp-1") == nil {
		t.Errorf("parent = %q pending = %v, want delta under beta and the added task marked", p, m.pendingIDs)
	}
}

// The first sync has number 1. A move write that ends before it comes back stays over it.
func TestFirstSyncHasNumberOne(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(todoist.New("tok"), "tok", Settings{})
	if m.syncSeq != 1 || m.syncing != 1 {
		t.Fatalf("syncSeq = %d syncing = %d, want the first sync counted", m.syncSeq, m.syncing)
	}
	m.pending, m.moves.sending, m.moves.sent = 1, true, []*moveBatch{{}}
	m = send(t, m, actionMsg{lane: true})
	m = send(t, m, syncMsg{st: todoist.SyncState{Token: "tok"}, seq: 1})
	if len(m.moves.sent) != 1 || m.syncSeq != 2 {
		t.Errorf("sent = %d syncSeq = %d, want the batch kept after sync 1 and a new sync", len(m.moves.sent), m.syncSeq)
	}
	if m = send(t, m, syncMsg{st: todoist.SyncState{Token: "tok"}, seq: 2}); len(m.moves.sent) != 0 {
		t.Errorf("sent = %d after sync 2, want the batch gone", len(m.moves.sent))
	}
}

// A move to another project after a waiting indent sends only the end place.
func TestMoveTaskJoinsTheLane(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">"))
	m.moveTask("t4", "inbox", "")
	if x := m.taskByID("t4"); x.ProjectID != "inbox" || x.Parent() != "" || m.pending != 0 {
		t.Fatalf("project = %q parent = %q pending = %d, want delta in the Inbox and no write yet", x.ProjectID, x.Parent(), m.pending)
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	if len(r) == 0 || r[0].kind != "POST /tasks/t4/move" || r[0].args["project_id"] != "inbox" {
		t.Fatalf("requests = %+v, want one move to the Inbox", r)
	}
	for _, x := range r[1:] {
		if strings.HasSuffix(x.kind, "/move") {
			t.Errorf("requests = %+v, want no other move", r)
		}
	}
}

// u right after a move puts the task back before anything goes: no move is sent.
func TestUndoMoveInTheWait(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m.moveTask("t4", "inbox", "")
	m = send(t, m, key("u"))
	if x := m.taskByID("t4"); x.ProjectID != "p1" || !m.moves.waiting() {
		t.Fatalf("project = %q waiting = %v, want delta back in work", x.ProjectID, m.moves.waiting())
	}
	if m = send(t, m, moveNowMsg{gen: m.moves.gen}); m.pending != 0 || m.moves.waiting() || len(got()) != 0 {
		t.Errorf("pending = %d requests = %+v, want nothing sent", m.pending, got())
	}
	if got := m.groupIDs("p1", "", ""); !slices.Equal(got, []string{"t1", "t2", "t4", "t5"}) {
		t.Errorf("order = %v, want delta at its old place", got)
	}
}

// A task added offline has its temporary ID on the screen while syncs wait. The move
// write uses the ID that Todoist gave it.
func TestMovesUseRealIDs(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	p := filepath.Join(t.TempDir(), "queue.json")
	if err := os.WriteFile(p, []byte(`{"ops":[],"temp":{"tmp-1":"real-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := todoist.OpenQueue(p)
	if err != nil {
		t.Fatal(err)
	}
	c.SetQueue(q)
	m := taskRows(t)
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "tmp-1", ProjectID: "p1", Content: "new", Priority: 1, ChildOrder: 5})
	m.applyState(m.st)
	m.client = c
	m = cursorOn(t, m, "tmp-1")
	m = send(t, m, key(">")) // under eps
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	if len(r) != 2 || r[0].kind != "POST /tasks/real-1/move" || !slices.Equal(r[1].ids(), []string{"real-1"}) {
		t.Errorf("requests = %+v, want the real ID", r)
	}
}

// A sub-task moves out of its parent, and then the parent is deleted. The sub-task must
// not go with the parent: Todoist still has it there until the move write.
func TestOutdentThenDeleteParent(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	kidParent := "t4"
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "t6", ProjectID: "p1", Content: "kid", Priority: 1, ChildOrder: 1, ParentID: &kidParent})
	m.applyState(m.st)
	m = cursorOn(t, m, "t6")
	m = send(t, m, key("<"))
	m.deleteLater("delta", []hiddenItem{{hideTask, "t4"}}, func(context.Context) error { return nil })
	if m.taskByID("t6") == nil {
		t.Fatal("kid went away with delta")
	}
	m.deleteLater("gamma", []hiddenItem{{hideTask, "t3"}}, func(context.Context) error { return nil })
	m = send(t, m, key("u")) // gamma back: the screen is built from m.st again
	if m.taskByID("t6") == nil || m.taskByID("t3") == nil || m.taskByID("t4") != nil {
		t.Fatalf("kid shown = %v gamma shown = %v, want both, and delta hidden", m.taskByID("t6") != nil, m.taskByID("t3") != nil)
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) == 0 || r[0].kind != "POST /tasks/t6/move" {
		t.Errorf("requests = %+v, want kid moved out of delta", r)
	}
}

// u of a move that went already sends the move back. A sub-task goes back under its parent.
func TestUndoMoveAfterTheWrite(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	kidParent := "t4"
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "t6", ProjectID: "p1", Content: "kid", Priority: 1, ChildOrder: 1, ParentID: &kidParent})
	m.applyState(m.st)
	m = cursorOn(t, m, "t6")
	m.moveTask("t6", "inbox", "")
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd))
	m = send(t, m, key("u"))
	if x := m.taskByID("t6"); x.Parent() != "t4" || x.ProjectID != "p1" {
		t.Fatalf("parent = %q project = %q, want kid back under delta", x.Parent(), x.ProjectID)
	}
	m, cmd = moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	var back bool
	for _, x := range r {
		back = back || x.kind == "POST /tasks/t6/move" && x.args["parent_id"] == "t4"
	}
	if !back {
		t.Errorf("requests = %+v, want kid moved back under delta", r)
	}
}

// sandbox keeps the cache and the state of a test away from the user's.
func sandbox(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
}

// withKid is taskRows with kid (t6) under delta (t4).
func withKid(t *testing.T, m Model) Model {
	t.Helper()
	p := "t4"
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "t6", ProjectID: "p1", Content: "kid", Priority: 1, ChildOrder: 1, ParentID: &p})
	m.applyState(m.st)
	return m
}

// kinds lists the kind of each request.
func kinds(r []moveReq) []string {
	out := make([]string, len(r))
	for i, x := range r {
		out[i] = x.kind
	}
	return out
}

// noDelete fails if a delete is in r.
func noDelete(t *testing.T, r []moveReq, when string) {
	t.Helper()
	for _, x := range r {
		if strings.HasPrefix(x.kind, "DELETE") {
			t.Fatalf("requests %s = %v, want no delete yet", when, kinds(r))
		}
	}
}

// outdentKidDeleteDelta moves kid out of delta (the move waits) and deletes delta (the
// delete waits).
func outdentKidDeleteDelta(t *testing.T, m Model) Model {
	t.Helper()
	m = cursorOn(t, m, "t6")
	m = send(t, m, key("<"))
	m = cursorOn(t, m, "t4")
	m = send(t, m, key("delete"), key("enter"))
	if m.taskByID("t6") == nil || m.taskByID("t4") != nil {
		t.Fatalf("rows = %s, want delta hidden and kid shown", rowNames(m))
	}
	return m
}

// The wait of a delete ends while a move out of it waits: the move goes first, and the
// delete goes after its write.
func TestDeleteWaitsForMovesTimer(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withKid(t, taskRows(t))
	m.client = c
	m = outdentKidDeleteDelta(t, m)
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = nm.(Model)
	act := laneAct(t, cmd)
	noDelete(t, got(), "with the move write")
	nm, cmd = m.Update(act)
	m = nm.(Model)
	for _, msg := range runAll(t, cmd) {
		if d, ok := msg.(deleteSentMsg); ok {
			m = send(t, m, d)
		}
	}
	r := kinds(got())
	if len(r) < 2 || r[0] != "POST /tasks/t6/move" || r[len(r)-1] != "DELETE /tasks/t4" {
		t.Errorf("requests = %v, want kid's move first and the delete of delta last", r)
	}
}

// q with a move out of a waiting delete: the delete goes after the move write, and the
// quit after the delete.
func TestDeleteWaitsForMovesQuit(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withKid(t, taskRows(t))
	m.client = c
	m = outdentKidDeleteDelta(t, m)
	nm, cmd := m.Update(key("q"))
	m = nm.(Model)
	if !m.quitting || m.pending != 1 {
		t.Fatalf("quitting = %v pending = %d, want only the move write", m.quitting, m.pending)
	}
	act := laneAct(t, cmd)
	noDelete(t, got(), "with the move write")
	nm, cmd = m.Update(act)
	m = nm.(Model)
	if m.pending != 1 || !m.quitting {
		t.Fatalf("pending = %d quitting = %v, want the delete counted before the quit", m.pending, m.quitting)
	}
	var quit bool
	for _, msg := range runAll(t, cmd) {
		if d, ok := msg.(deleteSentMsg); ok {
			nm, next := m.Update(d)
			m = nm.(Model)
			_, quit = runCmd(t, next).(tea.QuitMsg)
		}
	}
	r := kinds(got())
	if len(r) < 2 || r[0] != "POST /tasks/t6/move" || r[len(r)-1] != "DELETE /tasks/t4" || !quit {
		t.Errorf("requests = %v quit = %v, want the move, the delete, then the quit", r, quit)
	}
}

// The wait of a delete ends while a move write runs and the move out of it is due behind
// that write: the delete goes only after both writes.
func TestDeleteWaitsForDueMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withKid(t, taskRows(t))
	m.client = c
	m = cursorOn(t, m, "t5")
	m = send(t, m, key("["))
	m, w1 := moveNowCmd(t, m) // W1 runs
	m = outdentKidDeleteDelta(t, m)
	m = send(t, m, moveNowMsg{gen: m.moves.gen})
	if !m.moves.due {
		t.Fatal("want kid's move due behind W1")
	}
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = nm.(Model)
	if cmd != nil {
		t.Fatalf("want nothing to go when the wait of the delete ends, got %v", runAll(t, cmd))
	}
	nm, cmd = m.Update(runCmd(t, w1))
	m = nm.(Model)
	act := laneAct(t, cmd) // W2, alone
	noDelete(t, got(), "with W2")
	nm, cmd = m.Update(act)
	for _, msg := range runAll(t, cmd) {
		if d, ok := msg.(deleteSentMsg); ok {
			send(t, nm.(Model), d)
		}
	}
	r := kinds(got())
	if len(r) < 3 || r[len(r)-1] != "DELETE /tasks/t4" || !slices.Contains(r, "POST /tasks/t6/move") {
		t.Errorf("requests = %v, want W1, then kid's move, then the delete", r)
	}
}

// The wait of a delete ends while a move write runs and no move waits: the delete goes
// after that write, and the lane is free after it.
func TestDeleteWaitsForRunningMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t5")
	m = send(t, m, key("["))
	m, w1 := moveNowCmd(t, m)
	m = cursorOn(t, m, "t4")
	m = send(t, m, key("delete"), key("enter"))
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = nm.(Model)
	if cmd != nil || m.moves.due {
		t.Fatalf("due = %v, want nothing to go and nothing due", m.moves.due)
	}
	nm, cmd = m.Update(runCmd(t, w1))
	m = nm.(Model)
	for _, msg := range runAll(t, cmd) {
		if d, ok := msg.(deleteSentMsg); ok {
			m = send(t, m, d)
		}
	}
	r := kinds(got())
	if len(r) < 2 || r[len(r)-1] != "DELETE /tasks/t4" || slices.Index(r, "DELETE /tasks/t4") != len(r)-1 {
		t.Errorf("requests = %v, want the move write, then the delete", r)
	}
	if d := m.laterDeletes[m.laterN]; m.moves.busy() || d == nil || !d.done || d.send != nil {
		t.Errorf("busy = %v delete = %+v, want the lane free and the delete sent", m.moves.busy(), d)
	}
}

// If the move write before a delete fails, the delete does not go: the items show again.
func TestDeleteRestoredWhenMovesFail(t *testing.T) {
	c, got := moveServer(t, http.StatusServiceUnavailable)
	m := withKid(t, taskRows(t))
	m.client = c
	m = outdentKidDeleteDelta(t, m)
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = send(t, nm.(Model), laneAct(t, cmd))
	if len(m.laterDeletes) != 0 || m.taskByID("t4") == nil || !strings.Contains(m.status, "did not go") {
		t.Errorf("deletes = %d delta shown = %v status = %q, want the delete undone and said", len(m.laterDeletes), m.taskByID("t4") != nil, m.status)
	}
	if p := m.taskByID("t6").Parent(); p != "t4" {
		t.Errorf("kid parent = %q, want delta again: the move failed", p)
	}
	noDelete(t, got(), "after the failure")
}

// u of a delete that waits for the moves brings the items back, and nothing is deleted.
func TestUndoDeleteThatWaitsForMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withKid(t, taskRows(t))
	m.client = c
	m = outdentKidDeleteDelta(t, m)
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = nm.(Model)
	m = send(t, m, key("u"))
	nm, cmd = m.Update(laneAct(t, cmd))
	runAll(t, cmd)
	if m = nm.(Model); m.taskByID("t4") == nil || len(m.laterDeletes) != 0 {
		t.Errorf("delta shown = %v deletes = %d, want delta back", m.taskByID("t4") != nil, len(m.laterDeletes))
	}
	noDelete(t, got(), "after u")
}

// Delta is indented under beta, beta is deleted (delta goes with it), then u: delta is
// back under beta, and the indent goes.
func TestUndoDeleteKeepsHiddenMove(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">"))
	m = cursorOn(t, m, "t2")
	m = send(t, m, key("delete"), key("enter"), key("u"))
	if x := m.taskByID("t4"); x == nil || x.Parent() != "t2" {
		t.Fatalf("rows = %s, want delta under beta after u", rowNames(m))
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) == 0 || r[0].kind != "POST /tasks/t4/move" || r[0].args["parent_id"] != "t2" {
		t.Errorf("requests = %+v, want the indent", r)
	}
}

// A task moved into a subtree that is then deleted in the wait still moves first, so
// that Todoist deletes it with the subtree, as the screen showed.
func TestMoveIntoDeletedSubtreeGoes(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">")) // delta under beta
	m = cursorOn(t, m, "t2")
	m = send(t, m, key("delete"), key("enter"))
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) == 0 || r[0].kind != "POST /tasks/t4/move" {
		t.Errorf("requests = %v, want delta's move", kinds(r))
	}
}

// Offline, a rename with #Inbox moves the task on the screen at once, through the lane.
func TestOfflineRenameMoves(t *testing.T) {
	sandbox(t)
	m := offlineModel(t)
	m.targetID = "t2"
	cmd := m.rename("beta #Inbox", nil)
	if b := m.taskByID("t2"); b == nil || b.ProjectID != "inbox" {
		t.Fatalf("beta = %+v, want it in the Inbox", b)
	}
	m = send(t, m, runCmd(t, cmd().(tea.BatchMsg)[0]))
	if b := m.taskByID("t2"); b == nil || b.ProjectID != "inbox" {
		t.Errorf("beta = %+v after the rename write, want it in the Inbox", b)
	}
}

// A rename with #Inbox after a waiting indent: the lane sends the end place, the Inbox,
// and not the indent.
func TestRenameMoveUpdatesTheLane(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">"))
	m.targetID = "t4"
	m.rename("delta #Inbox", nil)
	_, cmd := m.Update(moveNowMsg{gen: m.moves.gen})
	laneAct(t, cmd)
	r := got()
	if len(r) == 0 || r[0].kind != "POST /tasks/t4/move" || r[0].args["project_id"] != "inbox" {
		t.Errorf("requests = %+v, want one move to the Inbox", r)
	}
}

// gamma, with a sub-task, leaves "urgent" with [. Then urgent is deleted: gamma and its
// sub-task stay.
func TestSectionCrossTakesSubtasks(t *testing.T) {
	m := taskRows(t)
	sec, par := "s1", "t3"
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "t7", ProjectID: "p1", SectionID: &sec, ParentID: &par, Content: "sub", Priority: 1, ChildOrder: 1})
	m.applyState(m.st)
	m = cursorOn(t, m, "t3")
	m = send(t, m, key("["))
	if m.taskByID("t7").Section() != "" {
		t.Fatalf("rows = %s, want the sub-task out of urgent", rowNames(m))
	}
	m.deleteLater("section “urgent”", []hiddenItem{{hideSection, "s1"}}, nil)
	if m.taskByID("t3") == nil || m.taskByID("t7") == nil {
		t.Errorf("rows = %s, want gamma and its sub-task shown", rowNames(m))
	}
}

// A task that a queued move took out of a section stays when the section is deleted.
func TestHiddenSetsSeeTheQueue(t *testing.T) {
	sandbox(t)
	c := todoist.New("tok")
	queueWith(t, c, `{"uuid":"u1","kind":"command","type":"item_move","args":{"id":"t3","project_id":"inbox"}}`)
	m := testModel(t)
	m.client = c
	m.applyState(m.st)
	m.deleteLater("section “urgent”", []hiddenItem{{hideSection, "s1"}}, nil)
	if m.taskByID("t3") == nil {
		t.Error("gamma is hidden with urgent, but the queue moved it out")
	}
}

// Offline with a change in the queue, a project move fails: the sidebar shows the old
// order at once.
func TestOfflineFailedMoveGoesBack(t *testing.T) {
	sandbox(t)
	m := offlineModel(t)
	x := m.layout().mid.x + 10
	m = press(t, send(t, m, click(x, 2), release(x, 2)), "x") // a completion waits in the queue
	m.st.Projects = append(m.st.Projects,
		todoist.Project{ID: "p2", Name: "home", Color: "teal", ChildOrder: 2},
		todoist.Project{ID: "p3", Name: "garden", Color: "teal", ChildOrder: 3})
	m.applyState(m.st)
	m = send(t, m, click(5, 8), key("]"))
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd))
	if got := m.childProjects(""); !m.statusErr || got[0] != "p1" {
		t.Errorf("status = %q order = %v, want an error and work first again", m.status, got)
	}
}

// A move to "later" and u in the wait send nothing.
func TestUndoMoveToSectionInWait(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m.moveTask("t4", "p1", "s2")
	m = send(t, m, key("u"), moveNowMsg{gen: m.moves.gen + 1})
	if r := got(); len(r) != 0 || m.pending != 0 {
		t.Errorf("requests = %v pending = %d, want nothing sent", kinds(r), m.pending)
	}
	if g := m.groupIDs("p1", "", ""); !slices.Equal(g, []string{"t1", "t2", "t4", "t5"}) {
		t.Errorf("order = %v, want delta at its old place", g)
	}
}

// A task added offline whose real ID came with a sync: the moves of its temporary ID go
// with the real ID, and the screen shows them on the synced task.
func TestMovesFollowRealIDs(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	p := filepath.Join(t.TempDir(), "queue.json")
	if err := os.WriteFile(p, []byte(`{"ops":[],"temp":{"tmp-1":"real-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := todoist.OpenQueue(p)
	if err != nil {
		t.Fatal(err)
	}
	c.SetQueue(q)
	m := taskRows(t)
	m.st.Tasks = append(m.st.Tasks, todoist.Task{ID: "tmp-1", ProjectID: "p1", Content: "new", Priority: 1, ChildOrder: 5})
	m.applyState(m.st)
	m.client = c
	m = cursorOn(t, m, "tmp-1")
	m = send(t, m, key(">")) // under eps
	synced := m.st.Clone()
	synced.Tasks[len(synced.Tasks)-1].ID = "real-1"
	m.syncSeq++
	m = send(t, m, syncMsg{st: synced, seq: m.syncSeq})
	if x := m.taskByID("real-1"); x == nil || x.Parent() != "t5" {
		t.Fatalf("rows = %s, want the new task under eps", rowNames(m))
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) == 0 || r[0].kind != "POST /tasks/real-1/move" {
		t.Errorf("requests = %v, want the move of real-1", kinds(r))
	}
}

// B: a task that a sync brings into a reordered group goes after the moved ones, and the
// order sends the whole group as the screen shows it.
func TestOrderSendsTheWholeGroup(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m = send(t, m, key("["))
	st := m.st.Clone()
	st.Tasks = append(st.Tasks, todoist.Task{ID: "t9", ProjectID: "p1", Content: "remote", Priority: 1, ChildOrder: 0})
	m.syncSeq++
	m = send(t, m, syncMsg{st: st, seq: m.syncSeq})
	want := []string{"t1", "t4", "t2", "t5", "t9"}
	if g := m.groupIDs("p1", "", ""); !slices.Equal(g, want) {
		t.Fatalf("order = %v, want %v", g, want)
	}
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	if r := got(); len(r) != 1 || !slices.Equal(r[0].ids(), want) {
		t.Errorf("requests = %+v, want one order of %v", r, want)
	}
}

// C: a task completed in this session, or one whose delete went, gets no move or order.
func TestGoneTasksAreNotSent(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	m = cursorOn(t, m, "t4")
	m = send(t, m, key(">")) // delta under beta
	m.doneLocal = map[string]localDone{"t4": {}}
	m = cursorOn(t, m, "t5")
	m = send(t, m, key("["))                                                         // eps above beta
	m.laterDeletes = map[int]*laterDelete{1: {hide: []hiddenItem{{hideTask, "t1"}}}} // alpha's delete went
	m, cmd := moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()
	if len(r) != 1 || !slices.Equal(r[0].ids(), []string{"t5", "t2"}) {
		t.Errorf("requests = %+v, want only the order of eps and beta", r)
	}
}

// D: an older sync after a label move does not show the old order, and the replica has
// the new order once the write ended.
func TestLabelOrderStays(t *testing.T) {
	c, _ := moveServer(t, http.StatusOK)
	m := testModel(t)
	m.client = c
	m.st.Labels = append(m.st.Labels, todoist.Label{ID: "l2", Name: "work", Order: 2})
	m.applyState(m.st)
	old := m.st.Clone()
	m = send(t, m, click(5, 12), key("["))
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd))
	if m.st.Labels[0].ID != "l2" {
		t.Fatalf("replica = %v, want work first after the write", m.st.Labels)
	}
	m = send(t, m, syncMsg{st: old, seq: m.syncSeq - 1}) // started before the write ended
	if m.snap.Labels[0].ID != "l2" {
		t.Errorf("labels = %v after an older sync, want work first", m.snap.Labels)
	}
}

// G: key repeat cannot put the write off for more than moveMaxWait: the deadline of the
// batch sends it, and an old deadline does nothing.
func TestMovesDeadline(t *testing.T) {
	c, _ := moveServer(t, http.StatusOK)
	m := withFourProjects(t)
	m.client = c
	m = send(t, m, key("]"))
	n := m.moves.batchN
	m = send(t, m, moveDeadlineMsg{n: n - 1})
	if m.pending != 0 {
		t.Fatal("an old deadline sent the moves")
	}
	m = send(t, m, key("]"), key("["), key("]")) // each one starts the short wait again
	if m = send(t, m, moveDeadlineMsg{n: n}); m.pending != 1 || !m.moves.sending {
		t.Errorf("pending = %d, want the write at the deadline", m.pending)
	}
}

// H: the order of the parent moves counts the sent batch. Sent: kid to the top, delta
// under kid. Waiting: kid under delta, delta to the top. Todoist will have delta under
// kid, so delta must go to the top first.
func TestTreeOrderCountsSentMoves(t *testing.T) {
	c, got := moveServer(t, http.StatusOK)
	m := withKid(t, taskRows(t))
	m.client = c
	kid, delta := m.taskByID("t6"), m.taskByID("t4")
	m.taskMoved(kid)
	kid.ParentID = nil
	m.taskMoved(delta)
	k := "t6"
	delta.ParentID = &k
	m.moveLater("")
	m, cmd := moveNowCmd(t, m)
	m = send(t, m, runCmd(t, cmd))
	before := len(got())
	kid, delta = m.taskByID("t6"), m.taskByID("t4")
	m.taskMoved(kid)
	d := "t4"
	kid.ParentID = &d
	m.taskMoved(delta)
	delta.ParentID = nil
	m.moveLater("")
	m, cmd = moveNowCmd(t, m)
	runCmd(t, cmd)
	r := got()[before:]
	if len(r) < 2 || r[0].kind != "POST /tasks/t4/move" || r[1].kind != "POST /tasks/t6/move" {
		t.Errorf("requests = %v, want delta to the top first", kinds(r))
	}
}

// A label write that fails does not stop the task moves, and does not undo a delete that
// waits for them.
func TestFailureIsPerChain(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(b))
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if strings.Contains(form.Get("commands"), "label_update_orders") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/sync" {
			var cmds []struct{ UUID string }
			_ = json.Unmarshal([]byte(form.Get("commands")), &cmds)
			ok := map[string]string{}
			for _, c := range cmds {
				ok[c.UUID] = "ok"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sync_status": ok})
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	c := todoist.New("tok")
	c.SetBaseURL(srv.URL)
	m := withKid(t, taskRows(t))
	m.client = c
	m.st.Labels = append(m.st.Labels, todoist.Label{ID: "l2", Name: "work", Order: 2})
	m.applyState(m.st)
	m = outdentKidDeleteDelta(t, m)
	m.labelsMoved()
	m.snap.Labels[0].Order, m.snap.Labels[1].Order = 2, 1
	m.moveLater("")
	nm, cmd := m.Update(deleteNowMsg{n: m.laterN})
	m = nm.(Model)
	nm, cmd = m.Update(laneAct(t, cmd))
	m = nm.(Model)
	runAll(t, cmd)
	if p := m.taskByID("t6").Parent(); p != "" || !slices.Contains(got, "DELETE /tasks/t4") {
		t.Errorf("kid parent = %q requests = %v, want kid moved and the delete sent", p, got)
	}
}

// Each move path gives the same screen as a rebuild from the replica with the lane over
// it, so that the screen shows what the lane sends.
func TestMovesMatchTheLane(t *testing.T) {
	same := func(t *testing.T, m Model, what string) {
		t.Helper()
		rows, nav := rowNames(m), navNames(m)
		r := m
		r.applyState(m.st)
		if rowNames(r) != rows || navNames(r) != nav {
			t.Errorf("%s: screen %q / %q, after a rebuild %q / %q", what, rows, nav, rowNames(r), navNames(r))
		}
	}
	m := withKid(t, taskRows(t))
	m = cursorOn(t, m, "t4")
	for _, k := range []string{"[", "]", "]", "]", ">", "<", "["} {
		m = send(t, m, key(k))
		same(t, m, "task "+k)
	}
	m = cursorOn(t, m, "t6")
	m = send(t, m, key("<"))
	same(t, m, "sub-task <")
	m.moveTask("t5", "p1", "s2")
	same(t, m, "moveTask")
	m.pick = &picker{taskIDs: []string{"t2", "t5"}}
	m.moveTo(pickItem{projectID: "inbox"})
	same(t, m, "moveTo")
	m = cursorOn(t, m, "t1")
	m.moveTask("t1", "inbox", "")
	m = send(t, m, key("u"))
	same(t, m, "undo of a move")

	p := withFourProjects(t)
	for _, k := range []string{"]", "]", ">", "<", "["} {
		p = send(t, p, key(k))
		same(t, p, "project "+k)
	}
	p.moveProjectUnder(p.projects["p1"], "p3")
	same(t, p, "project m")

	s := send(t, onHeader(t), key("]"))
	same(t, s, "section ]")

	n := notesModel(t)
	one, top := "t1", "t2"
	n.st.Tasks = append(n.st.Tasks,
		todoist.Task{ID: "n1", ProjectID: "p1", ParentID: &one, Content: "one", ChildOrder: 1},
		todoist.Task{ID: "n2", ProjectID: "p1", ParentID: &one, Content: "two", ChildOrder: 2})
	n.applyState(n.st)
	n.moveNoteUnder(n.taskByID("n2"), "n1")
	same(t, n, "note under")
	n.moveNoteTop(n.taskByID("n1"), top)
	same(t, n, "note top")

	l := testModel(t)
	l.st.Labels = append(l.st.Labels, todoist.Label{ID: "l2", Name: "work", Order: 2})
	l.applyState(l.st)
	l = send(t, l, click(5, 12), key("["))
	same(t, l, "label [")
	l = send(t, l, key("]"))
	same(t, l, "label ]")

	r := withKid(t, taskRows(t))
	r.targetID = "t6" // a sub-task, renamed into the Inbox
	r.rename("kid #Inbox", nil)
	same(t, r, "rename of a sub-task with #Inbox")
	r.targetID = "t5"
	r.rename("eps #Inbox", nil)
	same(t, r, "rename with #Inbox")

	c, _ := moveServer(t, http.StatusOK)
	w := withKid(t, taskRows(t))
	w.client = c
	w = cursorOn(t, w, "t6")
	w.moveTask("t6", "inbox", "")
	w, cmd := moveNowCmd(t, w)
	w = send(t, w, runCmd(t, cmd))
	w = send(t, w, key("u"))
	same(t, w, "undo after the write")
}

// sentToTodoist applies the moves and orders in reqs to st, as Todoist does: a task takes
// its sub-tasks along.
func sentToTodoist(t *testing.T, st todoist.SyncState, reqs []moveReq) todoist.SyncState {
	t.Helper()
	st = st.Clone()
	find := func(id string) *todoist.Task {
		for i := range st.Tasks {
			if st.Tasks[i].ID == id {
				return &st.Tasks[i]
			}
		}
		t.Fatalf("request for unknown task %q", id)
		return nil
	}
	str := func(v any) string { s, _ := v.(string); return s }
	var place func(x *todoist.Task, projectID string, sectionID *string)
	place = func(x *todoist.Task, projectID string, sectionID *string) {
		x.ProjectID, x.SectionID = projectID, sectionID
		for i := range st.Tasks {
			if k := &st.Tasks[i]; k.Parent() == x.ID {
				place(k, projectID, sectionID)
			}
		}
	}
	for _, r := range reqs {
		id := str(r.args["id"])
		switch {
		case strings.HasPrefix(r.kind, "POST /tasks/") && strings.HasSuffix(r.kind, "/move"):
			id = strings.TrimSuffix(strings.TrimPrefix(r.kind, "POST /tasks/"), "/move")
			fallthrough
		case r.kind == "item_move":
			x := find(id)
			switch {
			case str(r.args["parent_id"]) != "":
				p := find(str(r.args["parent_id"]))
				pid := p.ID
				x.ParentID = &pid
				place(x, p.ProjectID, p.SectionID)
			case str(r.args["section_id"]) != "":
				sid := str(r.args["section_id"])
				x.ParentID = nil
				for _, s := range st.Sections {
					if s.ID == sid {
						place(x, s.ProjectID, &sid)
					}
				}
			default:
				x.ParentID = nil
				place(x, str(r.args["project_id"]), nil)
			}
		case r.kind == "item_reorder":
			items, _ := r.args["items"].([]any)
			for _, it := range items {
				o := it.(map[string]any)
				find(str(o["id"])).ChildOrder = int(o["child_order"].(float64))
			}
		default:
			t.Fatalf("unexpected request %s", r.kind)
		}
	}
	return st
}

// Random task moves and undos in one wait: after each step the screen equals a rebuild,
// and at the end it equals Todoist after the write.
func TestRandomMovesMatchTheWrite(t *testing.T) {
	ids := []string{"t1", "t2", "t3", "t4", "t5", "t6"}
	keys := []string{"[", "]", ">", "<", "move", "u"}
	seeds := []int{1747, 2733, 2910} // seeds that found bugs
	for s := range 300 {
		seeds = append(seeds, s)
	}
	for _, seed := range seeds {
		c, got := moveServer(t, http.StatusOK)
		r := rand.New(rand.NewSource(int64(seed)))
		m := withKid(t, taskRows(t))
		m.client = c
		var log []string
		for range 8 {
			id, k := ids[r.Intn(len(ids))], keys[r.Intn(len(keys))]
			i := slices.IndexFunc(m.rows, func(row row) bool { return row.task != nil && row.task.ID == id && row.preview == "" })
			if i < 0 {
				continue
			}
			m.rowCur = i
			if k == "move" {
				dst, sec := []string{"inbox", "p1"}[r.Intn(2)], ""
				if dst == "p1" && r.Intn(2) == 0 {
					sec = "s1"
				}
				m.moveTask(id, dst, sec)
				log = append(log, "move "+id+" "+dst+"/"+sec)
			} else {
				m = send(t, m, key(k))
				log = append(log, k+" "+id)
			}
			x := m
			x.applyState(m.st)
			if rowNames(x) != rowNames(m) {
				t.Fatalf("seed %d after %v: screen %q, rebuild %q", seed, log, rowNames(m), rowNames(x))
			}
		}
		screen := rowNames(m)
		nm, cmd := m.Update(moveNowMsg{gen: m.moves.gen})
		if cmd != nil {
			send(t, nm.(Model), laneAct(t, cmd))
		}
		x := m
		x.moves = &moveLane{}
		x.applyState(sentToTodoist(t, m.st, got()))
		if rowNames(x) != screen {
			t.Fatalf("seed %d after %v: screen %q, Todoist after the write %q (sent %v)", seed, log, screen, rowNames(x), got())
		}
	}
}

// navNames lists the projects and the labels of the sidebar with their depth.
func navNames(m Model) string {
	var out []string
	for _, n := range m.nav {
		if n.projectID != "" || n.labelID != "" {
			out = append(out, strings.Repeat(">", n.depth)+n.name)
		}
	}
	return strings.Join(out, " ")
}

// A move keeps a change whose write still runs: the move does not rebuild the screen
// from the last sync, which does not have the new priority yet.
func TestMoveKeepsRunningChange(t *testing.T) {
	c, _ := moveServer(t, http.StatusOK)
	m := taskRows(t)
	m.client = c
	nm, _ := m.Update(key("1")) // the priority write runs
	m = nm.(Model)
	m = send(t, m, key("]"))
	if p := m.taskByID("t4").Priority; p != 4 || m.st.Tasks[len(m.st.Tasks)-2].Priority != 1 {
		t.Fatalf("priority = %d after a move, want 4 (the write still runs)", p)
	}
}
