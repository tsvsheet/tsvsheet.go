package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"
	"github.com/tsvsheet/go-tsvsheet/render"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// TestTableOf proves the two policies and the refusal of any other word. The render
// package tests the formats themselves.
func TestTableOf(t *testing.T) {
	t.Parallel()

	grid := tsvsheet.Grid{{"name", "qty", "note"}, {"widget", "3", "scratch"}, {"gadget", "2", "scratch"}}
	view := tsvsheet.View{HiddenRows: tsvsheet.Selection{2: true}, HiddenCols: tsvsheet.Selection{3: true}}
	for policy, want := range map[hiddenPolicy]string{
		hiddenKeep: "name\tqty\tnote\nwidget\t3\tscratch\ngadget\t2\tscratch\n",
		hiddenDrop: "name\tqty\ngadget\t2\n",
	} {
		table, err := tableOf(grid, view, policy)
		require.NoError(t, err)
		var out bytes.Buffer
		require.NoError(t, table.Write(&out, render.TSV))
		assert.Equal(t, want, out.String(), string(policy))
	}

	_, err := tableOf(grid, view, "maybe")
	assert.ErrorIs(t, err, constants.ErrUnknownHiddenPolicy)
}
