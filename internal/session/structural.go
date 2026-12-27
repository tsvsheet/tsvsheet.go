// Package session's structural edits: the row and column operations that change
// the grid's shape. Each one is an operation of the edit language of the engine, because
// that language reports a refused edit. The methods of a Document return the document
// unchanged instead, so a frontend could report an edit that did not happen.
package session

import (
	"strconv"
	"strings"

	"github.com/tsvsheet/go-tsvsheet"
)

// InsertRow inserts a blank row before at.Row, shifting references down.
func (s *Session) InsertRow(at tsvsheet.Address) error { return s.apply("insertRow", rowOf(at)) }

// DeleteRow removes row at.Row, turning references to it into #REF!.
func (s *Session) DeleteRow(at tsvsheet.Address) error { return s.apply("deleteRow", rowOf(at)) }

// InsertCol inserts a blank column before at.Col, shifting references right.
func (s *Session) InsertCol(at tsvsheet.Address) error { return s.apply("insertCol", colOf(at)) }

// DeleteCol removes column at.Col, turning references to it into #REF!.
func (s *Session) DeleteCol(at tsvsheet.Address) error { return s.apply("deleteCol", colOf(at)) }

// DuplicateRow duplicates row at.Row below itself: the duplicate's references
// rebase one row down and the rest of the grid shifts as InsertRow shifts it.
func (s *Session) DuplicateRow(at tsvsheet.Address) error { return s.apply("duplicateRow", rowOf(at)) }

// DuplicateCol duplicates column at.Col to its right: the duplicate's
// references rebase one column right and the rest of the grid shifts as
// InsertCol shifts it.
func (s *Session) DuplicateCol(at tsvsheet.Address) error { return s.apply("duplicateCol", colOf(at)) }

// Fill copies the cell at from across the to span with fill semantics: each
// unpinned reference shifts by the target's offset, `$`-pinned coordinates
// hold (Sheet.Fill).
func (s *Session) Fill(from tsvsheet.Address, to tsvsheet.Span) error {
	return s.apply("fill", editText(from.String()), editText(to.From.String()+":"+to.To.String()))
}

// FillDown copies the cell above at into it, as Ctrl+D does on one cell in Excel. The top
// row has no cell above, so it stays as it is.
func (s *Session) FillDown(at tsvsheet.Address) error {
	if at.Row == 0 {
		return nil
	}
	return s.Fill(tsvsheet.Address{Row: at.Row - 1, Col: at.Col}, tsvsheet.Span{From: at, To: at})
}

// FillRight copies the cell left of at into it, as Ctrl+R does on one cell in Excel. The
// first column has no cell on its left, so it stays as it is.
func (s *Session) FillRight(at tsvsheet.Address) error {
	if at.Col == 0 {
		return nil
	}
	return s.Fill(tsvsheet.Address{Row: at.Row, Col: at.Col - 1}, tsvsheet.Span{From: at, To: at})
}

// editText is one field of a line in the edit language.
type editText string

// rowOf is the row of a cell in the edit language: a number from 1.
func rowOf(at tsvsheet.Address) editText { return editText(strconv.Itoa(at.Row + 1)) }

// colOf is the column of a cell in the edit language: its letters.
func colOf(at tsvsheet.Address) editText {
	return editText(strings.TrimRight(tsvsheet.Address{Col: at.Col}.String(), "0123456789"))
}

// apply applies one operation of the edit language. A row or a column outside the sheet has
// no effect. An address that is not valid, or an edit after which a row reads as a comment, is
// refused, and the sheet stays as it was.
func (s *Session) apply(op editText, args ...editText) error {
	line := string(op)
	for _, arg := range args {
		line += "\t" + string(arg)
	}
	edits, err := tsvsheet.ParseEdits([]byte(line))
	if err != nil {
		return err
	}
	return s.change(func(d tsvsheet.Document) (tsvsheet.Document, error) {
		return tsvsheet.Apply(d, edits, s.config.Compute.Limits)
	})
}
