package cli

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// TestServeWithoutASurfaceExplainsTheMove pins the one breaking change of this
// command group at the place a user meets it. `tsv serve <sheet>` worked until
// now, so without this it lands in urfave's help-topic path: "No help topic
// for 'sheet.tsvt'" and exit 3 — a code this repo does not use, produced by an
// os.Exit inside the parser that bypasses the exit-code mapping entirely.
func TestServeWithoutASurfaceExplainsTheMove(t *testing.T) {
	t.Parallel()

	out, notice, err := run(t, "", cmdServe, "sheet.tsvt")
	require.Error(t, err)
	assert.Empty(t, out)
	assert.ErrorIs(t, err, constants.ErrUsage, "a usage mistake, not a runtime failure")
	assert.Equal(t, exitSyntaxError, exitCode(err))
	assert.Contains(t, notice, "tsv serve sheet sheet.tsvt", "and it names the form that replaces it")
	assert.Contains(t, notice, "USAGE:")
}

func TestBareServeShowsItsSurfacesWithoutANotice(t *testing.T) {
	t.Parallel()

	out, notice, err := run(t, "", cmdServe)
	require.Error(t, err)
	assert.Empty(t, out)
	assert.ErrorIs(t, err, constants.ErrUsage)
	assert.NotContains(t, notice, "did you mean", "nothing was mistyped, so there is nothing to correct")
	assert.Contains(t, notice, cmdServeSheet)
	assert.Contains(t, notice, cmdServeAPI)
}

// TestServeSheetPassesTheCellCap pins that --max-cells reaches the editing
// session, which is what bounds an edit made in the browser.
func TestServeSheetPassesTheCellCap(t *testing.T) {
	t.Parallel()

	server := started(t, "--"+flagMaxCells, "7", cmdServe, cmdServeSheet, string(sheetFile(t)))
	const edit = `{"row":%d,"col":0,"text":"3"}`
	assert.Equal(t, http.StatusOK, server.ask(t, http.MethodPut, "/api/cell", fmt.Sprintf(edit, 5), "", nil).status)
	refused := server.ask(t, http.MethodPut, "/api/cell", fmt.Sprintf(edit, 90), "", nil)
	assert.GreaterOrEqual(t, refused.status, http.StatusBadRequest)
	require.NoError(t, server.stop())
}
