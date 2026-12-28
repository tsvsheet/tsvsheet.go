package tui

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/refresh"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestModel_AutoRefreshTick(t *testing.T) {
	t.Parallel()

	s, err := session.New([]byte("=now()\n"), session.Config{})
	require.NoError(t, err)

	// A cadence arms the tick on Init and re-arms on each tick.
	live := New(s, refresh.Every(time.Millisecond), time.Now)
	armed := live.Init()
	require.NotNil(t, armed)
	_, isTick := armed().(tickMsg) // running the Cmd yields a tickMsg
	assert.True(t, isTick)

	_, cmd := live.Update(tickMsg(time.Now())) // nav mode → recompute + re-arm
	require.NotNil(t, cmd)

	// In edit mode a tick skips recomputation but still re-arms.
	editing := New(s, refresh.Every(time.Millisecond), time.Now)
	editing.mode = modeEdit
	_, editCmd := editing.Update(tickMsg(time.Now()))
	require.NotNil(t, editCmd)

	// No cadence → no tick; an exhausted cadence (0 delay) → no tick.
	assert.Nil(t, New(s, nil, time.Now).Init())
	assert.Nil(t, New(s, refresh.Every(0), time.Now).tick())
}

// sampleSheet is a small spreadsheet whose D column holds a formula, so the
// grid exercises both literal and formula cell styling.
var sampleSheet = []byte(
	"name\t2\t3\t=B1+C1\n" +
		"Bob\t4\t5\t=B2+C2\n",
)

// memory is a store in memory. saveErr, when set, is what a save returns.
type memory struct {
	saveErr error
	data    []byte
}

func (m *memory) Load() ([]byte, error) { return m.data, nil }

func (m *memory) Save(data []byte) error {
	if m.saveErr == nil {
		m.data = data
	}
	return m.saveErr
}

// modelOf returns a model over a sheet, and the store that it saves to.
func modelOf(t *testing.T, src string) (Model, *memory) {
	t.Helper()
	store := &memory{data: []byte(src)}
	s, err := session.New(store.data, session.Config{Store: store})
	require.NoError(t, err)
	return New(s, nil, time.Now), store
}

// newModel returns a model over the sample sheet.
func newModel(t *testing.T) Model {
	t.Helper()
	m, _ := modelOf(t, string(sampleSheet))
	return m
}

// press feeds a key string to the model and returns the updated model.
func press(t *testing.T, m Model, key string) Model {
	t.Helper()
	next, _ := m.Update(keyMsg(key))
	return next.(Model)
}

// keyMsg builds a tea.KeyMsg from a key name or a single rune.
func keyMsg(key string) tea.KeyMsg {
	switch key {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "ctrl+d":
		return tea.KeyMsg{Type: tea.KeyCtrlD}
	case "ctrl+r":
		return tea.KeyMsg{Type: tea.KeyCtrlR}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
}

// typed returns the model after each key.
func typed(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, key := range keys {
		m = press(t, m, key)
	}
	return m
}

func TestSave(t *testing.T) {
	t.Parallel()

	m, store := modelOf(t, string(sampleSheet))
	m = typed(t, m, "enter", "9", "enter")
	require.True(t, m.state.IsDirty)

	m = press(t, m, "ctrl+s")
	assert.Contains(t, string(store.data), "name9\t")
	assert.False(t, m.state.IsDirty)
	assert.Contains(t, m.status, "Saved")
}

func TestSave_Error(t *testing.T) {
	t.Parallel()

	m, store := modelOf(t, "a\n")
	store.saveErr = errors.New("save boom")
	assert.Contains(t, press(t, m, "ctrl+s").status, "save boom")
}

// TestSave_AConflictNeedsTheKeyAgain proves that a save does not replace the changes of
// another program, unless the next key confirms it.
func TestSave_AConflictNeedsTheKeyAgain(t *testing.T) {
	t.Parallel()

	m, store := modelOf(t, "a\nb\n")
	m = typed(t, m, "enter", "1", "enter")
	store.data = []byte("theirs\n")

	m = press(t, m, "ctrl+s")
	assert.Equal(t, overwriteHint, m.status)
	m = typed(t, m, "down", "ctrl+s")
	assert.Equal(t, overwriteHint, m.status, "another key drops the question")
	assert.Equal(t, "theirs\n", string(store.data))
	assert.True(t, m.state.IsDirty)

	m = press(t, m, "ctrl+s")
	assert.Equal(t, "a1\nb\n", string(store.data))
	assert.False(t, m.state.IsDirty)
}

// TestQuit_IsNotConfirmedByASave proves that the two questions are separate: the key of one
// does not confirm the other.
func TestQuit_IsNotConfirmedByASave(t *testing.T) {
	t.Parallel()

	m, store := modelOf(t, "a\n")
	m = typed(t, m, "enter", "1", "enter")
	store.data = []byte("theirs\n")
	m = typed(t, m, "ctrl+s", "q")
	assert.False(t, m.isQuitting)
	m = press(t, m, "ctrl+s")
	assert.Equal(t, "theirs\n", string(store.data))
	assert.True(t, typed(t, m, "q", "q").isQuitting)
}

// TestEdited_ReportsARefusal proves that the editor does not say "duplicated" for an edit
// that the session refused.
func TestEdited_ReportsARefusal(t *testing.T) {
	t.Parallel()

	refuse := func(tsvsheet.Address) error { return errors.New("refused") }
	assert.Equal(t, "refused", newModel(t).edited(refuse, "Row duplicated.").status)
}

// TestTick_KeepsTheCursorOnTheGrid proves that the cursor follows a grid that shrinks.
func TestTick_KeepsTheCursorOnTheGrid(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, "=if(tick()=0, sequence(5), 1)\n")
	require.Equal(t, 5, m.height())
	m = typed(t, m, "down", "down", "down", "down")
	require.Equal(t, 4, m.row)
	next, _ := m.Update(tickMsg(time.Now()))
	assert.Equal(t, 1, next.(Model).height())
	assert.Equal(t, 0, next.(Model).row)
}

func TestUpdate_IgnoresUnknownMsg(t *testing.T) {
	t.Parallel()

	m := newModel(t)
	next, cmd := m.Update(otherMsg{})
	assert.Equal(t, m.View(), next.View())
	assert.Nil(t, cmd)
}

// tallSheet builds an n-row, single-column sheet for viewport tests.
func tallSheet(t *testing.T, n int) Model {
	t.Helper()
	s, err := session.New([]byte(strings.Repeat("r\n", n)), session.Config{})
	require.NoError(t, err)
	return New(s, nil, time.Now)
}

func TestInit(t *testing.T) {
	t.Parallel()

	assert.Nil(t, newModel(t).Init())
}

func TestHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "0", itoa(0))
	assert.Equal(t, "42", itoa(42))
	assert.Equal(t, "A", columnLabel(0))
	assert.Equal(t, "Z", columnLabel(25))
	assert.Equal(t, "AA", columnLabel(26))
	assert.Equal(t, "abc", clip("abc"))
	assert.Equal(t, "abcdefg…", clip("abcdefghij"))
	assert.Empty(t, cellAt([][]string{{"a"}}, 5, 0)) // row out of bounds
	assert.Empty(t, cellAt([][]string{{"a"}}, 0, 5)) // col out of bounds
	assert.Empty(t, cellAt([][]string{{"a"}}, 1, 0)) // the row after the last
	assert.Empty(t, cellAt([][]string{{"a"}}, 0, 1)) // the column after the last
	assert.Equal(t, "a", cellAt([][]string{{"a"}}, 0, 0))
}

// ansiSGR matches the ANSI SGR (color/style) escape sequences lipgloss emits.
var ansiSGR = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI removes ANSI escape sequences for assertion.
func stripANSI(s string) string { return ansiSGR.ReplaceAllString(s, "") }

// TestTUIHidesWhatTheSheetHides proves the terminal honours the declared view:
// a hidden column is not drawn, and the row numbering never renumbers — the
// gutter marks the skip instead, because those are still those rows to every
// formula in the sheet.
// TestTUIRevealShowsWithoutUnhiding proves the reveal toggle is a view of the
// file and never an edit to it: the hidden cells appear, the sheet stays clean,
// and the directive is untouched.
// TestTUIRevealSaysSoWhenThereIsNothingToReveal proves a key that would do
// nothing says why rather than appearing to fail.
// TestTUIMarksHeaderAndFrozenRows proves the other two declarations reach the
// terminal: a header row and a frozen row are drawn differently from data, which
// is all a printed grid can say about a pane that stays put while others scroll.
// TestTUIRehidingRescuesTheCursor covers the case the reveal toggle must not
// strand: the cursor sitting on a row or column that disappears when the view
// is re-hidden. It lands on the nearest rendered one instead — forward if there
// is anything below, backward when the hidden block runs to the end.

// TestTick_CountsFromTheClockOfTheModel proves that the next refresh depends on the injected
// clock.
func TestTick_CountsFromTheClockOfTheModel(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s, err := session.New(sampleSheet, session.Config{})
	require.NoError(t, err)
	var asked time.Time
	next := func(now time.Time) time.Duration { asked = now; return 0 }
	assert.Nil(t, New(s, next, func() time.Time { return at }).tick())
	assert.Equal(t, at, asked)
}
