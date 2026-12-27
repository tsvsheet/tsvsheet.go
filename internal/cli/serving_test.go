package cli

import (
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// freePort opens a listener on a free loopback port, whatever address it is given.
func freePort(network, _ string) (net.Listener, error) { return net.Listen(network, "127.0.0.1:0") }

// surfaces are the three serving commands, each with a path that it answers.
func surfaces(t *testing.T) map[string][]string {
	t.Helper()
	return map[string][]string{
		"/api/state": {cmdServe, cmdServeSheet, string(sheetFile(t))},
		"/a.tsvt":    {cmdServe, cmdServeAPI, "--root", apiRoot(t)},
		"/one.tsv":   {cmdData, dataDir(t)},
	}
}

// TestServe_EachSurface proves S1 to S4 for each serving command.
func TestServe_EachSurface(t *testing.T) {
	t.Parallel()

	for path, args := range surfaces(t) {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			server := started(t, args...)
			assert.Equal(t, http.StatusOK, server.get(t, path).status)
			foreign := server.ask(t, http.MethodGet, path, "", "attacker.example", nil)
			assert.Equal(t, http.StatusMisdirectedRequest, foreign.status, "S2")

			require.NoError(t, server.stop(), "S4")
			logs := server.logs.String()
			assert.Contains(t, logs, "url="+server.url+"/", "S1")
			assert.Equal(t, 2, strings.Count(logs, "request served"), "S3")
			assert.Contains(t, logs, "path="+path)
		})
	}
}

// TestServe_AnExposedSurfaceAnswersAnyName proves the other half of S2: a server that the
// user opened to a network has a name there.
func TestServe_AnExposedSurfaceAnswersAnyName(t *testing.T) {
	t.Parallel()

	server := started(t, cmdData, "--host", nonLoopbackHost, dataDir(t))
	named := server.ask(t, http.MethodGet, "/one.tsv", "", "sheets.example", nil)
	assert.Equal(t, http.StatusOK, named.status)
	require.NoError(t, server.stop())
	assert.Contains(t, server.logs.String(), exposedWarning)
}

func TestServe_ReportsAnAddressThatDoesNotOpen(t *testing.T) {
	t.Parallel()

	env := processEnv()
	env.Listen = func(string, string) (net.Listener, error) { return nil, assert.AnError }
	for path, args := range surfaces(t) {
		err := Command(env).Run(t.Context(), append([]string{name}, args...))
		assert.ErrorIs(t, err, constants.ErrListen, path)
		assert.ErrorIs(t, err, assert.AnError, path)
	}
}
