package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/tsvsheet/go-tsvsheet"
)

// cellWidth is the fixed display width of a grid cell.
const cellWidth = 8

// cursorPos is a 0-based grid coordinate (row or column).
type cursorPos int

// displayText is a rendered fragment; displayInt a value shown in the grid.
type (
	displayText string
	displayInt  int
)

// The colors of the terminal grid: a monospace "ledger" look that matches the web UI.
const (
	accent  = lipgloss.Color("39")
	muted   = lipgloss.Color("245")
	tinted  = lipgloss.Color("179")
	flagged = lipgloss.Color("203")
	plain   = lipgloss.Color("252")
)

// ink is the style of text in one color.
func ink(color lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(color) }

// dataStyle is the style of a data cell.
func dataStyle() lipgloss.Style { return lipgloss.NewStyle().Align(lipgloss.Right).Width(cellWidth) }

// headStyle is the style of a column letter or a row number.
func headStyle(color lipgloss.Color) lipgloss.Style {
	return ink(color).Align(lipgloss.Center).Width(cellWidth)
}

// View implements tea.Model.
func (m Model) View() string {
	if m.isQuitting {
		return ""
	}
	sections := []string{m.titleBar(), m.formulaBar(), m.grid(), m.statusBar()}
	return strings.Join(sections, "\n") + "\n"
}

// titleBar renders the header line with the dirty indicator.
func (m Model) titleBar() string {
	state := "saved"
	if m.state.IsDirty {
		state = ink(tinted).Render("● unsaved")
	}
	return ink(accent).Bold(true).Render("tsvsheet") + "  " + state
}

// formulaBar shows the selected cell's address and its source (a literal or an
// =formula), reflecting the in-progress edit buffer while editing.
func (m Model) formulaBar() string {
	addr := tsvsheet.Address{Row: m.row, Col: m.col}.String()
	source := m.sourceAt(m.row, m.col)
	if m.mode == modeEdit {
		source = m.buffer + "▏"
	}
	return ink(plain).Render(addr+": ") + string(printable(displayText(source)))
}

// grid renders the visible slice of the computed sheet with column letters, row
// numbers, and the cursor highlight, scrolled vertically to keep the cursor on
// screen.
func (m Model) grid() string {
	window := m.rows().window(m.top)
	rows := make([]string, 0, len(window)+1)
	rows = append(rows, m.columnHeadings())
	for _, r := range window {
		rows = append(rows, m.gridRow(r))
	}
	return strings.Join(rows, "\n")
}

// columnHeadings renders the column-letter row, skipping hidden columns while
// keeping every other column's own letter — hiding column C leaves B beside D,
// because they are still B and D to every formula in the sheet.
func (m Model) columnHeadings() string {
	visible := m.cols().window(m.left)
	cells := make([]string, 0, len(visible)+1)
	cells = append(cells, headStyle(muted).Render(""))
	for _, c := range visible {
		cells = append(cells, headStyle(muted).Render(columnLabel(cursorPos(c))))
	}
	return strings.Join(cells, " ")
}

// gridRow renders one data row with its row number, which never renumbers: the
// gutter marks a skip rather than closing it up.
func (m Model) gridRow(row int) string {
	visible := m.cols().window(m.left)
	cells := make([]string, 0, len(visible)+1)
	cells = append(cells, m.gutterStyle(row).Render(string(m.rowLabel(row))))
	for _, c := range visible {
		cells = append(cells, m.renderCell(row, c))
	}
	return strings.Join(cells, " ")
}

// gutterStyle tints the row number of a frozen row, the one declaration a
// terminal cannot express by position: a pane that stays put while the rest
// scrolls has no counterpart in a printed grid.
func (m Model) gutterStyle(row int) lipgloss.Style {
	if m.frozenRow(row) {
		return headStyle(accent)
	}
	return headStyle(muted)
}

// renderCell styles one grid cell by its kind and cursor state.
func (m Model) renderCell(row, col int) string {
	value := m.computedAt(row, col)
	return m.cellStyle(row, col, value).Render(clip(displayText(value)))
}

// cellStyle selects the style for a cell: cursor, error, formula, or literal.
func (m Model) cellStyle(row, col int, value string) lipgloss.Style {
	if row == m.row && col == m.col {
		return dataStyle().Reverse(true)
	}
	if isErrorValue(displayText(value)) {
		return dataStyle().Foreground(flagged)
	}
	if strings.HasPrefix(m.sourceAt(row, col), "=") {
		return dataStyle().Foreground(tinted)
	}
	if m.state.View.HiddenRows[row+1] || m.state.View.HiddenCols[col+1] {
		return dataStyle().Faint(true) // only reachable while revealing
	}
	if m.headerRow(row) {
		return dataStyle().Bold(true)
	}
	return dataStyle()
}

// statusBar renders the mode hint and diagnostics count.
func (m Model) statusBar() string {
	line := string(printable(displayText(m.status)))
	if n := len(m.state.Diagnostics); n > 0 {
		line = ink(flagged).Render(itoa(displayInt(n))+" diagnostic(s)") + "  " + line
	}
	return ink(muted).MarginTop(1).Render(line)
}

// clip trims a value to the display width of a cell, so the grid stays aligned.
func clip(s displayText) string { return ansi.Truncate(string(printable(s)), cellWidth, "…") }

// isErrorValue reports whether a cell value is a spreadsheet error value.
func isErrorValue(value displayText) bool {
	switch tsvsheet.ErrorValue(value) {
	case tsvsheet.ErrRef, tsvsheet.ErrValue, tsvsheet.ErrName, tsvsheet.ErrDiv, tsvsheet.ErrCirc,
		tsvsheet.ErrNA, tsvsheet.ErrNum, tsvsheet.ErrNull, tsvsheet.ErrSpill, tsvsheet.ErrImport, tsvsheet.ErrLimit:
		return true
	default:
		return false
	}
}

// columnLabel converts a 0-based column index to spreadsheet letters.
func columnLabel(index cursorPos) string {
	label := ""
	for n := index + 1; n > 0; n = (n - 1) / 26 {
		label = string(rune('A'+(n-1)%26)) + label
	}
	return label
}

// itoa renders a non-negative int without importing strconv at each call site.
func itoa(n displayInt) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for ; n > 0; n /= 10 {
		digits = string(rune('0'+n%10)) + digits
	}
	return digits
}
