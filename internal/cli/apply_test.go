package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// writeSheet writes content as a .tsvt file in a fresh temp dir and returns
// its path.
func writeSheet(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sheet.tsvt")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// writeEdits writes content as an edits file next to nothing in particular.
func writeEdits(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "batch.edits")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// revisionOf is the content address the engine assigns to src.
func revisionOf(t *testing.T, src string) string {
	t.Helper()
	doc, err := tsvsheet.ParseDocument([]byte(src))
	require.NoError(t, err)
	return string(tsvsheet.Revision(doc))
}

func TestRunApply_EditsFileToSheetFile(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, outBuf, _ := streamsWith("")
	require.NoError(t, runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite))
	saved, err := os.ReadFile(sheet)
	require.NoError(t, err)
	assert.Equal(t, "1\t9\n", string(saved))
	assert.Equal(t, revisionOf(t, "1\t9\n")+"\n", outBuf.String())
}

func TestRunApply_EditsFromStdin(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	streams, _, _ := streamsWith("setCell\tA1\t7\n")
	require.NoError(t, runApply(streams, sourcePath(sheet), "-", tsvsheet.DefaultLimits(), applyWrite))
	saved, err := os.ReadFile(sheet)
	require.NoError(t, err)
	assert.Equal(t, "7\t2\n", string(saved))
}

func TestRunApply_SheetStdinWritesResultToStdout(t *testing.T) {
	t.Parallel()

	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, outBuf, errBuf := streamsWith("1\t2\n")
	require.NoError(t, runApply(streams, "-", sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite))
	assert.Equal(t, "1\t9\n", outBuf.String())
	assert.Contains(t, errBuf.String(), revisionOf(t, "1\t9\n"))
}

func TestRunApply_BothStdinRefused(t *testing.T) {
	t.Parallel()

	streams, _, _ := streamsWith("")
	err := runApply(streams, "-", "-", tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, constants.ErrApplyBothStdin)
}

func TestRunApply_BaseMismatchRefusesAndLeavesFile(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "#.base\t"+strings.Repeat("0", 64)+"\nsetCell\tB1\t9\n")
	streams, _, _ := streamsWith("")
	err := runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrEditsBase)
	saved, readErr := os.ReadFile(sheet)
	require.NoError(t, readErr)
	assert.Equal(t, "1\t2\n", string(saved))
}

func TestRunApply_BaseMatchApplies(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "#.base\t"+revisionOf(t, "1\t2\n")+"\nsetCell\tB1\t9\n")
	streams, _, errBuf := streamsWith("")
	require.NoError(t, runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite))
	assert.NotContains(t, errBuf.String(), noBaseNotice)
}

func TestRunApply_NoBaseNoticeOnStderr(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, _, errBuf := streamsWith("")
	require.NoError(t, runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite))
	assert.Contains(t, errBuf.String(), noBaseNotice)
}

func TestRunApply_CheckDryRunLeavesFileAndPrintsRevision(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, outBuf, _ := streamsWith("")
	require.NoError(
		t,
		runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyCheckOnly),
	)
	saved, err := os.ReadFile(sheet)
	require.NoError(t, err)
	assert.Equal(t, "1\t2\n", string(saved))
	assert.Equal(t, revisionOf(t, "1\t9\n")+"\n", outBuf.String())
}

func TestRunApply_CheckDryRunStillRefusesBadBase(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "#.base\t"+strings.Repeat("0", 64)+"\nsetCell\tB1\t9\n")
	streams, _, _ := streamsWith("")
	err := runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyCheckOnly)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrEditsBase)
}

func TestRunApply_MalformedEditsRefused(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "nope\tA1\n")
	streams, _, _ := streamsWith("")
	err := runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrEditsOp)
}

func TestRunApply_MissingSheetFile(t *testing.T) {
	t.Parallel()

	edits := writeEdits(t, "setCell\tA1\tx\n")
	streams, _, _ := streamsWith("")
	err := runApply(streams, "/no/such.tsvt", sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

func TestRunApply_MissingEditsFile(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	streams, _, _ := streamsWith("")
	err := runApply(streams, sourcePath(sheet), "/no/such.edits", tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

func TestRunApply_MalformedSheetRefused(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "=(\n")
	edits := writeEdits(t, "setCell\tA1\tx\n")
	streams, _, _ := streamsWith("")
	err := runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)
}

func TestRunApply_BareFilenameSavesInCurrentDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bare.tsvt"), []byte("1\t2\n"), 0o600))
	t.Chdir(dir)
	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, _, _ := streamsWith("")
	require.NoError(t, runApply(streams, "bare.tsvt", sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite))
	saved, err := os.ReadFile(filepath.Join(dir, "bare.tsvt"))
	require.NoError(t, err)
	assert.Equal(t, "1\t9\n", string(saved))
}

func TestCLI_Apply(t *testing.T) {
	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "setCell\tB1\t9\n")
	_, err := runCLI(t, cmdApply, sheet, edits)
	require.NoError(t, err)
	saved, readErr := os.ReadFile(sheet)
	require.NoError(t, readErr)
	assert.Equal(t, "1\t9\n", string(saved))
}

func TestCLI_ApplyCheckFlag(t *testing.T) {
	sheet := writeSheet(t, "1\t2\n")
	edits := writeEdits(t, "setCell\tB1\t9\n")
	_, err := runCLI(t, cmdApply, "--check", sheet, edits)
	require.NoError(t, err)
	saved, readErr := os.ReadFile(sheet)
	require.NoError(t, readErr)
	assert.Equal(t, "1\t2\n", string(saved))
}

// TestCLI_ApplyStdinSheetThroughEndOfFlags pins the documented stdin-sheet
// invocation end to end: a bare "-" swallows the positionals behind it, so the
// form the help prints is the "--" form, and it must work.
func TestCLI_ApplyStdinSheetThroughEndOfFlags(t *testing.T) {
	edits := writeEdits(t, "setCell\tB1\t9\n")
	out, err := runPiped(t, "1\t2\n", cmdApply, "--", "-", edits)
	require.NoError(t, err)
	assert.Equal(t, "1\t9\n", out)
}

func TestCLI_ApplyEditsOnStdin(t *testing.T) {
	sheet := writeSheet(t, "1\t2\n")
	_, err := runPiped(t, "setCell\tA1\t7\n", cmdApply, sheet)
	require.NoError(t, err)
	saved, readErr := os.ReadFile(sheet)
	require.NoError(t, readErr)
	assert.Equal(t, "7\t2\n", string(saved))
}

func TestRunApply_EditsReadFailure(t *testing.T) {
	t.Parallel()

	sheet := writeSheet(t, "1\t2\n")
	streams := Streams{In: failReader{}, Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}
	err := runApply(streams, sourcePath(sheet), "-", tsvsheet.DefaultLimits(), applyWrite)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrReadInput)
}

// TestRunApply_PreservesTheSheetFileMode pins that an edit is an edit, not a
// permission change: a world-readable sheet stays world-readable.
func TestRunApply_PreservesTheSheetFileMode(t *testing.T) {
	sheet := writeSheet(t, "1\t2\n")
	require.NoError(t, os.Chmod(sheet, 0o644))
	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, _, _ := streamsWith("")
	require.NoError(t, runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite))
	info, err := os.Stat(sheet)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())
}

// TestRunApply_SaveFailureLeavesTheSheetIntact saves into a directory that refuses new
// files.
func TestRunApply_SaveFailureLeavesTheSheetIntact(t *testing.T) {
	t.Parallel()

	// The name is valid, but no longer name is, so the staging file cannot be created. A
	// read-only directory would not stop root.
	sheet := filepath.Join(t.TempDir(), strings.Repeat("s", 250)+".tsvt")
	require.NoError(t, os.WriteFile(sheet, []byte("1\t2\n"), 0o600))
	edits := writeEdits(t, "setCell\tB1\t9\n")
	streams, out, _ := streamsWith("")
	err := runApply(streams, sourcePath(sheet), sourcePath(edits), tsvsheet.DefaultLimits(), applyWrite)
	require.ErrorIs(t, err, tsvsheet.ErrWriteFile)
	assert.Empty(t, out.String(), "no revision of a sheet that is not saved")
	saved, err := os.ReadFile(sheet)
	require.NoError(t, err)
	assert.Equal(t, "1\t2\n", string(saved))
}

// TestRunApply_ReportsAnOutputFailure proves that a lost result is an error, in each of
// the three places where apply writes one.
func TestRunApply_ReportsAnOutputFailure(t *testing.T) {
	t.Parallel()

	const batch = "setCell\tB1\t9\n"
	sheet, edits := sourcePath(writeSheet(t, "1\t2\n")), sourcePath(writeEdits(t, batch))
	limits := tsvsheet.DefaultLimits()
	broken := Streams{In: strings.NewReader("1\t2\n"), Out: failWriter{}, Err: io.Discard}
	require.ErrorIs(t, runApply(broken, sheet, edits, limits, applyCheckOnly), tsvsheet.ErrWriteFile)
	require.ErrorIs(t, runApply(broken, sheet, edits, limits, applyWrite), tsvsheet.ErrWriteFile)
	assert.ErrorIs(t, runApply(broken, "-", edits, limits, applyWrite), tsvsheet.ErrWriteFile)
}
