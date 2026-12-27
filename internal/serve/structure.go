// Package serve's structural-edit endpoint: the row/column insert, delete,
// duplicate and fill operations the browser editor issues, kept apart from the
// read/compute handlers because each one mutates the sheet.
package serve

import (
	"net/http"

	"github.com/tsvsheet/go-tsvsheet"
)

// structureOp names a structural edit: inserting or deleting a row or column,
// relative to a cell.
type (
	structureOp string
	// structureRequest is the POST /api/structure body: the op and the 0-based cell
	// it is relative to.
	structureRequest struct {
		Op  structureOp `json:"op"`
		Row int         `json:"row"`
		Col int         `json:"col"`
	}
)

// handleStructure applies a structural edit and returns the new state. An unknown op is a
// 400. An edit that the session refuses, such as one with a negative row, is a 422.
func (srv Server) handleStructure(w http.ResponseWriter, r *http.Request) {
	var req structureRequest
	if !decode(w, r, &req) {
		return
	}
	edit, err := srv.structuralEdit(req.Op)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := edit(tsvsheet.Address{Row: req.Row, Col: req.Col}); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, srv.session.Snapshot())
}

// structuralEdit returns the edit that an op names, or ErrInvalidValue for an op that this
// server does not have.
func (srv Server) structuralEdit(op structureOp) (func(tsvsheet.Address) error, error) {
	switch op {
	case opInsertRow:
		return srv.session.InsertRow, nil
	case opDeleteRow:
		return srv.session.DeleteRow, nil
	case opInsertCol:
		return srv.session.InsertCol, nil
	case opDeleteCol:
		return srv.session.DeleteCol, nil
	case opDuplicateRow:
		return srv.session.DuplicateRow, nil
	case opDuplicateCol:
		return srv.session.DuplicateCol, nil
	case opFillDown:
		return srv.session.FillDown, nil
	case opFillRight:
		return srv.session.FillRight, nil
	default:
		return nil, tsvsheet.ErrInvalidValue.With(nil, "op", string(op))
	}
}
