// Package regular opens regular files, and only those. A path that a sheet or a
// request names can be a FIFO, a device or a directory. Opening a FIFO blocks until
// a writer comes, and a device can have no end, so both must be refused without
// waiting for them.
package regular

import (
	"os"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// Path is the path of the file to open, as its Opener reads it.
type Path string

// Opener opens a path with flags. Both os.OpenFile and the OpenFile method of an
// os.Root are one, so the caller chooses how far a path can reach.
type Opener func(name string, flag int, perm os.FileMode) (*os.File, error)

// Open opens the regular file at path for reading. It never waits for a writer.
// Any other kind of file is ErrNotRegular. The mode is that of the open file, so
// a file that is replaced after a check cannot get past it.
func Open(open Opener, path Path) (*os.File, error) {
	file, err := open(string(path), openFlags, 0)
	if err != nil {
		return nil, err
	}
	if err := check(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// check refuses an open file that is not a regular file.
func check(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return constants.ErrNotRegular.With(nil, "file", file.Name())
	}
	return nil
}
