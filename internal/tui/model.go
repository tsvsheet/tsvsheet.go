// Package tui is the terminal frontend: a bubbletea model over the shared
// session.Session, editing the spreadsheet grid with the same capabilities as
// the browser editor — navigate cells, edit any cell (a value or an =formula),
// recompute, and save — driven by the one engine. The model holds no language
// semantics; every mutation goes through the session.
package tui

import (
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/refresh"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

// mode is the model's current input mode.
type mode int

const (
	modeNav  mode = iota // navigating the grid
	modeEdit             // editing the selected cell's source
)

// pending is what the last key asked the user to confirm. The same key again confirms it,
// and any other key drops it.
type pending int

const (
	pendingNothing   pending = iota
	pendingQuit              // quit without saving
	pendingOverwrite         // save over the changes of another program
)

// saveMode is the mode of a save after this question.
func (p pending) saveMode() session.SaveMode {
	switch p {
	case pendingOverwrite:
		return session.SaveForced
	case pendingNothing, pendingQuit:
	}
	return session.SaveChecked
}

// isQuit reports whether the key that quits confirms this question.
func (p pending) isQuit() bool {
	switch p {
	case pendingQuit:
		return true
	case pendingNothing, pendingOverwrite:
	}
	return false
}

// Model is the terminal spreadsheet, a tea.Model over a session.
type Model struct {
	session     *session.Session
	now         func() time.Time
	refresh     refresh.Next
	buffer      string
	status      string
	state       session.State
	row         int
	col         int
	viewHeight  int          // terminal height in rows (0 until the first resize)
	viewWidth   int          // terminal width in columns (0 until the first resize)
	top         scrollOffset // how many visible rows are scrolled off the top
	left        scrollOffset // how many visible columns are scrolled off the left
	mode        mode
	pending     pending
	isRevealing isRevealing
	isQuitting  bool
}

// New builds a model over a session, an auto-refresh cadence (nil disables the tick), and
// the clock that the cadence counts from. It takes an initial snapshot.
func New(s *session.Session, next refresh.Next, now func() time.Time) Model {
	return Model{session: s, refresh: next, now: now, status: helpNav}.withState(s.Snapshot())
}

// withState returns the model over a new read model, with the cursor on a cell that the
// grid shows.
func (m Model) withState(state session.State) Model {
	m.state = state
	return m.settled()
}

// tickMsg fires when the auto-refresh cadence is due.
type tickMsg time.Time

// tick schedules the next auto-refresh, or nil when the cadence is disabled or
// exhausted (an isnow schedule with no further occurrence).
func (m Model) tick() tea.Cmd {
	if m.refresh == nil {
		return nil
	}
	d := m.refresh(m.now())
	if d <= 0 {
		return nil
	}
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// helpNav and helpEdit are the mode hints.
const (
	helpNav  = "arrows/hjkl move · enter edit · ctrl+d/ctrl+r fill · D/C duplicate row/col · ctrl+s save · R refresh imports · q quit"
	helpEdit = "type a value or =formula · enter commit · esc cancel"
)

// The key names the update loop dispatches on.
const (
	keyEnter = "enter"
	keyEsc   = "esc"
	keyCtrlC = "ctrl+c"
	keyDown  = "down"
)

// editText is an in-progress cell edit buffer.
type editText string

// Init implements tea.Model; the state is already loaded, so it only arms the
// auto-refresh tick (if any).
func (m Model) Init() tea.Cmd { return m.tick() }

// Update implements tea.Model, dispatching key messages by mode and refreshing
// volatile cells on each tick (except mid-edit, so an in-progress edit is not
// disturbed); the tick re-arms itself.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		if m.mode == modeNav {
			m = m.withState(m.session.Recompute())
		}
		return m, m.tick()
	case tea.WindowSizeMsg:
		m.viewHeight, m.viewWidth = msg.Height, msg.Width
		return m.settled(), nil
	case tea.KeyMsg:
		if m.mode == modeEdit {
			return m.keyEdit(msg)
		}
		return m.keyNav(msg)
	}
	return m, nil
}

// edited applies a structural edit at the selection. It reports the edit, or why the
// session refused it.
func (m Model) edited(edit func(tsvsheet.Address) error, status string) Model {
	if err := edit(tsvsheet.Address{Row: m.row, Col: m.col}); err != nil {
		m.status = err.Error()
		return m
	}
	m.status = status
	return m.withState(m.session.Snapshot())
}

// toggleReveal shows or re-hides what the sheet's `#.hide` directives declare.
// Bound to v in navigation mode. It is session state and never an edit: the
// file is untouched, so the sheet still carries the view its author declared,
// and the cursor is pulled back onto a row that is actually rendered.
func (m Model) toggleReveal() Model {
	if !m.declaresHidden() {
		m.status = "This sheet hides nothing."
		return m
	}
	m.isRevealing = !m.isRevealing
	m.status = revealStatus(m.isRevealing)
	return m.settled()
}

// revealStatus names the state the toggle just moved to.
func revealStatus(isOn isRevealing) string {
	if isOn {
		return "Showing hidden rows and columns."
	}
	return "Hidden rows and columns are hidden again."
}

// refreshImports drops any cached content-typed imports and recomputes, so the
// next pass re-fetches. Bound to R in navigation mode; deliberately separate
// from the auto-refresh tick — imports never ride it (ADR 0006 §6).
func (m Model) refreshImports() Model {
	m.status = "Imports refreshed."
	return m.withState(m.session.RefreshImports())
}

// overwriteHint tells the user what the key that saves does after a conflict.
const overwriteHint = "Another program changed the file. Press ctrl+s again to replace its changes."

// saved writes the spreadsheet to its file, and reports the outcome. When another program
// changed the file, the same key again replaces those changes.
func (m Model) saved(confirming pending) Model {
	err := m.session.Save(confirming.saveMode())
	switch {
	case errors.Is(err, constants.ErrSaveConflict):
		m.pending, m.status = pendingOverwrite, overwriteHint
		return m
	case err != nil:
		m.status = err.Error()
		return m
	default:
		m.status = "Saved."
		return m.withState(m.session.Snapshot())
	}
}

// editBuffer applies a printable key or backspace to an edit buffer.
//
// The exhaustive exemption is deliberate and is the one case the linter's own
// rationale does not cover: tea.KeyType is bubbletea's enum, not ours, with 80+
// members that are overwhelmingly irrelevant to a text buffer. The rule exists
// so a newly added member of an OWNED enum cannot be silently absorbed by a
// default; a new key constant upstream is not a defect here, and enumerating
// every function and modifier key to say "ignore it" would bury the three that
// matter. An owned enum gets the cases written out — see proseState in
// internal/cli/man.go and structureOp in internal/serve/structure.go.
//
//nolint:exhaustive // third-party enum (tea.KeyType); default is the contract, see above
func editBuffer(buffer editText, key tea.KeyMsg) editText {
	switch key.Type {
	case tea.KeyBackspace:
		return trimLastRune(buffer)
	case tea.KeyRunes, tea.KeySpace:
		return buffer + editText(key.Runes)
	default:
		return buffer
	}
}

// trimLastRune drops the last rune of s.
func trimLastRune(s editText) editText {
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	return editText(runes[:len(runes)-1])
}
