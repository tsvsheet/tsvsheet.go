package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// shownRows and shownCols are the 0-based rows and columns on the screen of a model.
func shownRows(m Model) []int { return m.rows().window(m.top) }
func shownCols(m Model) []int { return m.cols().window(m.left) }

// resized returns the model in a terminal of a size.
func resized(t *testing.T, m Model, width, height int) Model {
	t.Helper()
	next, cmd := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	require.Nil(t, cmd)
	return next.(Model)
}

func TestViewport_ScrollsToKeepCursorVisible(t *testing.T) {
	t.Parallel()

	m := tallSheet(t, 30)
	assert.Len(t, shownRows(m), 30, "before a resize the whole grid shows")

	// A height of 10 less 6 lines of chrome leaves 4 rows.
	m = resized(t, m, 40, 10)
	assert.Equal(t, []int{0, 1, 2, 3}, shownRows(m))

	for range 20 {
		m = press(t, m, "down")
	}
	assert.Equal(t, 20, m.row)
	assert.Equal(t, []int{17, 18, 19, 20}, shownRows(m))
	assert.Equal(t, 5, strings.Count(stripANSI(m.grid()), "\n")+1, "the column header and 4 rows")

	for range 25 {
		m = press(t, m, "up")
	}
	assert.Equal(t, []int{0, 1, 2, 3}, shownRows(m))
}

// TestViewport_ScrollsSideways proves that the cursor stays on screen in a wide sheet, and
// that no line is wider than the terminal.
func TestViewport_ScrollsSideways(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, strings.Repeat("x\t", 40)+"END\n")
	m = resized(t, m, 79, 20) // less 8 for the row numbers, and 9 for each column
	assert.Equal(t, []int{0, 1, 2, 3, 4, 5, 6}, shownCols(m))
	for range 40 {
		m = press(t, m, "right")
	}
	assert.Equal(t, []int{34, 35, 36, 37, 38, 39, 40}, shownCols(m))
	assert.Contains(t, m.grid(), "END")
	for line := range strings.SplitSeq(m.grid(), "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 79)
	}
}

func TestViewport_ShortSheetAndTinyWindow(t *testing.T) {
	t.Parallel()

	tiny := resized(t, tallSheet(t, 30), 3, 3)
	assert.Equal(t, []int{0}, shownRows(tiny), "one row shows in any terminal")
	assert.Equal(t, []int{0}, shownCols(tiny))

	short := resized(t, newModel(t), 80, 20)
	assert.Equal(t, []int{0, 1}, shownRows(short))
}

// TestViewport_AResizeLeavesNoGap proves that a larger terminal shows the rows above again.
func TestViewport_AResizeLeavesNoGap(t *testing.T) {
	t.Parallel()

	m := resized(t, tallSheet(t, 10), 40, 10)
	for range 9 {
		m = press(t, m, "down")
	}
	require.Equal(t, scrollOffset(6), m.top)
	assert.Equal(t, scrollOffset(2), resized(t, m, 40, 14).top)
	assert.Len(t, shownRows(resized(t, m, 40, 50)), 10)
}

// TestViewport_HiddenRowsTakeNoSpace proves that the window counts only the rows that it
// shows, and that the cursor steps over the hidden ones.
func TestViewport_HiddenRowsTakeNoSpace(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, "#.hide\trows(range(2:20))\n#.hide\tcols(range(B:B))\n"+strings.Repeat("v\tw\tx\n", 40))
	m = resized(t, m, 80, 10)
	assert.Equal(t, []int{0, 20, 21, 22}, shownRows(m))

	m = typed(t, m, "down", "right")
	assert.Equal(t, []int{20, 2}, []int{m.row, m.col})
	m = typed(t, m, "up", "left")
	assert.Equal(t, []int{0, 0}, []int{m.row, m.col})
}

// TestViewport_StartsOnAVisibleCell proves that the first cursor is not on a hidden cell.
func TestViewport_StartsOnAVisibleCell(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, "#.hide\trows(range(1:1))\n#.hide\tcols(range(A:A))\na\tb\nc\td\n")
	assert.Equal(t, []int{1, 1}, []int{m.row, m.col})
}
