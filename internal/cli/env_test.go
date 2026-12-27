package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/session"
	"github.com/tsvsheet/tsvsheet.go/internal/tui"
)

// processEnv is an environment with an empty input and no reader of its outputs.
func processEnv() Env {
	return Env{
		In: strings.NewReader(""), Out: io.Discard, Err: io.Discard,
		Now: time.Now, Listen: net.Listen, Terminal: RunTerminal, Version: "test",
	}
}

// run runs the program with a piped input. It returns the output, the diagnostics and the
// error of the command.
func run(t *testing.T, in string, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	env := processEnv()
	env.In, env.Out, env.Err = strings.NewReader(in), &out, &errOut
	err := Command(env).Run(t.Context(), append([]string{name}, args...))
	return out.String(), errOut.String(), err
}

// runPiped runs the program with a piped input, and returns its output.
func runPiped(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	out, _, err := run(t, in, args...)
	return out, err
}

// runCLI runs the program with an empty input, and returns its output.
func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runPiped(t, "", args...)
}

// plain computes without imports, with the default limits.
func plain() computation { return computation{now: time.Now, limits: tsvsheet.DefaultLimits()} }

// editing opens a sheet with a plain computation.
func editing(source sourcePath) editorConfig { return editorConfig{source: source, compute: plain()} }

// sampleSheet is a single-file spreadsheet: two data columns and a C-column
// formula summing A and B per row.
const sampleSheet = "2\t3\t=A1+B1\n4\t5\t=A2+B2\n"

// streamsWith builds Streams over the given input, capturing out and err.
func streamsWith(in string) (Streams, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	return Streams{In: strings.NewReader(in), Out: &out, Err: &errBuf}, &out, &errBuf
}

// writeTemp writes content to a temp file and returns its path.
func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// failReader always fails, exercising input error paths.
type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

// failWriter always fails, exercising output error paths.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

// running is a server that the program runs.
type running struct {
	stop      func() error
	logs      *bytes.Buffer
	url       string
	requested string
}

// started runs a serving command until its listener is open. Each listener is on a free
// loopback port, whatever address the command asked for.
func started(t *testing.T, args ...string) running {
	t.Helper()
	return processEnv().started(t, args...)
}

// started runs a serving command in an environment. It replaces the listener and the
// diagnostics.
func (e Env) started(t *testing.T, args ...string) running {
	t.Helper()
	type opened struct{ address, requested string }
	listeners := make(chan opened, 2)
	logs := &bytes.Buffer{}
	env := e
	env.Err = logs
	env.Listen = func(network, address string) (net.Listener, error) {
		listener, err := net.Listen(network, "127.0.0.1:0")
		if err == nil {
			listeners <- opened{listener.Addr().String(), address}
		}
		return listener, err
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Command(env).Run(ctx, append([]string{name}, args...)) }()
	select {
	case l := <-listeners:
		stop := func() error { cancel(); return <-done }
		t.Cleanup(cancel)
		return running{stop: stop, logs: logs, url: "http://" + l.address, requested: l.requested}
	case err := <-done:
		cancel()
		require.FailNow(t, "the server did not start", "%v", err)
	}
	return running{}
}

// answer is the status, the header and the body of a response.
type answer struct {
	header http.Header
	body   string
	status int
}

// ask sends a request to a server. An empty host asks for the address of the server.
func (r running) ask(t *testing.T, method, path, body, host string, header http.Header) answer {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, r.url+path, strings.NewReader(body))
	require.NoError(t, err)
	if header != nil {
		request.Header = header
	}
	if host != "" {
		request.Host = host
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return answer{header: response.Header, body: string(content), status: response.StatusCode}
}

// get asks a server for a path.
func (r running) get(t *testing.T, path string) answer {
	t.Helper()
	return r.ask(t, http.MethodGet, path, "", "", nil)
}

// TestEnvStreamsEndAWaitingRead proves that a signal stops a command that waits for its
// input. A read of a pipe has no end of its own while the writer is open.
func TestEnvStreamsEndAWaitingRead(t *testing.T) {
	t.Parallel()

	in, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	env := processEnv()
	env.In = in
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Command(env).Run(ctx, []string{name, cmdRender}) }()
	cancel()
	assert.ErrorIs(t, <-done, tsvsheet.ErrReadInput)
}

// TestEnvStreamsKeepARegularFile proves that a redirected file reaches the command as the
// file, because the census reads its size before the sheet is parsed. A pipe and a closed
// file do not.
func TestEnvStreamsKeepARegularFile(t *testing.T) {
	t.Parallel()

	file, err := os.Open(writeTemp(t, "s.tsvt", sampleSheet))
	require.NoError(t, err)
	env := processEnv()
	env.In = file
	assert.Equal(t, io.Reader(file), env.streams(t.Context()).In)

	require.NoError(t, file.Close())
	assert.NotEqual(t, io.Reader(file), env.streams(t.Context()).In)

	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = reader.Close(), writer.Close() })
	env.In = reader
	assert.NotEqual(t, io.Reader(reader), env.streams(t.Context()).In)
}

// TestRunTerminalEndsWithTheUserOrTheContext runs the real terminal program without a
// terminal: a "q" in the input ends it, and so does a canceled context.
func TestRunTerminalEndsWithTheUserOrTheContext(t *testing.T) {
	t.Parallel()

	sess, err := session.New([]byte(sampleSheet))
	require.NoError(t, err)
	model := tui.New(sess, func() error { return nil }, nil)
	require.NoError(t, RunTerminal(t.Context(), model, strings.NewReader("q"), io.Discard))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.ErrorIs(t, RunTerminal(ctx, model, strings.NewReader(""), io.Discard), tea.ErrProgramKilled)
}
