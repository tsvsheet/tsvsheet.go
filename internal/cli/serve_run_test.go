package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestBuildRefresh(t *testing.T) {
	t.Parallel()

	plain, err := session.New([]byte(sampleSheet), session.Config{}) // no clock functions
	require.NoError(t, err)
	volatile, err := session.New([]byte("=volatile(now())\n"), session.Config{})
	require.NoError(t, err)

	// An explicit interval wins.
	fixed, err := buildRefresh("5s", plain)
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, fixed(time.Now()))

	// Unset + volatile → default; unset + plain → off (nil).
	def, err := buildRefresh("", volatile)
	require.NoError(t, err)
	assert.Equal(t, defaultRefresh, def(time.Now()))

	off, err := buildRefresh("", plain)
	require.NoError(t, err)
	assert.Nil(t, off)

	// A malformed isnow pattern is rejected.
	_, err = buildRefresh("garbage!!!", plain)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrInvalidValue)
}

func TestLoadServer_BadRefreshPattern(t *testing.T) {
	t.Parallel()

	_, err := loadServer(editorConfig{source: sheetFile(t), refresh: "garbage!!!", compute: plain()})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrInvalidValue)
}

// sheetFile writes the sample spreadsheet to a temp file and returns its path.
func sheetFile(t *testing.T) sourcePath {
	t.Helper()
	return sourcePath(writeTemp(t, "s.tsvt", sampleSheet))
}

func TestLoadServer_OK(t *testing.T) {
	t.Parallel()

	srv, err := loadServer(editing(sheetFile(t)))
	require.NoError(t, err)
	assert.NotNil(t, srv.Handler())
}

func TestLoadServer_RequiresFile(t *testing.T) {
	t.Parallel()

	_, err := loadServer(editing("-"))
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrInvalidValue)
}

func TestLoadServer_FileMissing(t *testing.T) {
	t.Parallel()

	_, err := loadServer(editing("/no/such.tsvt"))
	require.Error(t, err)
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

func TestLoadServer_SyntaxError(t *testing.T) {
	t.Parallel()

	path := writeTemp(t, "bad.tsvt", "1\t=sum(\n")
	_, err := loadServer(editing(sourcePath(path)))
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)
}

// nonLoopbackHost is a bind address that is not loopback, exercising the
// exposure guard and warning paths.
const nonLoopbackHost = "0.0.0.0"

func TestBuildRefresh_ScheduledCadence(t *testing.T) {
	t.Parallel()

	// A volatile() carrying its own isnow/duration cadence drives that cadence.
	scheduled, err := session.New([]byte("=volatile(rand(), \"5m\")\n"), session.Config{})
	require.NoError(t, err)
	next, err := buildRefresh("", scheduled)
	require.NoError(t, err)
	assert.Equal(t, 5*time.Minute, next(time.Now()))
}

// TestLoadServer_RefusesOverBudgetDocuments pins the 018 serve boundary: a
// document over the resident budget refuses at startup with the flag guidance
// — never an unbounded materialization behind a listening socket — and the
// same file under a raised budget serves.
func TestLoadServer_RefusesOverBudgetDocuments(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "big.tsvt")
	require.NoError(t, os.WriteFile(path, []byte("a\tb\nc\td\ne\tf\n"), 0o600))

	tight := tsvsheet.DefaultLimits()
	tight.ResidentCells = 2
	_, err := loadServer(editorConfig{source: sourcePath(path), compute: computation{now: time.Now, limits: tight}})
	require.ErrorIs(t, err, tsvsheet.ErrDocTooLarge)
	assert.Contains(t, err.Error(), "--max-cells", "the refusal names the remedy")

	raised := tight
	raised.ResidentCells = 6
	_, err = loadServer(editorConfig{source: sourcePath(path), compute: computation{now: time.Now, limits: raised}})
	require.NoError(t, err, "the same file under a raised budget serves — budgets are policy")
}

// TestServeSheet_SavesAnEdit proves the command over HTTP: it answers the computed sheet,
// takes an edit and writes the file.
func TestServeSheet_SavesAnEdit(t *testing.T) {
	t.Parallel()

	path := string(sheetFile(t))
	server := started(t, cmdServe, cmdServeSheet, path)
	assert.Equal(t, "127.0.0.1:8080", server.requested)
	assert.Contains(t, server.get(t, "/api/state").body, `"9"`)
	const edit = `{"row":0,"col":0,"text":"7"}`
	require.Equal(t, http.StatusOK, server.ask(t, http.MethodPut, "/api/cell", edit, "", nil).status)
	require.Equal(t, http.StatusOK, server.ask(t, http.MethodPost, "/api/save", "", "", nil).status)
	require.NoError(t, server.stop())

	saved, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "7\t3\t=A1+B1\n4\t5\t=A2+B2\n", string(saved))
	assert.NotContains(t, server.logs.String(), exposedWarning)
}

// TestServeSheet_Exposed proves the two rules for an address that other computers can
// reach: the program warns, and it refuses imports.
func TestServeSheet_Exposed(t *testing.T) {
	t.Parallel()

	exposed := func(args ...string) []string {
		return append([]string{cmdServe, cmdServeSheet, "--host", nonLoopbackHost, "--port", "0"}, args...)
	}
	server := started(t, exposed(string(sheetFile(t)))...)
	require.NoError(t, server.stop())
	assert.Contains(t, server.logs.String(), exposedWarning)

	_, err := runCLI(t, exposed("--allow-import", "--import-host", "example.com", string(sheetFile(t)))...)
	require.ErrorIs(t, err, constants.ErrImportServeExposed)

	_, err = runCLI(t, exposed("/no/such.tsvt")...)
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

// TestLoadServer_UsesTheClockOfTheProgram proves that the injected clock reaches the values of
// the sheet and the refresh cadence.
func TestLoadServer_UsesTheClockOfTheProgram(t *testing.T) {
	t.Parallel()

	cfg := editing(sourcePath(writeTemp(t, "s.tsvt", "=now()\n")))
	cfg.compute.now = func() time.Time { return time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC) }
	cfg.refresh = "5s"
	editor, err := loadServer(cfg)
	require.NoError(t, err)
	for target, want := range map[string]string{"/api/state": "2001-02-03", "/api/config": "5000"} {
		rec := httptest.NewRecorder()
		editor.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		assert.Contains(t, rec.Body.String(), want)
	}
}
