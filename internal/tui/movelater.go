package tui

import (
	"context"
	"slices"
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/biomassa/godoist/internal/todoist"
)

// A move with [ ] > <, the m picker, a mouse drag, or u of a move changes the screen at
// once, but its write waits moveDelay. Each new move starts the wait again, but a batch
// waits moveMaxWait at most. Then one write sends the end result of the batch.
// Only one such write runs at a time.
// The lane keeps the places and the orders that the user wants, not only the screen. Each
// rebuild of the screen (a sync, an undo of a delete, the offline queue) puts them over
// the replica, until a sync that started after their write shows them.
// A delete waits for the moves before it, because a move can take an item out of it.

// moveDelay is how long a move waits for the next one.
const moveDelay = 500 * time.Millisecond

// moveMaxWait is how long the first move of a batch waits at most.
const moveMaxWait = 2 * time.Second

// taskPlace is where a task is: its project, its section, and its parent task.
type taskPlace struct{ project, section, parent string }

// placeOf returns the place of t. A sub-task has no section of its own.
func placeOf(t *todoist.Task) taskPlace {
	if t.Parent() != "" {
		return taskPlace{project: t.ProjectID, parent: t.Parent()}
	}
	return taskPlace{project: t.ProjectID, section: t.Section()}
}

// moveBatch holds the places and the orders that one write sends.
type moveBatch struct {
	tasks       map[string]taskPlace   // the wanted place of each moved task
	taskFirst   []string               // the moved tasks, in the order of their first move
	taskOrders  map[taskPlace][]string // the wanted order of each task group that a move changed
	taskGroups  []taskPlace            // the keys of taskOrders, in the order of their moves
	projects    map[string]string      // the wanted parent of each moved project ("" for the top level)
	projFirst   []string               // the moved projects, in the order of their first move
	projOrders  map[string][]string    // the wanted order of the sub-projects of a parent
	projGroups  []string               // the keys of projOrders, in their order
	secOrders   map[string][]string    // the wanted order of the sections of a project
	secProjects []string               // the keys of secOrders, in their order
	labelOrder  []string               // the wanted order of all labels, or nil
	status      string                 // the status of the last move, for the write

	done      bool // the write ended
	syncAfter int  // the last sync that may have started before the write ended
}

// laneKind is a part of a batch that has its own chain of requests.
type laneKind uint8

const (
	laneProjects laneKind = 1 << iota
	laneTasks
	laneSections
	laneLabels
)

// moveLane holds the batches of moves.
type moveLane struct {
	gen     int          // counts the moves: a moveNowMsg of an older move does nothing
	batchN  int          // counts the batches: a moveDeadlineMsg of an older batch does nothing
	wait    *moveBatch   // the moves that wait for their write, or nil
	sent    []*moveBatch // the batches that went, oldest first, until a sync shows them
	sending bool         // a write of the lane runs
	due     bool         // the wait ended while a write ran: the next write goes when it ends

	touched     []string // the tasks of the move that is made now
	touchedProj []string // the projects of the move that is made now
	touchedSec  []string // the projects whose sections the move that is made now orders
	touchedLab  bool     // the move that is made now orders the labels
	newBatch    bool     // the move that is made now started the batch
}

type (
	moveNowMsg      struct{ gen int } // the wait of move gen ended
	moveDeadlineMsg struct{ n int }   // batch n waited moveMaxWait
)

// waiting reports whether moves wait for their write.
func (l *moveLane) waiting() bool { return l.wait != nil }

// busy reports whether moves wait, go, or wait for a running write.
func (l *moveLane) busy() bool { return l.wait != nil || l.sending || l.due }

// batch returns the waiting batch, and makes it if there is none.
func (l *moveLane) batch() *moveBatch {
	if l.wait == nil {
		l.wait = &moveBatch{tasks: map[string]taskPlace{}, taskOrders: map[taskPlace][]string{},
			projects: map[string]string{}, projOrders: map[string][]string{}, secOrders: map[string][]string{}}
		l.batchN++
		l.newBatch = true
	}
	return l.wait
}

// taskMoved notes that task t moves now.
func (m *Model) taskMoved(t *todoist.Task) {
	b := m.moves.batch()
	if !slices.Contains(b.taskFirst, t.ID) {
		b.taskFirst = append(b.taskFirst, t.ID)
	}
	m.moves.touched = append(m.moves.touched, t.ID)
}

// projectMoved notes that project p moves now.
func (m *Model) projectMoved(p *todoist.Project) {
	b := m.moves.batch()
	if !slices.Contains(b.projFirst, p.ID) {
		b.projFirst = append(b.projFirst, p.ID)
	}
	m.moves.touchedProj = append(m.moves.touchedProj, p.ID)
}

// sectionsMoved notes that the sections of a project change their order now.
func (m *Model) sectionsMoved(projectID string) {
	m.moves.batch()
	m.moves.touchedSec = append(m.moves.touchedSec, projectID)
}

// labelsMoved notes that the labels change their order now.
func (m *Model) labelsMoved() {
	m.moves.batch()
	m.moves.touchedLab = true
}

// projectParent returns the parent of p, or "" for the top level.
func projectParent(p *todoist.Project) string {
	if p.ParentID == nil {
		return ""
	}
	return *p.ParentID
}

// moveLater keeps the places and the orders of the move that was made now, and starts
// the wait again. done is the status of the write.
func (m *Model) moveLater(done string) tea.Cmd {
	l := &m.moves
	b := l.batch()
	for _, id := range l.touched {
		if t := m.taskByID(id); t != nil {
			g := placeOf(t)
			b.tasks[id] = g
			b.setTaskOrder(g, m.groupIDs(g.project, g.section, g.parent))
		}
	}
	for _, id := range l.touchedProj {
		if p := m.projects[id]; p != nil {
			g := projectParent(p)
			b.projects[id] = g
			if !slices.Contains(b.projGroups, g) {
				b.projGroups = append(b.projGroups, g)
			}
			b.projOrders[g] = m.childProjects(g)
		}
	}
	for _, pid := range l.touchedSec {
		if !slices.Contains(b.secProjects, pid) {
			b.secProjects = append(b.secProjects, pid)
		}
		b.secOrders[pid] = m.projectSections(pid)
	}
	if l.touchedLab {
		b.labelOrder = m.labelOrder()
	}
	l.touched, l.touchedProj, l.touchedSec, l.touchedLab = nil, nil, nil, false
	l.gen++
	b.status = done
	gen := l.gen
	next := tea.Tick(moveDelay, func(time.Time) tea.Msg { return moveNowMsg{gen: gen} })
	if l.newBatch {
		l.newBatch = false
		n := l.batchN
		next = tea.Batch(next, tea.Tick(moveMaxWait, func(time.Time) tea.Msg { return moveDeadlineMsg{n: n} }))
	}
	return next
}

// setTaskOrder keeps the wanted order of task group g.
func (b *moveBatch) setTaskOrder(g taskPlace, ids []string) {
	if !slices.Contains(b.taskGroups, g) {
		b.taskGroups = append(b.taskGroups, g)
	}
	b.taskOrders[g] = ids
}

// moveNow sends the moves when the wait of the last move ends.
func (m Model) moveNow(msg moveNowMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.moves.gen {
		return m, nil // a newer move started the wait again
	}
	next := m.sendMoves()
	return m, next
}

// moveDeadline sends the moves when the batch waited moveMaxWait.
func (m Model) moveDeadline(msg moveDeadlineMsg) (tea.Model, tea.Cmd) {
	if msg.n != m.moves.batchN || !m.moves.waiting() {
		return m, nil // the batch went already
	}
	next := m.sendMoves()
	return m, next
}

// apply puts the places and the orders of the batches over v: the sent batches, and with
// wait also the waiting batch. IDs go through realID, for tasks added offline.
func (l *moveLane) apply(v *todoist.SyncState, realID func(string) string, wait bool) {
	for _, b := range l.sent {
		b.apply(v, realID)
	}
	if wait && l.wait != nil {
		l.wait.apply(v, realID)
	}
}

// apply puts the places and the orders of b over v. An item that is gone, or whose new
// parent, section, or project is gone, keeps its place. Sub-tasks of a moved task take
// its project and section. Group members that b does not list go after the listed ones.
func (b *moveBatch) apply(v *todoist.SyncState, realID func(string) string) {
	ti := map[string]int{}
	for i := range v.Tasks {
		ti[v.Tasks[i].ID] = i
	}
	pi, si := map[string]int{}, map[string]bool{}
	for i := range v.Projects {
		pi[v.Projects[i].ID] = i
	}
	for _, s := range v.Sections {
		si[s.ID] = true
	}
	key := func(id string) string { // the ID that v has: the temporary one or the real one
		if _, ok := ti[id]; ok || id == "" {
			return id
		}
		return realID(id)
	}
	var moved []int
	for _, id := range b.taskFirst {
		g, ok := b.tasks[id]
		i, there := ti[key(id)]
		if !ok || !there {
			continue
		}
		parent := key(g.parent)
		if _, ok := ti[parent]; parent != "" && !ok {
			continue
		}
		if _, ok := pi[g.project]; !ok || g.section != "" && !si[g.section] {
			continue
		}
		t := &v.Tasks[i]
		t.ProjectID, t.ParentID, t.SectionID = g.project, nil, nil
		if parent != "" {
			t.ParentID = &parent
		}
		if g.section != "" {
			sid := g.section
			t.SectionID = &sid
		}
		moved = append(moved, i)
	}
	// Sub-tasks have the project and the section of their parent.
	kids := map[string][]int{}
	for i := range v.Tasks {
		if p := v.Tasks[i].Parent(); p != "" {
			kids[p] = append(kids[p], i)
		}
	}
	for k := 0; k < len(moved); k++ {
		t := &v.Tasks[moved[k]]
		if p, ok := ti[t.Parent()]; ok {
			t.ProjectID, t.SectionID = v.Tasks[p].ProjectID, v.Tasks[p].SectionID
		}
		for _, c := range kids[t.ID] {
			if !slices.Contains(moved[k+1:], c) {
				moved = append(moved, c)
			}
		}
	}
	for _, g := range b.taskGroups {
		want := b.taskOrders[g]
		g.parent = key(g.parent)
		for n, id := range wantOrder(taskGroup(v, g, nil), want, realID) {
			v.Tasks[ti[id]].ChildOrder = n + 1
		}
	}

	for _, id := range b.projFirst {
		parent, ok := b.projects[id]
		i, there := pi[id]
		if _, pthere := pi[parent]; !ok || !there || parent != "" && !pthere {
			continue
		}
		v.Projects[i].ParentID = nil
		if parent != "" {
			v.Projects[i].ParentID = &parent
		}
	}
	for _, g := range b.projGroups {
		for n, id := range wantOrder(projectGroup(v, g), b.projOrders[g], realID) {
			v.Projects[pi[id]].ChildOrder = n + 1
		}
	}
	for _, pid := range b.secProjects {
		order := wantOrder(sectionGroup(v, pid), b.secOrders[pid], realID)
		for i := range v.Sections {
			if n := slices.Index(order, v.Sections[i].ID); n >= 0 {
				v.Sections[i].SectionOrder = n + 1
			}
		}
	}
	if b.labelOrder != nil {
		order := wantOrder(labelGroup(v), b.labelOrder, realID)
		for i := range v.Labels {
			v.Labels[i].Order = slices.Index(order, v.Labels[i].ID) + 1
		}
		sort.SliceStable(v.Labels, func(i, j int) bool { return v.Labels[i].Order < v.Labels[j].Order })
	}
}

// changed reports whether a group needs its order sent: it has a new member, or the
// members that it had are in another order. A member that only left needs nothing.
func changed(want, had []string) bool {
	kept := slices.DeleteFunc(slices.Clone(had), func(id string) bool { return !slices.Contains(want, id) })
	return len(kept) < len(want) || !slices.Equal(kept, want)
}

// wantOrder returns the members of a group: first the ones in want, in that order, and
// then the others in their order.
func wantOrder(members, want []string, realID func(string) string) []string {
	out := make([]string, 0, len(members))
	for _, id := range want {
		if !slices.Contains(members, id) {
			id = realID(id)
		}
		if slices.Contains(members, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, id := range members {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// taskGroup returns the tasks of v in group g in their order, without the gone ones.
func taskGroup(v *todoist.SyncState, g taskPlace, gone map[string]bool) []string {
	var ts []todoist.Task
	for i := range v.Tasks {
		if t := &v.Tasks[i]; !gone[t.ID] && placeOf(t) == g {
			ts = append(ts, *t)
		}
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].ChildOrder < ts[j].ChildOrder })
	ids := make([]string, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return ids
}

// projectGroup returns the sub-projects of parent in v in their order. The Inbox is not in it.
func projectGroup(v *todoist.SyncState, parent string) []string {
	var ps []todoist.Project
	for i := range v.Projects {
		if p := &v.Projects[i]; !p.InboxProject && !p.IsArchived && projectParent(p) == parent {
			ps = append(ps, *p)
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].ChildOrder < ps[j].ChildOrder })
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	return ids
}

// sectionGroup returns the sections of a project in v in their order.
func sectionGroup(v *todoist.SyncState, projectID string) []string {
	var ss []todoist.Section
	for _, s := range v.Sections {
		if s.ProjectID == projectID && !s.IsArchived {
			ss = append(ss, s)
		}
	}
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].SectionOrder < ss[j].SectionOrder })
	ids := make([]string, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	return ids
}

// labelGroup returns the labels of v in their order.
func labelGroup(v *todoist.SyncState) []string {
	ls := slices.Clone(v.Labels)
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].Order < ls[j].Order })
	ids := make([]string, len(ls))
	for i, x := range ls {
		ids[i] = x.ID
	}
	return ids
}

// laneView returns the replica with the offline queue and the sent batches over it, and
// with wait also the waiting batch. Without wait, it is what Todoist has or will have.
func (m Model) laneView(wait bool) todoist.SyncState {
	v := m.st.Clone()
	m.client.Queue().Overlay(&v)
	m.moves.apply(&v, m.client.RealID, wait)
	return v
}

// goneSets returns the tasks completed in this session, and the tasks, sections, and
// projects of the deletes that went. Todoist has none of them any more, but the replica
// can still have them.
func (m Model) goneSets(v *todoist.SyncState) map[hiddenKind]map[string]bool {
	sets := m.hiddenIn(v, func(d *laterDelete) bool { return d.send == nil })
	for id := range m.doneLocal {
		sets[hideTask][id] = true
	}
	return sets
}

// sendMoves sends the waiting batch in one write. It sends what the batch changes against
// what Todoist has or will have: the moves, and then each changed group in its whole
// wanted order. If a write of the lane runs, the batch goes when it ends. If nothing
// changes, nothing goes, and the deletes that wait for the moves go.
func (m *Model) sendMoves() tea.Cmd {
	l := &m.moves
	if !l.waiting() {
		return nil
	}
	if l.sending {
		l.due = true
		return nil
	}
	b := l.wait
	l.wait = nil
	l.batchN++ // the deadline of the batch does nothing now
	l.gen++
	client := m.client
	todo := m.laneView(false)
	want := m.laneView(false)
	b.apply(&want, client.RealID)
	gone := m.goneSets(&want)
	var fail laneKind
	var projectOps, taskOps, sectionOps, labelOps []func(context.Context) error

	// Projects: the moves in an order without loops, then the orders.
	parents, to := map[string]string{}, map[string]string{}
	for i := range todo.Projects {
		parents[todo.Projects[i].ID] = projectParent(&todo.Projects[i])
	}
	var moved []string
	for _, id := range b.projFirst {
		for i := range want.Projects {
			p := &want.Projects[i]
			if p.ID == id && !gone[hideProject][id] && !gone[hideProject][projectParent(p)] && projectParent(p) != parents[id] {
				moved = append(moved, id)
				to[id] = projectParent(p)
			}
		}
	}
	for _, id := range treeOrder(moved, to, parents) {
		parent := to[id]
		projectOps = append(projectOps, func(ctx context.Context) error { return client.MoveProject(ctx, id, parent) })
	}
	groups := slices.Clone(b.projGroups)
	for _, id := range moved {
		if !slices.Contains(groups, to[id]) {
			groups = append(groups, to[id])
		}
	}
	for _, g := range groups {
		order := slices.DeleteFunc(projectGroup(&want, g), func(id string) bool { return gone[hideProject][id] })
		if len(order) > 0 && changed(order, projectGroup(&todo, g)) {
			projectOps = append(projectOps, func(ctx context.Context) error { return client.ReorderProjects(ctx, order) })
		}
	}

	// Tasks: the same.
	wantAt := map[string]*todoist.Task{}
	for i := range want.Tasks {
		wantAt[want.Tasks[i].ID] = &want.Tasks[i]
	}
	parents, to, moved = map[string]string{}, map[string]string{}, nil
	todoAt := map[string]taskPlace{}
	for i := range todo.Tasks {
		parents[todo.Tasks[i].ID] = todo.Tasks[i].Parent()
		todoAt[todo.Tasks[i].ID] = placeOf(&todo.Tasks[i])
	}
	var taskGroups []taskPlace
	for _, id := range b.taskFirst {
		if wantAt[id] == nil {
			id = client.RealID(id)
		}
		t := wantAt[id]
		if t == nil || gone[hideTask][id] {
			continue
		}
		g := placeOf(t)
		if gone[hideTask][g.parent] || gone[hideSection][g.section] || gone[hideProject][g.project] {
			continue
		}
		if !slices.Contains(taskGroups, g) {
			taskGroups = append(taskGroups, g)
		}
		if g != todoAt[id] {
			moved = append(moved, id)
			to[id] = g.parent
		}
	}
	for _, id := range treeOrder(moved, to, parents) {
		t := wantAt[id]
		parent, projectID, sectionID := t.Parent(), t.ProjectID, t.Section()
		if parent != "" {
			taskOps = append(taskOps, func(ctx context.Context) error {
				return client.MoveToParent(ctx, client.RealID(id), client.RealID(parent))
			})
		} else {
			taskOps = append(taskOps, func(ctx context.Context) error {
				return client.Move(ctx, client.RealID(id), projectID, sectionID)
			})
		}
	}
	for _, g := range b.taskGroups {
		if wantAt[g.parent] == nil {
			g.parent = client.RealID(g.parent)
		}
		if !slices.Contains(taskGroups, g) {
			taskGroups = append(taskGroups, g)
		}
	}
	for _, g := range taskGroups {
		order := taskGroup(&want, g, gone[hideTask])
		if len(order) > 0 && changed(order, taskGroup(&todo, g, gone[hideTask])) {
			taskOps = append(taskOps, func(ctx context.Context) error {
				ids := make([]string, len(order))
				for k, id := range order {
					ids[k] = client.RealID(id)
				}
				return client.ReorderTasks(ctx, ids)
			})
		}
	}

	for _, pid := range b.secProjects {
		order := slices.DeleteFunc(sectionGroup(&want, pid), func(id string) bool { return gone[hideSection][id] })
		if len(order) > 0 && changed(order, sectionGroup(&todo, pid)) {
			sectionOps = append(sectionOps, func(ctx context.Context) error { return client.ReorderSections(ctx, order) })
		}
	}
	if b.labelOrder != nil {
		if order := labelGroup(&want); len(order) > 0 && !slices.Equal(order, labelGroup(&todo)) {
			labelOps = append(labelOps, func(ctx context.Context) error { return client.ReorderLabels(ctx, order) })
		}
	}

	if len(projectOps)+len(taskOps)+len(sectionOps)+len(labelOps) == 0 {
		return m.deletesAfterMoves() // nothing changes in Todoist
	}
	l.sent = append(l.sent, b)
	l.sending = true
	chains := []struct {
		kind laneKind
		ops  []func(context.Context) error
	}{{laneProjects, projectOps}, {laneTasks, taskOps}, {laneSections, sectionOps}, {laneLabels, labelOps}}
	write := m.simpleWrite(b.status, func(ctx context.Context) error {
		// The chains are separate: one that fails does not stop the others.
		var first error
		for _, c := range chains {
			for _, op := range c.ops {
				if err := op(ctx); err != nil {
					fail |= c.kind
					if first == nil {
						first = err
					}
					break
				}
			}
		}
		return first
	})
	return func() tea.Msg {
		act := write().(actionMsg)
		act.lane, act.laneFail = true, fail
		return act
	}
}

// movesSent ends a write of the lane. Its batch stays over the replica until a sync that
// started after now shows it. The parts that failed go away at once, and the screen shows
// the replica for them: offline, no sync comes to do it. If tasks or projects failed, the
// deletes that waited for them do not go: the tree in Todoist is not the one that the
// user saw. Then the next batch goes, or, if the lane has nothing more, the deletes.
func (m *Model) movesSent(act actionMsg) tea.Cmd {
	l := &m.moves
	l.sending = false
	if len(l.sent) == 0 {
		return nil
	}
	b := l.sent[len(l.sent)-1]
	b.done, b.syncAfter = true, m.syncSeq
	if b.labelOrder != nil && act.laneFail&laneLabels == 0 {
		// An incremental sync does not send the label order: the replica keeps it.
		for i := range m.st.Labels {
			m.st.Labels[i].Order = slices.Index(b.labelOrder, m.st.Labels[i].ID) + 1
		}
		sort.SliceStable(m.st.Labels, func(i, j int) bool { return m.st.Labels[i].Order < m.st.Labels[j].Order })
	}
	if f := act.laneFail; act.err != nil {
		// The waiting moves of the same kind were made on top of the failed ones: they go too.
		b.drop(f)
		if w := l.wait; w != nil {
			if w.drop(f); w.empty() {
				l.wait, l.due = nil, false
				l.gen++
				l.batchN++
			}
		}
		m.quitting = false // stay open, so that the user sees that the moves failed
		if f&(laneProjects|laneTasks) != 0 {
			for n, d := range m.laterDeletes {
				if d.afterMoves && d.send != nil {
					m.dropDeleteStep(n)
					delete(m.laterDeletes, n)
					m.setStatus(m.status+" · the delete of "+d.label+" did not go", true)
				}
			}
		}
		m.applyState(m.st)
	}
	if l.due {
		l.due = false
		if next := m.sendMoves(); next != nil {
			return next
		}
	}
	return m.deletesAfterMoves()
}

// drop forgets the parts of b in f.
func (b *moveBatch) drop(f laneKind) {
	if f&laneProjects != 0 {
		b.projects, b.projFirst, b.projOrders, b.projGroups = map[string]string{}, nil, map[string][]string{}, nil
	}
	if f&laneTasks != 0 {
		b.tasks, b.taskFirst, b.taskOrders, b.taskGroups = map[string]taskPlace{}, nil, map[taskPlace][]string{}, nil
	}
	if f&laneSections != 0 {
		b.secOrders, b.secProjects = map[string][]string{}, nil
	}
	if f&laneLabels != 0 {
		b.labelOrder = nil
	}
}

// empty reports whether b has nothing to send.
func (b *moveBatch) empty() bool {
	return len(b.taskFirst)+len(b.taskGroups)+len(b.projFirst)+len(b.projGroups)+len(b.secProjects) == 0 && b.labelOrder == nil
}

// deletesAfterMoves sends the deletes that wait for the moves, once the lane has nothing
// waiting or running.
func (m *Model) deletesAfterMoves() tea.Cmd {
	if m.moves.busy() {
		return nil
	}
	var cmds []tea.Cmd
	for n, d := range m.laterDeletes {
		if d.afterMoves {
			cmds = append(cmds, m.sendDelete(n))
		}
	}
	return tea.Batch(cmds...)
}

// confirmMoves forgets the sent batches that sync seq shows.
func (l *moveLane) confirmMoves(seq int) {
	l.sent = slices.DeleteFunc(l.sent, func(b *moveBatch) bool { return b.done && seq > b.syncAfter })
}

// treeOrder returns the moves ids in an order in which no move puts an item under one of
// its own sub-items. to has the new parent of each item, and parent has the parents in
// Todoist, which change as the moves go. If no move fits, the rest keep their order.
func treeOrder(ids []string, to, parent map[string]string) []string {
	ids = slices.Clone(ids)
	var out []string
	for len(ids) > 0 {
		i := slices.IndexFunc(ids, func(id string) bool { return !isBelow(to[id], id, parent) })
		if i < 0 {
			return append(out, ids...)
		}
		parent[ids[i]] = to[ids[i]]
		out = append(out, ids[i])
		ids = slices.Delete(ids, i, i+1)
	}
	return out
}

// isBelow reports whether x is id or an item below id.
func isBelow(x, id string, parent map[string]string) bool {
	for n := 0; x != "" && n <= len(parent); n++ { // n stops a loop in the data
		if x == id {
			return true
		}
		x = parent[x]
	}
	return false
}

// moveTasksLater moves tasks to the end of a project, or of a section if sectionID is not
// empty. Sub-tasks go along. The list changes at once, and the write waits for more moves.
func (m *Model) moveTasksLater(ids []string, projectID, sectionID, done string) tea.Cmd {
	for _, id := range ids {
		t := m.taskByID(id)
		if t == nil {
			continue
		}
		m.taskMoved(t)
		t.ParentID = nil
		t.ChildOrder = 1 << 20
		m.setSubtreePlace(id, projectID, sectionID)
	}
	m.buildNav()
	m.buildRows(false)
	return m.moveLater(done)
}

// putBack puts task t where w says, for the undo of a move. Sub-tasks go along. If the
// move did not go yet, t goes back to its place and its order in Todoist, and nothing is
// sent for it. Else it goes to the end of the place.
func (m *Model) putBack(t *todoist.Task, w taskWas) {
	back := taskPlace{project: w.projectID, section: w.sectionID}
	if w.parentID != "" {
		if p := m.taskByID(w.parentID); p != nil { // a sub-task goes where its parent is now
			w.projectID, w.sectionID = p.ProjectID, p.Section()
		}
		back = taskPlace{project: w.projectID, parent: w.parentID}
	}
	if b := m.moves.wait; b != nil && slices.Contains(b.taskFirst, t.ID) {
		todo := m.laneView(false)
		for i := range todo.Tasks {
			if x := &todo.Tasks[i]; x.ID == t.ID && placeOf(x) == back {
				delete(b.tasks, t.ID)
				b.taskFirst = slices.DeleteFunc(b.taskFirst, func(id string) bool { return id == t.ID })
				t.ParentID, t.ChildOrder = x.ParentID, x.ChildOrder
				m.setSubtreePlace(t.ID, w.projectID, w.sectionID)
				if _, ok := b.taskOrders[back]; ok { // an order that earlier keys kept: match the list now
					b.taskOrders[back] = m.groupIDs(back.project, back.section, back.parent)
				}
				return
			}
		}
	}
	m.taskMoved(t)
	t.ParentID = nil
	if w.parentID != "" {
		pid := w.parentID
		t.ParentID = &pid
	}
	t.ChildOrder = 1 << 20
	m.setSubtreePlace(t.ID, w.projectID, w.sectionID)
}

// labelOrder returns the IDs of the labels in their order.
func (m Model) labelOrder() []string {
	labels := slices.Clone(m.snap.Labels)
	sort.SliceStable(labels, func(i, j int) bool { return labels[i].Order < labels[j].Order })
	order := make([]string, len(labels))
	for i, x := range labels {
		order[i] = x.ID
	}
	return order
}
