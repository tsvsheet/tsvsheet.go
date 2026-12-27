package cli

import (
	"crypto/rand"
	"os"
	"path/filepath"

	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// editedFile is the file that an editing session loads its sheet from and saves it to.
type editedFile struct{ source sourcePath }

// Load reads the file.
func (f editedFile) Load() ([]byte, error) {
	src, err := os.ReadFile(filepath.Clean(string(f.source)))
	if err != nil {
		return nil, constants.ErrOpenFile.With(err)
	}
	return src, nil
}

// Save replaces the file, as saveSheetFile does.
func (f editedFile) Save(data []byte) error { return saveSheetFile(f.source, data) }

// saveSheetFile replaces the sheet file with data.
//
// Contract:
//   - F1: the write is confined to the directory of the sheet. A sheet path that is a
//     symlink out of that directory does not overwrite the file that it points at.
//   - F2: a failure leaves the previous sheet as it was, and no staging file.
//   - F3: the sheet keeps its mode. A new sheet is private.
//
// The bytes land in a staging file that is then renamed over the sheet. A plain
// os.WriteFile truncates first, so a process that dies in the write destroys the sheet.
func saveSheetFile(source sourcePath, data []byte) error {
	dir, file := filepath.Split(filepath.Clean(string(source)))
	root, err := os.OpenRoot(filepath.Clean(dir))
	if err != nil {
		return tsvsheet.ErrWriteFile.With(err, dir)
	}
	defer func() { _ = root.Close() }()
	return replaceFile(root, sheetName(file), data, rand.Text)
}

// sheetName is a sheet's base name within its directory.
type sheetName string

// directory is the part of *os.Root that a save uses.
type directory interface {
	Stat(name string) (os.FileInfo, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
	Chmod(name string, mode os.FileMode) error
	Rename(from, to string) error
	Remove(name string) error
}

// replaceFile writes data to a staging file in dir, and renames it to file. The staging
// file is in the same directory, because a rename works within one filesystem. Its name
// ends with a new suffix.
func replaceFile(dir directory, file sheetName, data []byte, suffix func() string) error {
	staging := stagingName(file, sheetName(suffix()))
	if err := stage(dir, staging, data, modeOf(dir, file)); err != nil {
		_ = dir.Remove(string(staging))
		return tsvsheet.ErrWriteFile.With(err, string(file))
	}
	if err := dir.Rename(string(staging), string(file)); err != nil {
		_ = dir.Remove(string(staging))
		return tsvsheet.ErrWriteFile.With(err, string(file))
	}
	return nil
}

// stage writes the staging file with a mode. The system takes the bits of the umask from
// the mode of a new file, so stage sets the mode again.
func stage(dir directory, staging sheetName, data []byte, mode os.FileMode) error {
	if err := dir.WriteFile(string(staging), data, mode); err != nil {
		return err
	}
	return dir.Chmod(string(staging), mode)
}

// stagingName returns a new name for each save. With a fixed name, two saves of one sheet
// at the same time would write the same staging file, and one could publish the bytes of
// the other.
func stagingName(file, suffix sheetName) sheetName { return file + ".tsv-save." + suffix }

// modeOf is the mode a save writes: the sheet's current mode when it exists,
// so an ordinary 0644 sheet is not silently tightened to 0600 by an edit, and
// the private default for a sheet being created.
func modeOf(dir directory, file sheetName) os.FileMode {
	info, err := dir.Stat(string(file))
	if err != nil {
		return filePerm
	}
	return info.Mode().Perm()
}

// filePerm is the mode for a saved spreadsheet file.
const filePerm = 0o600
