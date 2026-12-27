//go:build integration

// The 018 serve integration angles: both servers driven through their full
// CLI composition over real HTTP — the browser-editor server round-trips an
// edit to disk, and the document API serves, conditions, and refuses over
// live requests, budgets included.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIntegration_ServeSheetRoundTripsAnEditToDisk drives the browser-editor
// server end to end: load the file through loadServer, GET the computed
// state, PUT a cell edit, POST a save, and observe the edit ON DISK — the
// full read-edit-persist loop over real HTTP.
func TestIntegration_ServeSheetRoundTripsAnEditToDisk(t *testing.T) {
	t.Parallel()

	path := writeTemp(t, "sheet.tsvt", "1\t=A1*7\n")
	server, err := loadServer(editing(sourcePath(path)))
	require.NoError(t, err)
	web := httptest.NewServer(server.Handler())
	t.Cleanup(web.Close)

	state, err := web.Client().Get(web.URL + "/api/state")
	require.NoError(t, err)
	t.Cleanup(func() { _ = state.Body.Close() })
	var got struct {
		Computed [][]string `json:"computed"`
	}
	require.NoError(t, json.NewDecoder(state.Body).Decode(&got))
	require.NotEmpty(t, got.Computed)
	assert.Equal(t, "7", got.Computed[0][1], "the formula served computed")

	edit, err := http.NewRequestWithContext(context.Background(), http.MethodPut, web.URL+"/api/cell",
		strings.NewReader(`{"row":0,"col":0,"text":"3"}`))
	require.NoError(t, err)
	putResp, err := web.Client().Do(edit)
	require.NoError(t, err)
	_ = putResp.Body.Close()
	require.Equal(t, http.StatusOK, putResp.StatusCode)

	saveResp, err := web.Client().Post(web.URL+"/api/save", "application/json", bytes.NewReader(nil))
	require.NoError(t, err)
	_ = saveResp.Body.Close()
	require.Equal(t, http.StatusOK, saveResp.StatusCode)

	onDisk, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "3\t=A1*7\n", string(onDisk), "the edit persisted to the file")
}

// TestIntegration_ServeAPIHonorsBudgetsOverHTTP drives `tsv serve api`
// through the full CLI over live HTTP: an in-budget document reads and
// conditionally replaces; under a two-cell budget the same six-cell document
// answers 413 document-too-large, and an over-budget PUT is refused — the wire
// half of the bounded-store contract.
func TestIntegration_ServeAPIHonorsBudgetsOverHTTP(t *testing.T) {
	t.Parallel()

	path := writeTemp(t, "six.tsvt", sixCells)
	const document = "application/vnd.tsvsheet.doc+tsv"

	open := started(t, cmdServe, cmdServeAPI, "--root", filepath.Dir(path))
	stored := open.get(t, "/six.tsvt")
	assert.Equal(t, sixCells, stored.body, "the stored document serves verbatim")
	replace := http.Header{"If-Match": {stored.header.Get("ETag")}, "Content-Type": {document}}
	replaced := open.ask(t, http.MethodPut, "/six.tsvt", "9\t8\n", "", replace)
	require.Equal(t, http.StatusOK, replaced.status, "a correctly-conditioned replace lands")
	require.NoError(t, open.stop())

	require.NoError(t, os.WriteFile(path, []byte(sixCells), 0o600))
	tight := started(t, overBudgetArgs(cmdServe, cmdServeAPI, "--root", filepath.Dir(path))...)
	refused := tight.get(t, "/six.tsvt")
	assert.Equal(t, http.StatusRequestEntityTooLarge, refused.status, "an over-budget stored document answers 413")
	assert.Contains(t, refused.body, "document-too-large", "the problem names its type")
	create := http.Header{"If-None-Match": {"*"}, "Content-Type": {document}}
	created := tight.ask(t, http.MethodPut, "/new.tsvt", sixCells, "", create)
	assert.Equal(t, http.StatusRequestEntityTooLarge, created.status,
		"a body the server could never load back is refused")
	require.NoError(t, tight.stop())
}
