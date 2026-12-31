package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// TestCLI_MaxCellsCap proves --max-cells narrows the OOM cap that the render
// command threads into the compute pass: with a 5-cell budget a SEQUENCE(10) is
// rejected. Nothing global is mutated, so the test is safe to run in parallel.
func TestCLI_MaxCellsCap(t *testing.T) {
	t.Parallel()

	path := writeTemp(t, "big.tsvt", "=sequence(10)\n")
	out, err := runCLI(t, "--max-cells", "5", "render", path)
	require.NoError(t, err)
	assert.Contains(t, out, "#LIMIT!") // 10 cells exceeds the 5-cell cap: a budget refusal (§6)
}

func TestCommand_HasAllCommands(t *testing.T) {
	t.Parallel()

	env := processEnv()
	env.Version = "v1"
	cmd := Command(env)
	assert.Equal(t, name, cmd.Name)
	assert.Equal(t, "v1", cmd.Version)

	names := make([]string, len(cmd.Commands))
	for i, c := range cmd.Commands {
		names[i] = c.Name
	}
	assert.ElementsMatch(
		t,
		[]string{
			cmdRender, cmdParse, cmdFromJSON, cmdCheck, cmdExplain,
			cmdEval, cmdApply, cmdServe, cmdData, cmdTUI, cmdComplete, cmdMan,
		},
		names,
	)
}

func TestCLI_AllowAnyPaths(t *testing.T) {
	// A sheet cross-referencing an absolute path outside its own directory:
	// confined (default) refuses it (#REF!); --allow-any-paths reads it.
	ext := writeTemp(t, "ext.tsvt", "99\n")
	main := writeTemp(t, "main.tsvt", "=\""+ext+"\"!A1\n")

	confined, err := runCLI(t, "render", main)
	require.NoError(t, err)
	assert.Contains(t, confined, "#REF!")

	unconfined, err := runCLI(t, "render", "--allow-any-paths", main)
	require.NoError(t, err)
	assert.Contains(t, unconfined, "99")
}

func TestReadAll_Error(t *testing.T) {
	t.Parallel()

	_, err := readAll(failReader{})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrReadInput)
}

// TestLoggerFlags_AreNotSharedBetweenCommands guards the fix for a data race:
// --log-level/--log-format used to write through a Destination pointing at a
// package-level LoggerConfig, so every root command in the process shared one
// word. Two commands parsed concurrently raced on it, and the later parse
// silently redefined the earlier command's logging. Run under -race, two
// parallel root commands carrying DIFFERENT values are the regression probe.
func TestLoggerFlags_AreNotSharedBetweenCommands(t *testing.T) {
	t.Parallel()

	sheet := writeTemp(t, "log.tsvt", "1\n")
	for _, level := range []string{"debug", "error"} {
		t.Run(level, func(t *testing.T) {
			t.Parallel()
			out, err := runCLI(t, "--log-level", level, "render", sheet)
			require.NoError(t, err)
			assert.Contains(t, out, "1")
		})
	}
}

// TestMain_ExitCodesAndRecords proves M1 to M3: the exit code of each kind of outcome,
// one record for an error, no second record after help or diagnostics, and an output that
// holds only the result.
func TestMain_ExitCodesAndRecords(t *testing.T) {
	t.Parallel()

	const record = "level=ERROR msg=tsv"
	for _, c := range []struct {
		name string
		in   string
		out  string
		says string
		args []string
		logs int
		code ExitCode
	}{
		{name: "a result", args: []string{cmdRender}, in: "=1+1\n", out: "2\n"},
		{name: "a syntax error", args: []string{cmdRender}, in: "=sum(\n", code: 2, logs: 1, says: "syntax error"},
		{name: "a missing file", args: []string{cmdRender, "/no/such.tsvt"}, code: 1, logs: 1, says: "no/such.tsvt"},
		{name: "diagnostics", args: []string{cmdCheck}, in: "=bogus(A1)\n", code: 1, says: "A1: unknown function"},
		{name: "a syntax error in check", args: []string{cmdCheck}, in: "=sum(\n", code: 2, says: "syntax error"},
		{name: "a missing argument", args: []string{cmdData}, code: 2, says: "USAGE:"},
		{name: "an unknown flag", args: []string{cmdRender, "--frmat"}, code: 2, logs: 1, says: "-frmat"},
		{name: "an extra argument", args: []string{cmdRender, "-", "b"}, code: 2, logs: 1, says: "unexpected b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			env := processEnv()
			env.In, env.Out, env.Err = strings.NewReader(c.in), &out, &errOut
			assert.Equal(t, c.code, Main(t.Context(), env, append([]string{name}, c.args...)))
			assert.Equal(t, c.out, out.String())
			assert.Contains(t, errOut.String(), c.says)
			assert.Equal(t, c.logs, strings.Count(errOut.String(), record))
		})
	}
}

// TestCheckGlobals_RefusesAValueWithoutAMeaning proves that a mistyped global flag stops
// the program. The program ignored such a value before.
func TestCheckGlobals_RefusesAValueWithoutAMeaning(t *testing.T) {
	t.Parallel()

	for _, flag := range [][]string{
		{"--" + flagLogLevel, "loud"}, {"--" + flagLogFormat, "xml"}, {"--" + flagMaxCells, "-1"},
	} {
		_, err := runPiped(t, "1\n", append(flag, cmdRender)...)
		assert.ErrorIs(t, err, constants.ErrInvalidFlag, flag[0])
	}
}

// TestLogFormat_ReachesTheRecord proves that the logging flags shape the record of an
// error.
func TestLogFormat_ReachesTheRecord(t *testing.T) {
	t.Parallel()

	var errOut bytes.Buffer
	env := processEnv()
	env.Err = &errOut
	require.Equal(
		t,
		exitError,
		Main(t.Context(), env, []string{name, "--" + flagLogFormat, "json", cmdRender, "/no/such"}),
	)
	assert.True(t, strings.HasPrefix(errOut.String(), "{"), errOut.String())
}

func TestMaxCellsFlag_ZeroKeepsTheEngineDefaults(t *testing.T) {
	t.Parallel()

	flag := maxCellsFlag()
	require.NotNil(t, flag)
	assert.Equal(t, flagMaxCells, flag.Names()[0])

	out, err := runCLI(t, "render", writeTemp(t, "seq.tsvt", "=sequence(10)\n"))
	require.NoError(t, err)
	assert.NotContains(t, out, "#VALUE!", "no --max-cells means the generous defaults, not zero")
}

func TestExitCode(t *testing.T) {
	t.Parallel()

	assert.Equal(t, exitOK, exitCode(nil))
	assert.Equal(t, exitSyntaxError, exitCode(tsvsheet.ErrSyntax.With(nil)))
	assert.Equal(t, exitError, exitCode(constants.ErrDiagnostics.With(nil)))
	assert.Equal(t, exitError, exitCode(errors.New("boom")))
}

// TestCLI_AllowAnyPaths_SheetsOutsideTheTopDirectory proves that a sheet in the working
// directory reads the files beside it, also when the top sheet is in another directory
// that has a file of the same name.
func TestCLI_AllowAnyPaths_SheetsOutsideTheTopDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o750))
	for file, content := range map[string]string{
		"sub/main.tsvt": "=sheet(\"../mid.tsvt\")\n",
		"mid.tsvt":      "=output(sheet(\"leaf.tsvt\"))\n",
		"leaf.tsvt":     "=output(\"right\")\n",
		"sub/leaf.tsvt": "=output(\"wrong\")\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600))
	}
	t.Chdir(dir)

	out, err := runCLI(t, "render", "--allow-any-paths", "sub/main.tsvt")
	require.NoError(t, err)
	assert.Contains(t, out, "right")
}
