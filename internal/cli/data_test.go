package cli

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/importer"
)

// dataDir writes a published directory and returns its path.
func dataDir(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "balances.tsv"), []byte("Brokerage\t310000\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "one.tsv"), []byte("42\n"), 0o600))
	return dir
}

// runResolveData drives resolveData through a real flag parse.
func runResolveData(t *testing.T, args ...string) (importer.DataBase, error) {
	t.Helper()

	var (
		base   importer.DataBase
		gotErr error
	)
	cmd := &cli.Command{
		Name:  "x",
		Flags: dataFlags(),
		Action: func(ctx context.Context, c *cli.Command) error {
			var closeData dataCloser
			base, closeData, gotErr = processEnv().resolveData(ctx, c)
			if closeData != nil {
				_ = closeData()
			}
			return nil
		},
	}
	require.NoError(t, cmd.Run(context.Background(), append([]string{"x"}, args...)))
	return base, gotErr
}

func TestResolveData_AbsentLeavesNoBase(t *testing.T) {
	t.Parallel()

	base, err := runResolveData(t)
	require.NoError(t, err)
	assert.False(t, base.Configured())
}

func TestResolveData_URLNamesAnExistingServer(t *testing.T) {
	t.Parallel()

	base, err := runResolveData(t, "--data", "https://data.example.com/team/")
	require.NoError(t, err)
	assert.True(t, base.Configured())
}

func TestResolveData_RefusesCleartextToARemoteHostAtStartup(t *testing.T) {
	t.Parallel()

	// The transport rule has no exemption for being named on the command line;
	// and it fails HERE, not later as a deferred #IMPORT!.
	_, err := runResolveData(t, "--data", "http://data.example.com/team/")
	require.ErrorIs(t, err, constants.ErrImportScheme)
}

func TestResolveData_PathStartsAScopedServer(t *testing.T) {
	t.Parallel()

	base, err := runResolveData(t, "--data", dataDir(t))
	require.NoError(t, err)
	assert.True(t, base.Configured())
}

func TestResolveData_MistypedDirectoryFailsAtStartup(t *testing.T) {
	t.Parallel()

	// A directory that cannot be published is an operator error, surfaced now —
	// not as one #IMPORT! per reference at compute time.
	base, err := runResolveData(t, "--data", filepath.Join(t.TempDir(), "typo"))
	require.ErrorIs(t, err, constants.ErrDataRoot)
	assert.False(t, base.Configured())
}

func TestDataSpec_DistinguishesURLsFromPaths(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		"https://data.example.com/": true,
		"http://127.0.0.1:8137/":    true,
		"./data":                    false,
		"data":                      false,
		"/var/lib/data":             false,
		`C:\data`:                   false, // a Windows drive is a path, not a scheme
	}
	for raw, want := range cases {
		assert.Equal(t, want, dataSpec(raw).hasScheme(), raw)
	}
}

// TestData_MissingDirectoryShowsHelp pins that the required directory is
// answered with the command's help rather than a log line; the guard lives in
// the Action, where the command is in hand to print it.
func TestData_MissingDirectoryShowsHelp(t *testing.T) {
	_, help, err := run(t, "", cmdData)
	require.ErrorIs(t, err, constants.ErrUsage)
	assert.Contains(t, help, "<dir>", "the help names the argument that was missing")
}

func TestRunData_MistypedDirectoryFailsBeforeServing(t *testing.T) {
	t.Parallel()

	_, err := runCLI(t, cmdData, filepath.Join(t.TempDir(), "typo"))
	require.ErrorIs(t, err, constants.ErrDataRoot)
}

func TestServe_BadDataFlagFailsBeforeBinding(t *testing.T) {
	t.Parallel()
	sheet := writeTemp(t, "s.tsvt", "1\n")
	_, err := runCLI(t, "serve", "sheet", "--data", "http://data.example.com/", sheet)
	require.ErrorIs(t, err, constants.ErrImportScheme)
}

func TestTUI_BadDataFlagFailsBeforeStarting(t *testing.T) {
	t.Parallel()
	sheet := writeTemp(t, "t.tsvt", "1\n")
	_, err := runCLI(t, "tui", "--data", "http://data.example.com/", sheet)
	require.ErrorIs(t, err, constants.ErrImportScheme)
}

func TestLoopbackBase_ResolvesWithoutParsing(t *testing.T) {
	t.Parallel()

	base := importer.LoopbackBase("127.0.0.1:8137")
	assert.True(t, base.Configured())
}

// TestData_ScopedServerIsGoneAfterItsRunEnds pins the lifetime directly: the
// base a scoped server published must stop answering once the run's closer
// fires. A leaked listener would keep the directory readable by every process
// on the machine after the command that started it exited.
func TestData_ScopedServerIsGoneAfterItsRunEnds(t *testing.T) {
	t.Parallel()

	dir := dataDir(t)
	var base importer.DataBase
	var closeData dataCloser

	cmd := &cli.Command{
		Name:  "x",
		Flags: dataFlags(),
		Action: func(ctx context.Context, c *cli.Command) error {
			var err error
			base, closeData, err = processEnv().resolveData(ctx, c)
			return err
		},
	}
	require.NoError(t, cmd.Run(context.Background(), []string{"x", "--data", dir}))
	require.True(t, base.Configured())

	// While the run holds it, the base answers.
	fetcher := importer.New(importer.Config{Base: base, MaxBytes: 1 << 20})
	_, err := fetcher.Fetch("balances.tsv", "application/vnd.tsvsheet+tsv")
	require.NoError(t, err, "the scoped server serves while the run holds it")

	require.NoError(t, closeData())

	// After the closer fires, the very same reference no longer reaches anything.
	_, err = fetcher.Fetch("balances.tsv", "application/vnd.tsvsheet+tsv")
	require.ErrorIs(t, err, constants.ErrImportFetch, "nothing is listening once the run ends")
}

// TestResolveData_ReportsAListenerThatDoesNotOpen proves that the command stops when its
// data server has no port.
func TestResolveData_ReportsAListenerThatDoesNotOpen(t *testing.T) {
	t.Parallel()

	env := processEnv()
	env.Listen = func(string, string) (net.Listener, error) { return nil, assert.AnError }
	err := Command(env).Run(t.Context(), []string{name, cmdEval, "--" + flagData, dataDir(t), "1"})
	require.ErrorIs(t, err, constants.ErrListen)
	assert.ErrorIs(t, err, assert.AnError)
}

// TestPublish_AnswersOnlyThisComputer proves that a web page cannot read the directory of
// a running command under a name of its own.
func TestPublish_AnswersOnlyThisComputer(t *testing.T) {
	t.Parallel()

	sheet := writeTemp(t, "s.tsvt", "1\n")
	server := started(t, cmdServe, cmdServeSheet, "--"+flagData, dataDir(t), sheet)
	assert.Equal(t, scopedAddress, server.requested, "the first listener is the one of --data")
	assert.Equal(t, http.StatusOK, server.get(t, "/one.tsv").status)
	foreign := server.ask(t, http.MethodGet, "/one.tsv", "", "attacker.example", nil)
	assert.Equal(t, http.StatusMisdirectedRequest, foreign.status)
	require.NoError(t, server.stop())
}

// TestData_PublishesADirectory proves the command over HTTP.
func TestData_PublishesADirectory(t *testing.T) {
	t.Parallel()

	server := started(t, cmdData, dataDir(t))
	assert.Equal(t, "127.0.0.1:0", server.requested)
	assert.Equal(t, "42\n", server.get(t, "/one.tsv").body)
	require.NoError(t, server.stop())
	assert.Contains(t, server.logs.String(), "serving data")
}
