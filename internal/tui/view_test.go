package tui

import (
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestView_DirtyAndDiagnostics(t *testing.T) {
	t.Parallel()

	s, err := session.New([]byte("=bogus(A1)\n"), session.Config{}) // unknown func → diagnostic
	require.NoError(t, err)
	m := New(s, nil, time.Now)
	assert.Contains(t, stripANSI(m.View()), "diagnostic")

	m = press(t, m, "enter")
	m.buffer = "9" // replace the formula with a literal
	m = press(t, m, "enter")
	assert.Contains(t, stripANSI(m.View()), "unsaved")
}

func TestView_ErrorCircAndLongValues(t *testing.T) {
	t.Parallel()

	// #REF!, #CIRC!, and a long literal exercise the error and clip styling.
	s, err := session.New([]byte("=Z99\t=A2+1\t1234567890\n=B1+1\t5\t6\n"), session.Config{})
	require.NoError(t, err)
	view := stripANSI(New(s, nil, time.Now).View())
	assert.Contains(t, view, "#REF!")
	assert.Contains(t, view, "#CIRC!")
	assert.Contains(t, view, "…") // clipped long value
}

// TestGridRow_NeverRenumbersAroundAHiddenRow pins the claim that the gutter
// marks a skip rather than closing it up: a hidden row leaves a gap in the row
// numbers, so what the terminal shows still addresses the same cells the file
// does. Renumbering would make every A1 reference a lie on screen.
func TestGridRow_NeverRenumbersAroundAHiddenRow(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, "#.hide\trows(range(2:2))\na\nb\nc\n")

	assert.Contains(t, m.gridRow(0), "1")
	assert.Contains(t, m.gridRow(2), "3", "row 3 keeps its number even with row 2 hidden")
}

// TestGutterStyle_MarksTheOneThingATerminalCannotShowByPosition pins why frozen
// rows are tinted at all: a pane that stays put while the rest scrolls has no
// counterpart in a printed grid, so the declaration would otherwise be
// invisible.
func TestGutterStyle_MarksTheOneThingATerminalCannotShowByPosition(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, "#.freeze\trows(count(1))\na\nb\n")

	assert.Equal(t, accent, m.gutterStyle(0).GetForeground(), "a frozen row's number stands out")
	assert.Equal(t, muted, m.gutterStyle(1).GetForeground(), "an ordinary one does not")
}

// TestCellStyle_TellsEachKindOfCell draws one cell of each kind, and one that is
// two: the cursor wins, then the error, the formula, the hidden cell and the
// header.
func TestCellStyle_TellsEachKindOfCell(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(
		t,
		"#.header\trows(count(1))\n#.hide\trows(range(2:2))\n#.hide\tcols(range(C:C))\nh\ti\tj\nx\ty\tz\na\t=A1\t=1/0\nb\tc\td\n",
	)
	require.Empty(t, m.state.Diagnostics)
	style := func(row, col int) lipgloss.Style { return m.cellStyle(row, col, m.computedAt(row, col)) }

	assert.True(t, style(0, 0).GetReverse(), "the cursor")
	assert.Equal(t, dataStyle().Bold(true), style(0, 1), "a header")
	assert.Equal(t, dataStyle().Faint(true), style(1, 0), "a cell of a hidden row")
	assert.Equal(t, dataStyle().Faint(true), style(3, 2), "a cell of a hidden column")
	assert.Equal(t, dataStyle().Foreground(tinted), style(2, 1), "a formula")
	assert.Equal(t, dataStyle().Foreground(flagged), style(2, 2), "an error of a formula in a hidden column")
	assert.Equal(t, dataStyle(), style(3, 0), "a value below the cursor")
	assert.Equal(t, dataStyle(), style(3, 1), "a value")
}

// TestView_FillsTheTerminal proves that chromeLines counts every line that is not
// a row: a sheet longer than the terminal takes all of it and no more.
func TestView_FillsTheTerminal(t *testing.T) {
	t.Parallel()

	m := resized(t, tallSheet(t, 50), 80, 20)
	assert.Equal(t, 20, lipgloss.Height(m.View()))
	assert.NotContains(t, m.View(), "diagnostic", "a sheet without findings shows no count")
}

// TestIsErrorValue_KnowsEachErrorOfTheEngine proves that each error value is drawn as an
// error, and that a text that only starts like one is not.
func TestIsErrorValue_KnowsEachErrorOfTheEngine(t *testing.T) {
	t.Parallel()

	for _, value := range []tsvsheet.ErrorValue{
		tsvsheet.ErrRef, tsvsheet.ErrValue, tsvsheet.ErrName, tsvsheet.ErrDiv, tsvsheet.ErrCirc, tsvsheet.ErrNA,
		tsvsheet.ErrNum, tsvsheet.ErrNull, tsvsheet.ErrSpill, tsvsheet.ErrImport, tsvsheet.ErrLimit,
	} {
		assert.True(t, isErrorValue(displayText(value)), string(value))
	}
	assert.False(t, isErrorValue("#1"))
}
