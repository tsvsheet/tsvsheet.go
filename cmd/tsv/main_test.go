package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asProgram is the environment variable that makes the test binary run as the program.
const asProgram = "TSV_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgram) != "" {
		main()
	}
	os.Exit(m.Run())
}

// program returns a command that runs main in a process of its own.
func program(t *testing.T, args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
	cmd.Env = append(os.Environ(), asProgram+"=1")
	cmd.Stdout, cmd.Stderr = &out, &errOut
	return cmd, &out, &errOut
}

// TestMain_ConnectsTheProcess proves that main passes on the streams, the arguments and
// the exit code of the process.
func TestMain_ConnectsTheProcess(t *testing.T) {
	t.Parallel()

	cmd, out, _ := program(t, "eval")
	cmd.Stdin = bytes.NewBufferString("=1+2\n")
	require.NoError(t, cmd.Run())
	assert.Equal(t, "3\n", out.String())

	cmd, _, errOut := program(t, "eval", "1+")
	require.Error(t, cmd.Run())
	assert.Equal(t, 2, cmd.ProcessState.ExitCode())
	assert.Contains(t, errOut.String(), "syntax error")
}

// TestMain_ASignalStopsTheProgram proves that Ctrl-C ends a server with success, after it
// stops cleanly. The log line shows that the server is up before the signal.
func TestMain_ASignalStopsTheProgram(t *testing.T) {
	t.Parallel()

	cmd, _, _ := program(t, "data", t.TempDir())
	reader, writer := io.Pipe()
	cmd.Stderr = writer
	require.NoError(t, cmd.Start())
	line := make([]byte, 256)
	n, err := reader.Read(line)
	require.NoError(t, err)
	assert.Contains(t, string(line[:n]), "serving data")
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	require.NoError(t, cmd.Process.Signal(os.Interrupt))
	assert.NoError(t, cmd.Wait())
}

// TestMain_ExitsWithSuccess runs main in this process. The testing package turns an exit
// with the code 0 into a panic, so the test sees that main exits with it.
func TestMain_ExitsWithSuccess(t *testing.T) {
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	os.Args = []string{"tsv", "eval", "1"}
	assert.PanicsWithValue(t, "unexpected call to os.Exit(0) during test", main)
}
