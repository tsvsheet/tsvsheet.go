package tui

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestEmptyGrid(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, "")
	assert.Equal(t, 1, m.width())
	assert.Equal(t, 1, m.height())
	assert.NotEmpty(t, stripANSI(m.View()))
}

// TestWidth_IsAtLeastOneSoTheCursorAlwaysHasAColumn pins the floor the doc
// names. A zero width would leave the cursor with nowhere to be, and every
// clamp that bounds col by width-1 would produce -1.
func TestWidth_IsAtLeastOneSoTheCursorAlwaysHasAColumn(t *testing.T) {
	t.Parallel()

	empty, err := session.New([]byte(""), session.Config{})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, New(empty, nil, time.Now).width(), 1, "even an empty sheet has a column")

	wide, err := session.New([]byte("a\tb\tc\n"), session.Config{})
	require.NoError(t, err)
	assert.Equal(t, 3, New(wide, nil, time.Now).width())
}
