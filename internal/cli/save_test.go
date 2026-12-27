package cli

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

func TestEditedFile_WriteError(t *testing.T) {
	t.Parallel()

	source := sheetFile(t)
	sess, err := loadEditable(editing(source))
	require.NoError(t, err)

	// A directory path cannot be written as a file.
	err = editedFile{source: sourcePath(t.TempDir())}.Save(sess.Source())
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrWriteFile)
}

// TestEditedFile_ConfinedWrite proves the save contract: the bytes land in the
// sheet, and no staging file is left behind.
func TestEditedFile_ConfinedWrite(t *testing.T) {
	t.Parallel()

	source := sheetFile(t)
	sess, err := loadEditable(editing(source))
	require.NoError(t, err)

	require.NoError(t, sess.Save(session.SaveChecked))

	saved, err := os.ReadFile(string(source))
	require.NoError(t, err)
	assert.Equal(t, string(sess.Source()), string(saved))

	assert.Equal(t, []string{"s.tsvt"}, filesIn(t, filepath.Dir(string(source))), "the staging file is renamed away")
}

// TestEditedFile_SymlinkOutOfTheDirectoryIsRefused is the confinement contract: a
// sheet path that is a symlink pointing outside its own directory must not be
// usable to overwrite the file it points at.
func TestEditedFile_SymlinkOutOfTheDirectoryIsRefused(t *testing.T) {
	t.Parallel()

	victimDir := t.TempDir()
	victim := filepath.Join(victimDir, "precious")
	require.NoError(t, os.WriteFile(victim, []byte("do not clobber\n"), 0o600))

	sheetDir := t.TempDir()
	link := filepath.Join(sheetDir, "sheet.tsvt")
	require.NoError(t, os.Symlink(victim, link))

	sess, err := loadEditable(editing(sheetFile(t)))
	require.NoError(t, err)

	// The rename targets the link name inside the confined root; the victim
	// outside the root must be untouched either way.
	_ = editedFile{source: sourcePath(link)}.Save(sess.Source())

	after, err := os.ReadFile(victim)
	require.NoError(t, err)
	assert.Equal(t, "do not clobber\n", string(after), "the symlink target was not overwritten")
}

// TestEditedFile_BareFilenameSavesInTheWorkingDirectory covers the no-directory
// case: `tsv serve sheet.tsvt` splits to an empty dir, which must become ".".
func TestEditedFile_BareFilenameSavesInTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bare.tsvt"), []byte("1\t2\n"), 0o600))
	t.Chdir(dir)

	sess, err := loadEditable(editing(sourcePath("bare.tsvt")))
	require.NoError(t, err)
	require.NoError(t, sess.Save(session.SaveChecked))

	saved, err := os.ReadFile(filepath.Join(dir, "bare.tsvt"))
	require.NoError(t, err)
	assert.Equal(t, "1\t2\n", string(saved))
}

// TestLoadEditable_DoesNotReplaceAnotherProgramsFile proves, with real files, that a save
// compares the sheet with what was loaded, and that it creates a deleted file again.
func TestLoadEditable_DoesNotReplaceAnotherProgramsFile(t *testing.T) {
	t.Parallel()

	source := sheetFile(t)
	sess, err := loadEditable(editing(source))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(string(source), []byte("theirs\n"), 0o600))

	require.ErrorIs(t, sess.Save(session.SaveChecked), constants.ErrSaveConflict)
	assert.Equal(t, "theirs\n", readFile(t, source))
	require.NoError(t, sess.Save(session.SaveForced))
	assert.Equal(t, sampleSheet, readFile(t, source))

	require.NoError(t, os.Remove(string(source)))
	require.NoError(t, sess.Save(session.SaveChecked))
	assert.Equal(t, sampleSheet, readFile(t, source))
}

// readFile returns the content of a sheet file.
func readFile(t *testing.T, source sourcePath) string {
	t.Helper()
	data, err := os.ReadFile(string(source))
	require.NoError(t, err)
	return string(data)
}

// filesIn returns the names of the files of a directory.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

func TestSaveSheetFile_MissingDirectory(t *testing.T) {
	t.Parallel()

	err := saveSheetFile(sourcePath(filepath.Join(t.TempDir(), "absent", "s.tsvt")), []byte("1\n"))
	require.ErrorIs(t, err, tsvsheet.ErrWriteFile)
}

// TestSaveSheetFile_Mode proves F3 under any umask: a new sheet is private, and a saved
// one keeps a mode that a umask would narrow.
func TestSaveSheetFile_Mode(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "s.tsvt")
	require.NoError(t, saveSheetFile(sourcePath(path), []byte("1\n")))
	assert.Equal(t, os.FileMode(0o600), modeOfFile(t, path))

	require.NoError(t, os.Chmod(path, 0o666))
	require.NoError(t, saveSheetFile(sourcePath(path), []byte("2\n")))
	assert.Equal(t, os.FileMode(0o666), modeOfFile(t, path))
}

// modeOfFile returns the permission bits of a file.
func modeOfFile(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info.Mode().Perm()
}

// brokenDirectory is a real directory in which one step of a save fails. The write that
// fails leaves a part of the data, as a full disk does.
type brokenDirectory struct {
	*os.Root
	step string
}

var errStep = errors.New("no space left on device")

func (d brokenDirectory) WriteFile(name string, data []byte, perm os.FileMode) error {
	if d.step != "write" {
		return d.Root.WriteFile(name, data, perm)
	}
	return errors.Join(d.Root.WriteFile(name, data[:1], perm), errStep)
}

func (d brokenDirectory) Chmod(name string, mode os.FileMode) error {
	if d.step != "chmod" {
		return d.Root.Chmod(name, mode)
	}
	return errStep
}

func (d brokenDirectory) Rename(from, to string) error {
	if d.step != "rename" {
		return d.Root.Rename(from, to)
	}
	return errStep
}

// TestReplaceFile_AFailedStepLeavesOnlyTheOldSheet proves F2 for each step of a save.
func TestReplaceFile_AFailedStepLeavesOnlyTheOldSheet(t *testing.T) {
	t.Parallel()

	for _, step := range []string{"write", "chmod", "rename"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			sheet := filepath.Join(dir, "s.tsvt")
			require.NoError(t, os.WriteFile(sheet, []byte("original\n"), 0o600))
			root, err := os.OpenRoot(dir)
			require.NoError(t, err)
			t.Cleanup(func() { _ = root.Close() })

			err = replaceFile(brokenDirectory{Root: root, step: step}, "s.tsvt", []byte("replacement\n"), rand.Text)
			require.ErrorIs(t, err, tsvsheet.ErrWriteFile)
			require.ErrorIs(t, err, errStep)

			kept, err := os.ReadFile(sheet)
			require.NoError(t, err)
			assert.Equal(t, "original\n", string(kept))
			assert.Equal(t, []string{"s.tsvt"}, filesIn(t, dir), "and no staging file")
		})
	}
}

// TestSaveSheetFile_ConcurrentSavesDoNotShareStaging pins the fix for the
// fixed-staging-name race: two concurrent saves of one sheet must each publish
// their own bytes, never one another's, and never report a failure for a write
// that landed.
func TestSaveSheetFile_ConcurrentSavesDoNotShareStaging(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "race.tsvt"), []byte("0\n"), 0o600))
	payloads := []string{strings.Repeat("a\n", 20000), strings.Repeat("b\n", 20000)}
	var wg sync.WaitGroup
	errs := make([]error, len(payloads))
	for i, payload := range payloads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = saveSheetFile(sourcePath(filepath.Join(dir, "race.tsvt")), []byte(payload))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err, "save %d reported a failure", i)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "race.tsvt"))
	require.NoError(t, err)
	assert.Contains(t, payloads, string(saved), "the sheet holds one writer's bytes, whole")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no staging file survives")
}
