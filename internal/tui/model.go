// Package tui implements the three-pane godoist terminal UI.
package tui

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/biomassa/godoist/internal/cache"
	"github.com/biomassa/godoist/internal/state"
	"github.com/biomassa/godoist/internal/todoist"
)

// Model is the state of the TUI.
type Model struct {
	client *todoist.Client
	token  string

	st       todoist.SyncState
	snap     todoist.Snapshot
	projects map[string]*todoist.Project
	sections map[string]*todoist.Section
	loaded   bool
	syncing  int  // 1 while a sync runs
	resync   bool // a sync was requested while one was running
	ui       state.State

	pending  int  // writes in flight
	quitting bool // the user quit. The program waits for the pending writes.

	width, height int
	focus         pane
	showHelp      bool
	helpOff       int  // the first line of the help on the screen
	gPrefix       bool // g was pushed: the next key is a jump key (goto.go)
	gPopup        bool // the box of the jump keys shows (goto.go)
	gSeq          int  // counts the g keys: a gotoPopupMsg of an older g does nothing
	detailOpen    bool // narrow terminals: details replace the task list

	nav            []navItem
	navCur, navOff int

	rows           []row
	rowCur, rowOff int

	detOff int // details pane scroll
	comCur int // selected comment in the details pane, -1 = none
	chkCur int // selected checkbox of the note in the reader, -1 = none

	filterQuery    string
	filterTasks    []todoist.Task
	focusFilterNav bool
	preFilterNav   string // navKey of the view before the filter view, for esc
	find           string
	targetID       string  // task that inputRename changes
	jumpTo         *string // a note for the cursor: a new sub-note (set by its write) or an opened one
	targetSection  string  // section that inputRenameSection changes
	targetProject  string  // project that inputRenameProject changes
	targetLabel    string  // label that inputRenameLabel changes

	// The text inputs are pointers: they are large (15 KB for a textarea), and Bubble Tea
	// copies the Model for each message and each method call.
	input      *lineInput      // bottom-bar input (find)
	dlg        *textarea.Model // dialog input (all other text inputs), nil while closed
	dlgDesc    *noteEditor     // description field of the task dialog, nil while closed
	dlgDescH   int             // the height of the description field
	fx         *taskFx         // the running completion animation, or nil (see fx.go)
	fxGen      int
	animations bool        // the config option "animations"
	comp       *completion // the #project, @label, /section list of the name field, or nil
	compHide   int         // see updateCompletion
	dlgField   int         // focused field of the task dialog: 0 name, 1 description
	inputMode  inputMode
	fieldDrag  fieldID   // the text field that a mouse drag selects in, or fieldNone
	dlgUndo    fieldUndo // the undo history of the name field of the dialog
	inputHint  string    // the placeholder of the find input in the bottom bar, with marked keys

	note *noteEditor // the inline markdown editor: descriptions, notes, and comments
	// discard is an editor that ctrl+q closed during an autosave: its old text goes back
	// when the autosave ends (editdiscard.go).
	discard *noteEditor
	pick    *picker

	confirm *confirmPrompt
	cal     *calDialog // date dialog

	completed        []todoist.Task // Completed view, last 30 days
	completedLoading bool
	selected         map[string]bool // multi-select: task IDs
	lastMark         string          // the task that s or a click marked last, for ranges
	menu             *ctxMenu        // right-click menu
	drag             *dragState      // task that the user drags with the mouse
	lastClick        clickInfo

	status    string
	statusErr bool
	statusGen int // counts the statuses set, so that an old timer does not clear a newer status
	// statusKeep is an end of status that a cut status still shows, such as the count of a
	// waiting delete: the status gets shorter before it.
	statusKeep string
	undos      []undoStep // the undo stack, newest last

	laterDeletes map[int]*laterDelete  // deletes that wait, so that u can undo them
	laterN       int                   // the number of the last delete
	moves        *moveLane             // the moves that wait for their write (movelater.go)
	closedTask   map[string]closedTask // the name and the project of each completed task that u can reopen

	// The completed sub-tasks that show under their open tasks (see donesubs.go).
	doneLocal   map[string]localDone       // completed in this session, not synced yet
	reopenLocal map[string]localDone       // reopened in this session, not synced yet
	doneKids    map[string][]*todoist.Task // open or completed task ID → its completed sub-tasks
	doneIn      map[string]bool            // the completed sub-tasks in doneKids
	parentNames map[string]string          // Completed view: names of tasks from Todoist
	parentAsked map[string]bool
	syncSeq     int // the number of syncs started
	stSeq       int // the number of the sync that m.st comes from (0: the cache)            // Completed view: names asked for

	notesMoved bool                    // this run wrote the local notebook settings to Todoist
	themes     *themePicker            // the open theme picker (T), or nil
	termDark   bool                    // the terminal background is dark (for the "todoist" theme)
	saveTheme  func(name string) error // saves a kept theme in the config file, or nil
	wantTheme  string                  // the theme to start with or the last kept one; a reload brings it back if its file was missing
	themeErr   string                  // the theme file error that the status shows, which a good reload clears
	listShare  float64                 // the share of the task list next to the details (see panes.go)
	shareGen   int                     // counts the border moves, for the pause before the save
	saveShare  func(float64) error     // saves the share in the config file, or nil
	paneDrag   bool                    // the mouse drags the border of the task list
	dragFrom   [2]int                  // the drag start: the mouse x and the list width
	offline    bool                    // the last sync could not reach Todoist
	pendingIDs map[string]bool         // tasks with a queued change that only Todoist can finish (⏳)

	md *mdCache
	fc *frameCache // the styled lines of the last frames and the wheel merge
}

// Settings are the saved settings that the TUI starts with, and the functions that save
// them. A nil function does not save.
type Settings struct {
	Theme         string  // the color theme (see ThemeNames)
	ListShare     float64 // the share of the task list next to the details pane, 0 for half
	Animations    bool    // the completion animation (config option "animations")
	SaveTheme     func(name string) error
	SaveListShare func(share float64) error
}

// New returns a Model. If a cache exists for the token, the first frame shows the cached data.
func New(client *todoist.Client, token string, set Settings) Model {
	ti := newLineInput()
	ti.CharLimit = 500
	m := Model{client: client, token: token, input: &ti, comCur: -1, chkCur: -1, md: newMDCache(), fc: newFrameCache(), moves: &moveLane{},
		termDark: true, saveTheme: set.SaveTheme, wantTheme: set.Theme, listShare: set.ListShare, saveShare: set.SaveListShare,
		animations: set.Animations}
	applyTheme(set.Theme, true)
	if set.Theme != "" && themeName != set.Theme {
		// The theme kept in the picker can be a theme file that is gone.
		m.setStatus("theme "+set.Theme+" not found, the theme is "+todoistTheme, true)
	}
	if themeLoadErr != nil {
		m.setThemeErr(themeLoadErr)
	}
	m.ui, _ = state.Load()
	m.syncing, m.syncSeq = 1, 1 // Init starts the first sync
	client.TrackDone()          // completed sub-tasks show under their open tasks
	// The offline queue keeps task changes while the computer is offline.
	if p, err := cache.QueuePath(token); err == nil {
		q, err := todoist.OpenQueue(p)
		if err != nil {
			m.setStatus(err.Error(), true)
		}
		client.SetQueue(q)
	}
	if st := cache.Load(token); st.Token != "" {
		m.applyState(st) // show the cached data at once. Init starts a sync.
	}
	return m
}

// Init starts the first sync, asks for the terminal background color, and starts the sync timer.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.syncCmd(1), tea.RequestBackgroundColor, autoSyncTick()}
	if m.statusShows() { // a status that New set, such as a theme or queue error
		cmds = append(cmds, m.statusTimer())
	}
	return tea.Batch(cmds...)
}

// statusTimer asks for the end of the status that shows now.
func (m Model) statusTimer() tea.Cmd {
	if m.statusErr {
		return statusTick(errorStatusFor, m.statusGen)
	}
	return statusTick(statusFor, m.statusGen)
}

// errorStatusFor is how long an error stays in the status line.
const errorStatusFor = 8 * time.Second

// statusFor is how long a status that is not an error stays in the status line.
const statusFor = 5 * time.Second

// statusTick asks for the statusClearMsg of status gen after d. Tests replace it.
var statusTick = func(d time.Duration, gen int) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return statusClearMsg{gen: gen} })
}

// statusClearMsg ends the wait of a status. gen is the statusGen of that status.
type statusClearMsg struct{ gen int }

func (m *Model) setStatus(s string, isErr bool) {
	m.status, m.statusErr, m.statusKeep = s, isErr, ""
	m.statusGen++
}

// setStatusKeep sets the status s, whose end keep stays on the screen if s is cut.
func (m *Model) setStatusKeep(s, keep string) {
	m.setStatus(s, false)
	m.statusKeep = keep
}

// Update handles a message. A wheel event less than one frame after the last frame shares
// the next frame with the events after it (see holdsWheel).
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	fc := m.fc
	if fc == nil {
		return m.updateAll(msg)
	}
	if _, ok := msg.(frameMsg); ok { // the frame of the held wheel events
		fc.frameDue, fc.held = false, false
		return m, nil
	}
	if fc.holdsWheel(msg) {
		nm, cmd := m.updateAll(msg)
		return nm, tea.Batch(cmd, fc.hold())
	}
	fc.held = false
	return m.updateAll(msg)
}

// updateAll handles a message. If the task under the cursor changes, the details pane goes
// back to the top.
func (m Model) updateAll(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.MouseMsg); ok && m.gPrefix { // a click between g and its key cancels g
		m.cancelGoto()
	}
	prev := m.currentTaskID()
	prevGen, prevShows := m.statusGen, m.statusShows()
	prevView := ""
	if cur := m.currentNav(); cur != nil {
		prevView = navKey(*cur)
	}
	nm, cmd := m.update(msg)
	mm := nm.(Model)
	if mm.currentTaskID() != prev {
		mm.detOff, mm.comCur, mm.chkCur = 0, -1, -1
	}
	if cur := mm.currentNav(); cur != nil && navKey(*cur) != prevView {
		if mm.clearSelection() {
			mm.setStatus("selection cleared", false)
		}
		if cur.kind == vkCompleted {
			cmd = tea.Batch(cmd, mm.loadCompleted())
		}
	}
	if _, ok := msg.(syncMsg); ok {
		mm.pruneSelection()
	}
	if mm.statusShows() && (mm.statusGen != prevGen || !prevShows) {
		cmd = tea.Batch(cmd, mm.statusTimer())
	}
	mm.fixScroll()
	return mm, cmd
}

// statusShows reports whether the status line shows a status that should go after
// statusFor or errorStatusFor. The status stays while the tasks are not loaded (the task
// list shows a hint for an error), while godoist quits, and while the mouse drags a task
// or a project (the status is the hint of the drag). It also stays while g waits for its
// second key, and while work runs: a status of work in progress ends with "…", and the end
// of the work replaces or clears it. When one of these ends and the status is still there,
// the timer starts then.
func (m Model) statusShows() bool {
	return m.status != "" && m.loaded && !m.quitting && (m.drag == nil || !m.drag.active) &&
		!m.gPrefix && !strings.HasSuffix(m.status, "…")
}

// update handles one message.
//
// Some commands change m when they are made (for example, write counts a pending write).
// The code makes such a command in a local variable before "return m, next". Go does not
// specify the order in which it evaluates the operands of a return statement.
func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.input != nil {
			m.input.SetWidth(max(10, m.width-4))
		}
		m.sizeDialog()
		return m, nil

	case statusClearMsg:
		if msg.gen == m.statusGen && m.statusShows() { // no newer status replaced it
			m.setStatus("", false)
		}
		return m, nil
	case clipStatusMsg:
		m.setStatus(string(msg), false)
		return m, nil
	case themeSavedMsg:
		return m.themeSaved(msg)
	case ThemeReloadMsg:
		return m.reloadTheme()
	case shareSaveMsg:
		return m.shareSave(msg)
	case shareSavedMsg:
		if msg.err != nil {
			m.setStatus("the pane width was not saved: "+msg.err.Error(), true)
		}
		return m, nil

	case tea.BackgroundColorMsg:
		m.termDark = msg.IsDark()
		if themeName != todoistTheme {
			return m, nil // a palette theme paints its own background
		}
		setTheme(msg.IsDark())
		r, g, b, _ := msg.RGBA()
		baseBg = fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
		themeGen++
		m.md.reset()
		if m.loaded {
			m.buildNav()
			m.buildRows(false)
		}
		return m, nil

	case autoSyncMsg:
		if m.syncing > 0 {
			return m, autoSyncTick()
		}
		next := tea.Batch(m.startSync(), autoSyncTick())
		return m, next

	case tea.FocusMsg:
		if m.syncing > 0 {
			return m, nil
		}
		next := m.startSync()
		return m, next

	case syncMsg:
		m.syncing = 0
		var cmds []tea.Cmd
		if m.resync {
			m.resync = false
			cmds = append(cmds, m.startSync())
		}
		if msg.err != nil {
			if todoist.IsOffline(msg.err) {
				m.offline = true // the status line shows it at the right
				if m.status == "syncing…" {
					m.setStatus("", false)
				}
			} else {
				m.setStatus("sync failed: "+msg.err.Error(), true)
			}
			return m, tea.Batch(cmds...)
		}
		m.offline = false
		m.stSeq = msg.seq
		m.moves.confirmMoves(msg.seq)
		m.dropSentDeletes(msg.seq)
		m.applyState(msg.st)
		if errs := m.client.Queue().TakeErrors(); len(errs) > 0 {
			m.setStatus("Todoist refused a change made offline: "+strings.Join(errs, " · "), true)
		}
		cmds = append(cmds, m.moveNotesModes())
		if m.status == "syncing…" { // the sync marker at the right now shows the time
			m.setStatus("", false)
		}
		if m.filterQuery != "" {
			cmds = append(cmds, m.runFilter(m.filterQuery))
		}
		return m, tea.Batch(cmds...)

	case filterMsg:
		if msg.err != nil {
			m.setStatus("filter failed: "+msg.err.Error()+" · see the examples in the dialog", true)
			if m.focusFilterNav && m.inputMode == inputNone && m.note == nil && m.pick == nil {
				// The dialog opens again with the query, so the user can correct it.
				m.focusFilterNav = false
				next := m.openDialog(inputQuery, msg.query)
				return m, next
			}
			return m, nil
		}
		if m.status == filtering {
			m.setStatus("", false)
		}
		m.filterQuery, m.filterTasks = msg.query, msg.tasks
		m.hideDeleted() // Todoist still has the tasks of a waiting delete
		m.buildNav()
		if m.focusFilterNav {
			if cur := m.currentNav(); cur != nil && cur.kind != vkFilter {
				m.preFilterNav = navKey(*cur)
			}
			m.selectNav(func(n navItem) bool { return n.kind == vkFilter })
			m.focus = paneTasks
			m.focusFilterNav = false
		}
		m.buildRows(false)
		return m, nil

	case deleteNowMsg:
		return m.deleteNow(msg)
	case deleteTickMsg:
		return m.deleteCount(msg)
	case deleteSentMsg:
		return m.deleteSent(msg)
	case moveNowMsg:
		return m.moveNow(msg)
	case moveDeadlineMsg:
		return m.moveDeadline(msg)

	case actionMsg:
		m.pending = max(0, m.pending-1)
		if msg.offline {
			m.offline = true
		}
		switch {
		case msg.err != nil:
			m.setStatus(msg.err.Error(), true)
		case msg.queued && m.offline: // online, the queue goes to Todoist with the next sync
			text := msg.text
			if text == "" {
				text = "Saved"
			}
			m.setStatus(text+" · offline", false)
		case msg.text != "":
			m.setStatus(msg.text, false)
		}
		var lane tea.Cmd // the next moves, or the deletes after them: pending counts them before the quit
		if msg.lane {
			lane = m.movesSent(msg)
		}
		if m.client.Queue().Len() > 0 {
			m.applyState(m.st) // show the queued changes. A sync cannot while offline.
		}
		if m.quitting && m.pending == 0 {
			return m.endQuit()
		}
		cmds := []tea.Cmd{lane, m.startSync()}
		if msg.err != nil && msg.retryMode != inputNone && m.inputMode == inputNone && m.note == nil && !m.quitting {
			cmds = append(cmds, m.openTaskDialog(msg.retryMode, msg.retryText, msg.retryDesc))
		}
		return m, tea.Batch(cmds...)

	case noteTickMsg:
		return m.noteTick(msg)

	case noteSavedMsg:
		return m.noteSaved(msg)

	case tea.PasteMsg:
		return m.paste(msg)
	case tea.ClipboardMsg: // the answer to ctrl+v: the system clipboard from the terminal
		return m.paste(tea.PasteMsg{Content: msg.Content})

	case completedMsg:
		m.completedLoading = false
		if msg.err != nil {
			m.setStatus("could not load completed tasks: "+msg.err.Error(), true)
			return m, nil
		}
		m.completed = msg.tasks
		if cur := m.currentNav(); cur != nil && cur.kind == vkCompleted {
			m.buildRows(false)
		}
		return m, m.fetchParentNames()

	case parentNamesMsg:
		if m.parentNames == nil {
			m.parentNames = map[string]string{}
		}
		maps.Copy(m.parentNames, msg)
		if m.inCompleted() {
			m.buildRows(false)
		}
		return m, nil

	case calSavedMsg:
		return m.calSaved(msg)

	case editorDoneMsg:
		return m.externalEditorDone(msg)

	case tea.MouseClickMsg:
		return m.mouseClick(msg.Mouse())
	case tea.MouseReleaseMsg:
		return m.mouseRelease(msg.Mouse())
	case tea.MouseMotionMsg:
		return m.mouseMotion(msg.Mouse())
	case tea.MouseWheelMsg:
		return m.mouseWheel(msg.Mouse())

	case gotoPopupMsg:
		m.gotoPopup(msg)
		return m, nil

	case fxTickMsg:
		return m.fxFrameMsg(msg)
	case tea.KeyPressMsg:
		m.dropGhosts() // a key acts on the list without the rows of the flying tasks
		if m.gPrefix && m.keysTaken() {
			m.cancelGoto() // a dialog opened since g: the key is for the dialog
		}
		switch {
		case m.quitting:
			if msg.String() == "ctrl+c" { // second ctrl+c: quit without waiting
				return m, tea.Quit
			}
			return m, nil
		case m.themes != nil:
			return m.updateThemePicker(msg)
		case m.cal != nil:
			return m.updateCalendar(msg)
		case m.menu != nil:
			return m.updateMenu(msg)
		case m.pick != nil:
			return m.updatePicker(msg)
		case m.note != nil:
			return m.updateNoteEditor(msg)
		case m.confirm != nil:
			return m.answerConfirm(msg.String())
		case m.inputMode != inputNone:
			return m.updateInput(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

// quit stops the program. If writes are pending, it waits for them first.
func (m Model) quit() (tea.Model, tea.Cmd) {
	// Moves and deletes that wait for u go now. The deletes wait for the moves: while
	// the lane is busy, flushDeletes only marks them.
	moves := m.sendMoves()
	flush := tea.Batch(moves, m.flushDeletes())
	if m.pending == 0 {
		return m.endQuit()
	}
	m.quitting = true
	m.setStatus(fmt.Sprintf(keyed("saving %d change(s) before quitting… ({ctrl+c} to force)"), m.pending), false)
	return m, flush
}

// endQuit quits when no write runs. If changes wait in the offline queue, a dialog asks
// first: the changes go to Todoist at the next start.
func (m Model) endQuit() (tea.Model, tea.Cmd) {
	m.quitting = false
	n := m.client.Queue().Len()
	if n == 0 {
		return m, tea.Quit
	}
	verb := "are"
	if n == 1 {
		verb = "is"
	}
	m.confirm = &confirmPrompt{title: "Quit?",
		text: plural(n, "change") + " " + verb + " not in Todoist yet. They go at the next start.",
		buttons: []confirmButton{
			{key: "q", label: "Quit", danger: true, run: func(*Model) tea.Cmd { return tea.Quit }},
			{key: "s", label: "Stay"},
		}}
	return m, nil
}
