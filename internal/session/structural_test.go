package session_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestInsertRow_GrowsAndDirties(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.InsertRow(tsvsheet.Address{Row: 1}))
	st := s.Snapshot()
	assert.Len(t, st.Source, 4) // 3 rows → 4
	assert.True(t, st.IsDirty)
}

func TestDeleteRow_Shrinks(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.DeleteRow(tsvsheet.Address{Row: 1}))
	assert.Len(t, s.Snapshot().Source, 2)
}

func TestInsertCol_Widens(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.InsertCol(tsvsheet.Address{Col: 1}))
	assert.Len(t, s.Snapshot().Source[0], 5) // 4 cols → 5
}

func TestDeleteCol_Narrows(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.DeleteCol(tsvsheet.Address{Col: 1}))
	assert.Len(t, s.Snapshot().Source[0], 3)
}

func TestFill_CopiesWithRebasedReferences(t *testing.T) {
	t.Parallel()

	// Fill D2 (=B2+C2) into D3: the copy rebases to that row's cells.
	s := newSession(t)
	d3 := tsvsheet.Address{Row: 2, Col: 3}
	require.NoError(t, s.Fill(tsvsheet.Address{Row: 1, Col: 3}, tsvsheet.Span{From: d3, To: d3}))
	st := s.Snapshot()
	assert.Equal(t, "=B3 + C3", st.Source[2][3])
	assert.Equal(t, "9", st.Computed[2][3]) // 4 + 5
	assert.True(t, st.IsDirty)
}

func TestDuplicateRow_AddsRebasedRow(t *testing.T) {
	t.Parallel()

	// Duplicating row 2 rebases the duplicate's formula and shifts the row
	// below it, exactly as the engine's insert does.
	s := newSession(t)
	require.NoError(t, s.DuplicateRow(tsvsheet.Address{Row: 1}))
	st := s.Snapshot()
	assert.Len(t, st.Source, 4)
	assert.Equal(t, "=B3 + C3", st.Source[2][3]) // the duplicate
	assert.Equal(t, "=B4 + C4", st.Source[3][3]) // the shifted original
	assert.Equal(t, "5", st.Computed[2][3])
	assert.True(t, st.IsDirty)
}

func TestDuplicateCol_AddsRebasedColumn(t *testing.T) {
	t.Parallel()

	// Duplicating column B: the duplicate carries B's literals, and the D
	// formulas' C references follow their shifted data.
	s := newSession(t)
	require.NoError(t, s.DuplicateCol(tsvsheet.Address{Col: 1}))
	st := s.Snapshot()
	assert.Len(t, st.Source[0], 5)
	assert.Equal(t, "2", st.Source[1][2])        // duplicated literal
	assert.Equal(t, "=B2 + D2", st.Source[1][4]) // C followed its data to D
	assert.Equal(t, "5", st.Computed[1][4])
	assert.True(t, st.IsDirty)
}

// TestStructuralEdit_ReportsWhatTheDocumentCannotHold proves that an edit is refused with an
// error when a row would then read as a comment. Without the edit language, the engine keeps
// the sheet and says nothing.
func TestStructuralEdit_ReportsWhatTheDocumentCannotHold(t *testing.T) {
	t.Parallel()

	const src = "a\t#.x\nb\t1\n"
	s, err := session.New([]byte(src), session.Config{})
	require.NoError(t, err)
	require.ErrorIs(t, s.DeleteCol(tsvsheet.Address{}), tsvsheet.ErrCommentCell)
	assert.Equal(t, src, string(s.Source()))
	assert.False(t, s.Snapshot().IsDirty)
}

// TestStructuralEdit_RefusesAnAddressOutsideTheAxes proves that no index from a request can
// reach the engine as a negative number.
func TestStructuralEdit_RefusesAnAddressOutsideTheAxes(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	outside := tsvsheet.Address{Row: -1, Col: -1}
	for name, edit := range map[string]func(tsvsheet.Address) error{
		"insert row": s.InsertRow, "delete row": s.DeleteRow, "duplicate row": s.DuplicateRow,
		"insert col": s.InsertCol, "delete col": s.DeleteCol, "duplicate col": s.DuplicateCol,
		"fill down": s.FillDown, "fill right": s.FillRight,
	} {
		assert.ErrorIs(t, edit(outside), tsvsheet.ErrEditsAddress, name)
	}
	assert.False(t, s.Snapshot().IsDirty)
}

// TestFillFromANeighbor proves the two fills of one cell, and that the first row and the
// first column have nothing to copy.
func TestFillFromANeighbor(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.FillDown(tsvsheet.Address{Col: 1}))
	require.NoError(t, s.FillRight(tsvsheet.Address{Row: 1}))
	assert.False(t, s.Snapshot().IsDirty)

	require.NoError(t, s.FillDown(tsvsheet.Address{Row: 2, Col: 1}))
	require.NoError(t, s.FillRight(tsvsheet.Address{Row: 1, Col: 1}))
	source := s.Snapshot().Source
	assert.Equal(t, source[1][0], source[1][1])
	assert.Equal(t, "2", source[2][1], "the fill copied the cell above before the second fill")
}
