package session_test

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

// memory is a store in memory. Its errors, when set, are what the next calls return.
type memory struct {
	loadErr error
	saveErr error
	onSave  func()
	data    []byte
}

func (m *memory) Load() ([]byte, error) { return m.data, m.loadErr }

func (m *memory) Save(data []byte) error {
	if m.onSave != nil {
		m.onSave()
	}
	if m.saveErr == nil {
		m.data = data
	}
	return m.saveErr
}

// storedSession returns a session over a sheet in memory, with one unsaved change.
func storedSession(t *testing.T) (*session.Session, *memory) {
	t.Helper()
	store := &memory{data: []byte("a\tb")} // no line end, so the text of the session differs
	s, err := session.New(store.data, session.Config{Store: store})
	require.NoError(t, err)
	require.NoError(t, s.SetCell(tsvsheet.Address{}, "mine"))
	return s, store
}

func TestSave_WritesTheSheetAndClearsTheChanges(t *testing.T) {
	t.Parallel()

	s, store := storedSession(t)
	require.True(t, s.Snapshot().IsDirty)
	require.NoError(t, s.Save(session.SaveChecked))
	assert.Equal(t, "mine\tb\n", string(store.data))
	assert.False(t, s.Snapshot().IsDirty)

	require.NoError(t, s.SetCell(tsvsheet.Address{}, "again"))
	require.NoError(t, s.Save(session.SaveChecked), "its own save is not a change of another program")
	assert.Equal(t, "again\tb\n", string(store.data))
}

// TestSave_RefusesToReplaceAnotherChange proves V2: the save of another program survives,
// until the user decides to replace it.
func TestSave_RefusesToReplaceAnotherChange(t *testing.T) {
	t.Parallel()

	s, store := storedSession(t)
	store.data = []byte("theirs\n")
	require.ErrorIs(t, s.Save(session.SaveChecked), constants.ErrSaveConflict)
	assert.Equal(t, "theirs\n", string(store.data))
	assert.True(t, s.Snapshot().IsDirty)

	require.NoError(t, s.Save(session.SaveForced))
	assert.Equal(t, "mine\tb\n", string(store.data))
	require.NoError(t, s.Save(session.SaveChecked))
}

func TestSave_CreatesASheetThatIsGone(t *testing.T) {
	t.Parallel()

	s, store := storedSession(t)
	store.data, store.loadErr = nil, fs.ErrNotExist
	require.NoError(t, s.Save(session.SaveChecked))
	assert.Equal(t, "mine\tb\n", string(store.data))
}

// TestSave_AFailureKeepsTheChanges proves V3 for each step that can fail.
func TestSave_AFailureKeepsTheChanges(t *testing.T) {
	t.Parallel()

	errBroken := errors.New("broken")
	s, store := storedSession(t)
	store.loadErr = errBroken
	require.ErrorIs(t, s.Save(session.SaveChecked), errBroken)
	assert.True(t, s.Snapshot().IsDirty)

	store.loadErr, store.saveErr = nil, errBroken
	require.ErrorIs(t, s.Save(session.SaveChecked), errBroken)
	assert.True(t, s.Snapshot().IsDirty)

	store.saveErr = nil
	require.NoError(t, s.Save(session.SaveChecked))
}

func TestSave_WithoutAStoreFails(t *testing.T) {
	t.Parallel()

	assert.ErrorIs(t, newSession(t).Save(session.SaveForced), tsvsheet.ErrWriteFile)
}

// TestSave_AnEditDuringASaveStaysUnsaved proves V1. The edit starts while the store writes,
// and ends after the save. It is not in the saved text, so it has to count as unsaved.
func TestSave_AnEditDuringASaveStaysUnsaved(t *testing.T) {
	t.Parallel()

	s, store := storedSession(t)
	edited := make(chan error, 1)
	store.onSave = func() {
		started := make(chan struct{})
		go func() {
			close(started)
			edited <- s.SetCell(tsvsheet.Address{Col: 1}, "late")
		}()
		<-started
	}
	require.NoError(t, s.Save(session.SaveChecked))
	require.NoError(t, <-edited)
	assert.Equal(t, "mine\tb\n", string(store.data))
	assert.True(t, s.Snapshot().IsDirty)
}

// TestIsDirty_ComparesTheText proves that only a sheet that differs from the stored one has
// unsaved changes. An edit without an effect does not count, and an edit that puts the old
// text back removes the mark.
func TestIsDirty_ComparesTheText(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	first := tsvsheet.Address{}
	old := s.Snapshot().Source[0][0]
	require.NoError(t, s.SetCell(first, old))
	require.NoError(t, s.DeleteRow(tsvsheet.Address{Row: 99}))
	assert.False(t, s.Snapshot().IsDirty)

	require.NoError(t, s.SetCell(first, "9"))
	assert.True(t, s.Snapshot().IsDirty)
	require.NoError(t, s.SetCell(first, old))
	assert.False(t, s.Snapshot().IsDirty)
}

// TestIsDirty_ComparesWithTheSheetAsTheSessionWritesIt proves that the comparison is with the
// text that the session itself would write. A file without a last line end is not a change.
func TestIsDirty_ComparesWithTheSheetAsTheSessionWritesIt(t *testing.T) {
	t.Parallel()

	s, _ := storedSession(t)
	require.NoError(t, s.SetCell(tsvsheet.Address{}, "a"))
	assert.False(t, s.Snapshot().IsDirty, "the loaded text is back")

	require.NoError(t, s.SetCell(tsvsheet.Address{}, "mine"))
	require.NoError(t, s.Save(session.SaveChecked))
	require.NoError(t, s.SetCell(tsvsheet.Address{}, "a"))
	assert.True(t, s.Snapshot().IsDirty, "the loaded text is no longer the stored text")
	require.NoError(t, s.SetCell(tsvsheet.Address{}, "mine"))
	assert.False(t, s.Snapshot().IsDirty, "the saved text is back")
}
