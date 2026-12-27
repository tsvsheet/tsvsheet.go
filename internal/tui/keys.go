// Package tui's key handling: the navigation and editing keymaps, kept apart
// from the model's own state so a binding change never touches the state
// machine.
package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/tsvsheet/go-tsvsheet"
)

// keyNav handles navigation-mode keys: cursor movement and commands. Each key drops what
// the key before it asked to confirm, except the key that confirms it.
func (m Model) keyNav(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	confirming := m.pending
	m.pending = pendingNothing
	if moved, handled := m.move(key.String()); handled {
		return moved, nil
	}
	return m.command(key.String(), confirming)
}

// move applies a cursor movement, reporting whether the key was a movement. The cursor
// steps over hidden rows and columns.
func (m Model) move(key string) (Model, bool) {
	switch key {
	case "up", "k":
		m.row = m.rows().stepped(cursorPos(m.row), back)
	case keyDown, "j":
		m.row = m.rows().stepped(cursorPos(m.row), forward)
	case "left", "h":
		m.col = m.cols().stepped(cursorPos(m.col), back)
	case "right", "l":
		m.col = m.cols().stepped(cursorPos(m.col), forward)
	default:
		return m, false
	}
	return m.settled(), true
}

// command handles the non-movement navigation keys.
func (m Model) command(key string, confirming pending) (Model, tea.Cmd) {
	switch key {
	case keyEnter, "i":
		m.mode, m.buffer, m.status = modeEdit, m.sourceAt(m.row, m.col), helpEdit
		return m, nil
	case "ctrl+s":
		return m.saved(confirming), nil
	case "ctrl+d":
		return m.edited(m.session.FillDown, "Filled."), nil
	case "ctrl+r":
		return m.edited(m.session.FillRight, "Filled."), nil
	case "D":
		return m.edited(m.session.DuplicateRow, "Row duplicated."), nil
	case "C":
		return m.edited(m.session.DuplicateCol, "Column duplicated."), nil
	case "v":
		return m.toggleReveal(), nil
	case "R":
		return m.refreshImports(), nil
	case "q", keyCtrlC, keyEsc:
		return m.quit(confirming)
	default:
		return m, nil
	}
}

// quit exits, warning once when there are unsaved changes.
func (m Model) quit(confirming pending) (Model, tea.Cmd) {
	if m.state.IsDirty && !confirming.isQuit() {
		m.pending, m.status = pendingQuit, "Unsaved changes. Press q again to quit, or ctrl+s to save."
		return m, nil
	}
	m.isQuitting = true
	return m, tea.Quit
}

// keyEdit handles cell-edit keys.
func (m Model) keyEdit(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case keyEnter:
		return m.commit(), nil
	case keyEsc:
		return m.toNav(), nil
	default:
		m.buffer = string(editBuffer(editText(m.buffer), key))
		return m, nil
	}
}

// commit writes the buffer to the selected cell. A malformed formula keeps the
// model in edit mode (buffer preserved) and shows the error.
func (m Model) commit() Model {
	if err := m.session.SetCell(tsvsheet.Address{Row: m.row, Col: m.col}, m.buffer); err != nil {
		m.status = err.Error()
		return m
	}
	return m.toNav().withState(m.session.Snapshot())
}

// toNav returns to navigation mode without applying the buffer.
func (m Model) toNav() Model {
	m.mode, m.status = modeNav, helpNav
	return m
}
