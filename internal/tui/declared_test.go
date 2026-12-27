package tui

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestTUIHidesWhatTheSheetHides(t *testing.T) {
	t.Parallel()

	s, err := session.New([]byte(
		"#.hide\tcols(range(B:B))\n#.hide\trows(range(2:2))\nname\tscratch\ndrop\tx\nkeep\ty\n",
	), session.Config{})
	require.NoError(t, err)

	view := stripANSI(New(s, nil, time.Now).View())
	assert.Contains(t, view, "name")
	assert.NotContains(t, view, "scratch", "the hidden column is not drawn")
	assert.NotContains(t, view, "drop", "the hidden row is not drawn")
	assert.Contains(t, view, "⋯3", "and the gutter marks where rows were skipped")
}

func TestTUIRevealShowsWithoutUnhiding(t *testing.T) {
	t.Parallel()

	const src = "#.hide\tcols(range(B:B))\nname\tscratch\nwidget\tx\n"
	s, err := session.New([]byte(src), session.Config{})
	require.NoError(t, err)

	revealed := press(t, New(s, nil, time.Now), "v")
	assert.Contains(t, stripANSI(revealed.View()), "scratch")
	assert.Contains(t, stripANSI(revealed.View()), "Showing hidden")
	assert.Equal(t, src, string(s.Source()), "revealing never writes to the file")

	rehidden := press(t, revealed, "v")
	assert.NotContains(t, stripANSI(rehidden.View()), "scratch")
}

func TestTUIRevealSaysSoWhenThereIsNothingToReveal(t *testing.T) {
	t.Parallel()

	s, err := session.New([]byte("a\tb\n1\t2\n"), session.Config{})
	require.NoError(t, err)

	assert.Contains(t, stripANSI(press(t, New(s, nil, time.Now), "v").View()), "hides nothing")
}

func TestTUIMarksHeaderAndFrozenRows(t *testing.T) {
	t.Parallel()

	s, err := session.New([]byte(
		"#.header\trows(count(1))\n#.freeze\trows(count(1))\nname\tqty\nwidget\t3\n",
	), session.Config{})
	require.NoError(t, err)

	m := New(s, nil, time.Now)
	assert.True(t, m.headerRow(0))
	assert.True(t, m.frozenRow(0))
	assert.False(t, m.headerRow(1))
	assert.NotEmpty(t, stripANSI(m.View()))
}

func TestTUIRehidingRescuesTheCursor(t *testing.T) {
	t.Parallel()

	// Hidden rows 2-3 of 4: a cursor on row 2 moves down to the visible row 4.
	m, _ := modelOf(t, "#.hide\trows(range(2:3))\na\nb\nc\nd\n")
	m.isRevealing, m.row = true, 1
	assert.Equal(t, 3, m.toggleReveal().row)

	// Hidden rows 2-4 of 4: nothing below is visible, so it moves back to row 1.
	tail, _ := modelOf(t, "#.hide\trows(range(2:4))\na\nb\nc\nd\n")
	tail.isRevealing, tail.row = true, 3
	assert.Equal(t, 0, tail.toggleReveal().row)

	// The column axis behaves the same, including the fall back to the last
	// visible column when the cursor sits beyond every one of them.
	wide, _ := modelOf(t, "#.hide\tcols(range(B:C))\na\tb\tc\n")
	wide.isRevealing, wide.col = true, 2
	assert.Equal(t, 0, wide.toggleReveal().col)

	// A sheet that hides everything has no cell to show. The cursor goes to the first one,
	// and a movement leaves it there.
	nothing, _ := modelOf(t, "#.hide\trows(range(1:2))\n#.hide\tcols(range(A:B))\na\tb\nc\td\n")
	nothing.isRevealing, nothing.row, nothing.col = true, 1, 1
	nothing = typed(t, nothing.toggleReveal(), "down", "right")
	assert.Equal(t, []int{0, 0}, []int{nothing.row, nothing.col})
	assert.NotEmpty(t, nothing.View())
}

// TestToggleReveal_IsSessionStateAndNeverAnEdit pins that revealing hidden rows
// does not touch the file: the sheet still carries the view its author
// declared, so quitting after a reveal cannot silently rewrite the directive.
func TestToggleReveal_IsSessionStateAndNeverAnEdit(t *testing.T) {
	t.Parallel()

	const src = "#.hide\trows(range(2:2))\na\nb\nc\n"
	m, _ := modelOf(t, src)

	revealed := m.toggleReveal()
	assert.NotEqual(t, m.isRevealing, revealed.isRevealing, "the flag flipped")
	assert.Equal(t, src, string(revealed.session.Source()), "the file is byte-identical")
}
