package cli

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/tsvsheet.api/server"
	"github.com/tsvsheet/tsvsheet.api/store"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// apiRoot is a directory holding one document.
func apiRoot(t *testing.T) string {
	t.Helper()
	return filepath.Dir(writeTemp(t, "a.tsvt", "2\t=A1*3\n"))
}

// apiServer starts `serve api` over a directory that holds one document.
func apiServer(t *testing.T, args ...string) running {
	t.Helper()
	return started(t, append(args, cmdServe, cmdServeAPI, "--root", apiRoot(t))...)
}

func TestServeAPIServesTheConfiguredRoot(t *testing.T) {
	t.Parallel()

	api := apiServer(t)
	source := api.get(t, "/a.tsvt")
	assert.Equal(t, http.StatusOK, source.status)
	assert.Equal(t, "2\t=A1*3\n", source.body, "the source is served with its formula intact")
	assert.NotEmpty(t, source.header.Get("ETag"))
	assert.Equal(t, "6\n", api.get(t, "/a.tsvt!B1").body, "and the compute plane answers a reference read")
	assert.Contains(t, source.header.Get("Tsvsheet-Capabilities"), "compute")
	assert.Equal(t, defaultAPIAddress, api.requested, "a client can assume the documented address")
	require.NoError(t, api.stop())
}

func TestServeAPIWithoutComputeServesTheDocumentPlaneOnly(t *testing.T) {
	t.Parallel()

	api := started(t, cmdServe, cmdServeAPI, "--root", apiRoot(t), "--no-compute")
	assert.Equal(t, "edits, events", api.get(t, "/a.tsvt").header.Get("Tsvsheet-Capabilities"))
	require.NoError(t, api.stop())
}

// TestServeAPIRefusesAnAddress pins that a non-loopback bind is an error rather
// than a warning: this server carries no TLS and no authentication, and a
// warning is read once while a bind lasts until the process ends.
func TestServeAPIRefusesAnAddress(t *testing.T) {
	t.Parallel()

	for address, want := range map[string]error{
		"0.0.0.0:8787":   server.ErrExposed,
		"example.com:80": server.ErrExposed,
		"[::]:8787":      server.ErrExposed,
		"no-port":        server.ErrAddress,
	} {
		_, err := runCLI(t, cmdServe, cmdServeAPI, "--root", apiRoot(t), "--addr", address)
		assert.ErrorIs(t, err, want, address)
	}
}

func TestServeAPIAcceptsEveryLoopbackForm(t *testing.T) {
	t.Parallel()

	for _, loopback := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
		api := started(t, cmdServe, cmdServeAPI, "--root", apiRoot(t), "--addr", loopback)
		assert.Equal(t, loopback, api.requested)
		assert.NoError(t, api.stop())
	}
}

func TestServeAPIRefusesAMissingRoot(t *testing.T) {
	t.Parallel()

	_, err := runCLI(t, cmdServe, cmdServeAPI, "--root", filepath.Join(t.TempDir(), "absent"))
	assert.ErrorIs(t, err, store.ErrRootOpen)
}

// TestServeAPIHonoursTheGlobalCellCap pins that --max-cells reaches the served
// engine: an edit beyond the capped grid is refused rather than applied.
func TestServeAPIHonoursTheGlobalCellCap(t *testing.T) {
	t.Parallel()

	api := apiServer(t, "--"+flagMaxCells, "2")
	header := http.Header{
		"Content-Type": {"application/vnd.tsvsheet.edits+tsv"},
		"If-Match":     {api.get(t, "/a.tsvt").header.Get("ETag")},
	}
	refused := api.ask(t, http.MethodPost, "/a.tsvt", "setCell\tE9\tfar\n", "", header)
	assert.Equal(t, http.StatusUnprocessableEntity, refused.status)
	require.NoError(t, api.stop())
}

// TestServeAPIWithoutARootIsAUsageMistake pins the exit code contract: a
// missing required input prints the command's own help and exits 2, the same
// as every other command. urfave's Required flag would exit 1 with a bare
// message, which this repo reserves for a runtime failure.
func TestServeAPIWithoutARootIsAUsageMistake(t *testing.T) {
	t.Parallel()

	_, help, err := run(t, "", cmdServe, cmdServeAPI)
	require.ErrorIs(t, err, constants.ErrUsage)
	assert.Equal(t, exitSyntaxError, exitCode(err))
	assert.Contains(t, help, "USAGE:")
	assert.Contains(t, help, cmdServeAPI)
}

// TestServeAPIComputesWithTheClockAndTheLimits pins what a computed read uses: the clock
// of the environment, and the budget of --max-cells.
func TestServeAPIComputesWithTheClockAndTheLimits(t *testing.T) {
	t.Parallel()

	root := filepath.Dir(writeTemp(t, "a.tsvt", "=year(today())\n=sequence(10)\n"))
	env := processEnv()
	env.Now = func() time.Time { return time.Date(1987, time.June, 5, 0, 0, 0, 0, time.UTC) }
	api := env.started(t, "--"+flagMaxCells, "5", cmdServe, cmdServeAPI, "--root", root)
	assert.Equal(t, "1987\n", api.get(t, "/a.tsvt!A1").body)
	assert.Equal(t, "#LIMIT!\n", api.get(t, "/a.tsvt!A2").body)
	require.NoError(t, api.stop())
}
