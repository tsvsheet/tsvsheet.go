// Package loader is the filesystem tsvsheet.Loader for embedded sub-sheets and
// cross-sheet references. Two modes trade safety for reach:
//
//   - FS (the secure default) confines every reference to a root directory via
//     os.Root — a bare or relative path resolves within root, and an absolute
//     path, a `..` escape, or a symlink out of root is rejected (#REF!).
//   - Unconfined resolves any path — bare/relative against the referencing
//     sheet's own directory, absolute as given — for operators who deliberately
//     reference sheets outside the tree (enabled by a CLI flag).
//
// Both load regular files only: a reference to a FIFO or a device is refused, never
// waited for.
//
// The engine (the go-tsvsheet library) stays filesystem-free; a frontend injects one of
// these loaders.
package loader

import (
	"io"
	"os"
	"path/filepath"

	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/regular"
)

// Dir is the directory that FS confines every reference to.
type Dir string

// sheetFile is the shape parse needs from an opened sheet: sequential reads
// for buffering, positional reads for the census, and a size. *os.File has
// it; the seam keeps every failure branch reachable from a test.
type sheetFile interface {
	io.Reader
	io.ReaderAt
	Stat() (os.FileInfo, error)
}

// FS returns a tsvsheet.Loader confined to root via os.Root: a reference resolves
// relative to the referencing sheet's own directory, and anything escaping root
// (an absolute path, a `..` traversal, a symlink out) is refused. The root is
// opened per call, so an unopenable root surfaces as a load error (#REF!).
// Every load is bounded by limits (spec 018): a referenced sheet over the
// resident budget refuses via the census — the side door pays the same toll
// as the front door, in O(index) memory before any buffering.
func FS(root Dir, limits tsvsheet.Limits) tsvsheet.Loader {
	return func(base, ref tsvsheet.Path) (tsvsheet.Sheet, tsvsheet.Path, error) {
		if isRooted(ref) {
			return tsvsheet.Sheet{}, "", constants.ErrReferenceRooted.With(nil, "reference", string(ref))
		}
		confined, err := os.OpenRoot(string(root))
		if err != nil {
			return tsvsheet.Sheet{}, "", err
		}
		defer func() { _ = confined.Close() }()
		return load(confined.OpenFile, beside(base, ref), limits)
	}
}

// Unconfined returns a tsvsheet.Loader that reads any path: an absolute reference
// as given, a relative one against the directory of the referencing sheet. It is
// the opt-in escape hatch for referencing sheets outside the tree. The base of the
// top sheet must be the path that the sheet was opened with, so that every path
// here, base or resolved, is relative to one place: the working directory. Loads
// are budget-bounded exactly as FS's are.
func Unconfined(limits tsvsheet.Limits) tsvsheet.Loader {
	return func(base, ref tsvsheet.Path) (tsvsheet.Sheet, tsvsheet.Path, error) {
		target := tsvsheet.Path(filepath.Clean(string(ref)))
		if !filepath.IsAbs(string(ref)) {
			target = beside(base, ref)
		}
		return load(os.OpenFile, target, limits)
	}
}

// beside resolves a relative reference against the directory of the sheet that
// makes it.
func beside(base, ref tsvsheet.Path) tsvsheet.Path {
	return tsvsheet.Path(filepath.Join(filepath.Dir(string(base)), string(ref)))
}

// isRooted reports whether a reference names its own starting point — a leading
// separator or, on Windows, a volume — instead of being relative to a sheet.
// filepath.IsAbs is not enough: on Windows it is false for `\x` and for `C:x`.
// Joining a rooted reference would drop its root and read another file.
func isRooted(ref tsvsheet.Path) bool {
	return filepath.VolumeName(string(ref)) != "" || (ref != "" && os.IsPathSeparator(ref[0]))
}

// load opens the regular file at target and parses it as a sheet.
func load(open regular.Opener, target tsvsheet.Path, limits tsvsheet.Limits) (tsvsheet.Sheet, tsvsheet.Path, error) {
	file, err := regular.Open(open, regular.Path(target))
	if err != nil {
		return tsvsheet.Sheet{}, "", err
	}
	defer func() { _ = file.Close() }()
	return parse(file, target, limits)
}

// parse reads and parses a sheet from file bounded by limits; target is its
// resolved path, used for cycle detection and as the base for the sub-sheet's
// own references. The census vets the open file through ReadAt BEFORE any
// buffering — ReadAt is positional, so the read offset survives for the
// buffering that follows an in-budget verdict — and the buffered bytes parse
// through the bounded form, so a file that grew between the two is still
// refused.
func parse(file sheetFile, target tsvsheet.Path, limits tsvsheet.Limits) (tsvsheet.Sheet, tsvsheet.Path, error) {
	info, err := file.Stat()
	if err != nil {
		return tsvsheet.Sheet{}, "", err
	}
	census, err := tsvsheet.Census(tsvsheet.ByteSource{ReadAt: file, Size: info.Size()})
	if err != nil {
		return tsvsheet.Sheet{}, "", err
	}
	if census.Cells > limits.EffectiveResidentCells() {
		return tsvsheet.Sheet{}, "", tsvsheet.ErrDocTooLarge.With(nil,
			"cells", census.Cells, "budget", limits.EffectiveResidentCells(), "sheet", string(target))
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return tsvsheet.Sheet{}, "", err
	}
	parsed, err := tsvsheet.ParseWith(data, limits)
	return parsed, target, err
}
