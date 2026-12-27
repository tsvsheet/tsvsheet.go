package session

import (
	"bytes"
	"errors"
	"io/fs"

	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// Store is where a sheet is kept.
type Store interface {
	// Load returns what the store holds. For a sheet that is gone, its error is
	// fs.ErrNotExist.
	Load() ([]byte, error)
	// Save replaces what the store holds. When it fails, the store keeps what it had.
	Save(data []byte) error
}

// SaveMode says what a save does when another program changed the stored sheet.
type SaveMode int

// The save modes.
const (
	SaveChecked SaveMode = iota // refuse the save
	SaveForced                  // replace the changes of the other program
)

// Save writes the sheet to its store.
//
// Contract:
//   - V1: an edit during a save waits for the save. The edit then counts as unsaved.
//   - V2: SaveChecked fails with ErrSaveConflict when the stored sheet differs from what the
//     session last loaded or saved. A stored sheet that is gone is no conflict: the save
//     creates it again.
//   - V3: a save that fails leaves the changes unsaved.
//
// Another program can still change the stored sheet between the comparison and the write.
// A plain file has no operation that closes that gap.
func (s *Session) Save(mode SaveMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Store == nil {
		return tsvsheet.ErrWriteFile.With(nil, "message", "this session has no store")
	}
	if err := s.conflict(mode); err != nil {
		return err
	}
	text := s.doc.Text()
	if err := s.config.Store.Save(text); err != nil {
		return err
	}
	s.clean, s.stored, s.isDirty = text, text, false
	return nil
}

// conflict returns the error of a save that would replace the changes of another program.
func (s *Session) conflict(mode SaveMode) error {
	if mode == SaveForced {
		return nil
	}
	current, err := s.config.Store.Load()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case !bytes.Equal(current, s.stored):
		return constants.ErrSaveConflict.With(nil)
	default:
		return nil
	}
}
