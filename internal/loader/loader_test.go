package loader_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/loader"
)

// write creates a file (making parent directories) under dir.
func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// ---- FS (confined via os.Root) ------------------------------------------

func TestFS_ConfinedResolvesWithinRoot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, "child.tsvt", "=output(42)\n")
	ld := loader.FS(loader.Dir(dir), tsvsheet.DefaultLimits())

	sub, resolved, err := ld("main.tsvt", "child.tsvt")
	require.NoError(t, err)
	assert.Equal(t, tsvsheet.Path("child.tsvt"), resolved) // root-relative
	assert.Equal(t, "42", sub.Compute()[0][0])
}

func TestFS_AbsoluteAndEscapeAreRefused(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, "in.tsvt", "1\n")
	ld := loader.FS(loader.Dir(dir), tsvsheet.DefaultLimits())

	_, _, absErr := ld("main.tsvt", "/etc/hosts")
	require.ErrorIs(t, absErr, constants.ErrReferenceRooted)
	_, _, upErr := ld("main.tsvt", "../escape.tsvt")
	require.Error(t, upErr) // …and a `..` traversal out of root
}

// TestFS_AbsoluteReferenceNeverReadsAFileInside proves that a rooted reference is refused
// even when a file of that name is under the root: joining the two paths would read it.
func TestFS_AbsoluteReferenceNeverReadsAFileInside(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, "etc/x.tsvt", "=output(1)\n")
	ld := loader.FS(loader.Dir(dir), tsvsheet.DefaultLimits())

	_, _, err := ld("main.tsvt", "/etc/x.tsvt")
	require.ErrorIs(t, err, constants.ErrReferenceRooted)
	_, resolved, err := ld("main.tsvt", "etc/x.tsvt")
	require.NoError(t, err)
	assert.Equal(t, tsvsheet.Path(filepath.Join("etc", "x.tsvt")), resolved)
}

// TestFS_EmptyReference proves that a reference to nothing is refused, not a crash.
func TestFS_EmptyReference(t *testing.T) {
	t.Parallel()

	_, _, err := loader.FS(loader.Dir(t.TempDir()), tsvsheet.DefaultLimits())("main.tsvt", "")
	require.ErrorIs(t, err, constants.ErrNotRegular)
}

func TestFS_MissingFile(t *testing.T) {
	t.Parallel()

	ld := loader.FS(loader.Dir(t.TempDir()), tsvsheet.DefaultLimits())
	_, _, err := ld("main.tsvt", "absent.tsvt")
	require.Error(t, err)
}

func TestFS_OpenRootFails(t *testing.T) {
	t.Parallel()

	ld := loader.FS(loader.Dir(filepath.Join(t.TempDir(), "does-not-exist")), tsvsheet.DefaultLimits())
	_, _, err := ld("main.tsvt", "child.tsvt")
	require.Error(t, err)
}

func TestFS_DirectoryIsRefused(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "nested"), 0o750))
	ld := loader.FS(loader.Dir(dir), tsvsheet.DefaultLimits())

	_, _, err := ld("main.tsvt", "nested")
	require.ErrorIs(t, err, constants.ErrNotRegular)
}

func TestFS_ParseError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, "bad.tsvt", "=sum(\n")
	ld := loader.FS(loader.Dir(dir), tsvsheet.DefaultLimits())

	_, _, err := ld("main.tsvt", "bad.tsvt")
	require.Error(t, err)
}

// ---- Unconfined (any path) ----------------------------------------------

func TestUnconfined_BareResolvesBesideTheTopSheet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, "child.tsvt", "=output(9)\n")
	ld := loader.Unconfined(tsvsheet.DefaultLimits())

	sub, resolved, err := ld(tsvsheet.Path(filepath.Join(dir, "main.tsvt")), "child.tsvt")
	require.NoError(t, err)
	assert.Equal(t, tsvsheet.Path(filepath.Join(dir, "child.tsvt")), resolved)
	assert.Equal(t, "9", sub.Compute()[0][0])
}

func TestUnconfined_RelativeFromSubdirBase(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, "sub/leaf.tsvt", "=output(7)\n")
	ld := loader.Unconfined(tsvsheet.DefaultLimits())

	_, resolved, err := ld(tsvsheet.Path(filepath.Join(dir, "sub", "mid.tsvt")), "leaf.tsvt")
	require.NoError(t, err)
	assert.Equal(t, tsvsheet.Path(filepath.Join(dir, "sub", "leaf.tsvt")), resolved)
}

// TestUnconfined_SheetInTheWorkingDirectory proves that a sheet outside the directory of
// the top sheet resolves its own references beside itself. A bare base used to mean the
// directory of the top sheet, so a file of the same name there was read instead.
func TestUnconfined_SheetInTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "mid.tsvt", "=output(0)\n")
	write(t, dir, "leaf.tsvt", "=output(1)\n")
	write(t, dir, "sub/leaf.tsvt", "=output(2)\n")
	t.Chdir(dir)
	ld := loader.Unconfined(tsvsheet.DefaultLimits())

	_, mid, err := ld(tsvsheet.Path(filepath.Join("sub", "main.tsvt")), "../mid.tsvt")
	require.NoError(t, err)
	leaf, resolved, err := ld(mid, "leaf.tsvt")
	require.NoError(t, err)
	assert.Equal(t, tsvsheet.Path("leaf.tsvt"), resolved)
	assert.Equal(t, "1", leaf.Compute()[0][0])
}

func TestUnconfined_AbsoluteAndEscapeAllowed(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	abs := write(t, dir, "abs.tsvt", "=output(1)\n")
	ld := loader.Unconfined(tsvsheet.DefaultLimits())

	_, resolved, err := ld("main.tsvt", tsvsheet.Path(abs))
	require.NoError(t, err)
	assert.Equal(t, tsvsheet.Path(abs), resolved)
}

func TestUnconfined_MissingFile(t *testing.T) {
	t.Parallel()

	ld := loader.Unconfined(tsvsheet.DefaultLimits())
	_, _, err := ld("main.tsvt", "absent.tsvt")
	require.Error(t, err)
}

// TestLoader_RefusesOverBudgetSiblings pins the 018 side door: a referenced
// sheet pays the same resident budget as the sheet that names it — the
// adversary's reproduction, where a one-cell sheet referencing an over-budget
// sibling materialized what the direct load refuses. Both modes refuse with
// ErrDocTooLarge naming the sibling; a raised budget loads it.
func TestLoader_RefusesOverBudgetSiblings(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big.tsvt"), []byte("1\t2\n3\t4\n5\t6\n"), 0o600))
	tight := tsvsheet.DefaultLimits()
	tight.ResidentCells = 2

	for name, ld := range map[string]tsvsheet.Loader{
		"fs":         loader.FS(loader.Dir(dir), tight),
		"unconfined": loader.Unconfined(tight),
	} {
		base := tsvsheet.Path("a.tsvt")
		if name == "unconfined" {
			base = tsvsheet.Path(filepath.Join(dir, "a.tsvt"))
		}
		_, _, err := ld(base, "big.tsvt")
		require.ErrorIs(t, err, tsvsheet.ErrDocTooLarge, "%s must refuse the over-budget sibling", name)
		assert.Contains(t, err.Error(), "big.tsvt", "%s names the refused sheet", name)
	}

	raised := tight
	raised.ResidentCells = 6
	sheet, _, err := loader.FS(loader.Dir(dir), raised)("a.tsvt", "big.tsvt")
	require.NoError(t, err, "the same sibling under a raised budget loads")
	assert.Equal(t, tsvsheet.Grid{{"1", "2"}, {"3", "4"}, {"5", "6"}}, sheet.Source())
}
