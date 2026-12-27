package cli

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/importer"
)

// TestComputationOptions proves what a source changes: a file has a loader and a base of
// its own directory, stdin has none, and both carry the clock, the limits and the fetcher.
func TestComputationOptions(t *testing.T) {
	t.Parallel()

	instant := time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)
	fetcher := importer.New(importer.Config{})
	x := computation{
		fetcher: fetcher, now: func() time.Time { return instant }, limits: tsvsheet.Limits{GridDim: 7},
	}
	for _, source := range []sourcePath{"-", "", sheetFile(t)} {
		opts := x.options(source)
		assert.Equal(t, instant, opts.At)
		assert.Equal(t, 7, opts.Limits.GridDim)
		assert.Equal(t, tsvsheet.Fetcher(fetcher), opts.Fetcher)
		assert.Equal(t, source.isStdin(), opts.Loader == nil)
		assert.Equal(t, source.isStdin(), opts.Base == "")
	}
}

// TestComputing_UsesTheClockOfTheEnvironment proves that each command reads the injected
// clock, so a sheet with a date has one value in a test.
func TestComputing_UsesTheClockOfTheEnvironment(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{cmdEval, "year(today())"}, {cmdRender}, {cmdParse, "--value"}, {cmdExplain, "A1"}} {
		streams, out, errOut := streamsWith("=year(today())\n")
		env := processEnv()
		env.In, env.Out, env.Err = streams.In, out, errOut
		env.Now = func() time.Time { return time.Date(1987, time.June, 5, 0, 0, 0, 0, time.UTC) }
		require.NoError(t, Command(env).Run(t.Context(), append([]string{name}, args...)))
		assert.Contains(t, out.String(), "1987", args)
	}
}

// computingCommands are the commands that compute a sheet file.
func computingCommands() map[string][]string {
	return map[string][]string{
		cmdRender:     {cmdRender},
		cmdParse:      {cmdParse, "--value"},
		cmdExplain:    {cmdExplain, "A1"},
		cmdTUI:        {cmdTUI},
		cmdServeSheet: {cmdServe, cmdServeSheet},
	}
}

// TestComputing_ImportFlags proves that each command that computes a sheet takes the
// import flags, and refuses --allow-import without a host.
func TestComputing_ImportFlags(t *testing.T) {
	t.Parallel()

	for title, args := range computingCommands() {
		t.Run(title, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel() // a server stops at once
			env := processEnv()
			env.Terminal = func(context.Context, tea.Model, io.Reader, io.Writer) error { return nil }
			env.Listen = freePort

			flags := append([]string{name}, append(args, "--allow-import")...)
			sheet := string(sheetFile(t))
			require.ErrorIs(t, Command(env).Run(ctx, append(flags, sheet)), tsvsheet.ErrInvalidValue)
			assert.NoError(t, Command(env).Run(ctx, append(flags, "--import-host", "example.com", sheet)))
		})
	}
}

// TestComputing_AReferenceStaysInTheDirectoryOfTheSheet proves that each command confines
// a reference, and that --allow-any-paths opens it. A server that did not confine it would
// read any file for its clients.
func TestComputing_AReferenceStaysInTheDirectoryOfTheSheet(t *testing.T) {
	t.Parallel()

	outside := writeTemp(t, "outside.tsvt", "secret\n")
	sheet := filepath.Join(t.TempDir(), "s.tsvt")
	require.NoError(t, os.WriteFile(sheet, []byte("=\""+outside+"\"!A1\n"), 0o600))
	for title, args := range computingCommands() {
		t.Run(title, func(t *testing.T) {
			t.Parallel()
			assert.NotContains(t, shown(t, append(args, sheet)), "secret")
			assert.Contains(t, shown(t, append(args, "--"+flagAllowAnyPaths, sheet)), "secret")
		})
	}
}

// shown returns what a command shows of a sheet: its output, the frame of the terminal
// editor, or the state that the server answers.
func shown(t *testing.T, args []string) string {
	t.Helper()
	if args[0] == cmdServe {
		server := started(t, args...)
		defer func() { assert.NoError(t, server.stop()) }()
		return server.get(t, "/api/state").body
	}
	var frame string
	streams, out, errOut := streamsWith("")
	env := processEnv()
	env.In, env.Out, env.Err = streams.In, out, errOut
	env.Terminal = framing(&frame)
	require.NoError(t, Command(env).Run(t.Context(), append([]string{name}, args...)))
	return out.String() + frame
}

// watchedListener records that it is closed.
type watchedListener struct {
	net.Listener
	isClosed *atomic.Bool
}

func (l watchedListener) Close() error {
	l.isClosed.Store(true)
	return l.Listener.Close()
}

// TestComputing_StopsTheDataServer proves that the directory of --data is not readable
// after the command, when it succeeds and when it fails.
func TestComputing_StopsTheDataServer(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"importcell(\"one.tsv\")"}, {"1+"}, {"--allow-import", "1"}} {
		var isClosed atomic.Bool
		env := processEnv()
		env.Listen = func(network, address string) (net.Listener, error) {
			listener, err := freePort(network, address)
			return watchedListener{Listener: listener, isClosed: &isClosed}, err
		}
		_ = Command(env).Run(t.Context(), append([]string{name, cmdEval, "--" + flagData, dataDir(t)}, args...))
		assert.True(t, isClosed.Load(), args)
	}
}
