// Package session is the stateful editing model shared by every interactive
// frontend (serve, tui): one spreadsheet — a .tsvt grid of literal and formula
// cells — recomputed through the engine (the go-tsvsheet library) after each edit. It is
// the repo's one sanctioned pointer-receiver type: it wraps mutable state
// guarded for concurrent use, so a single Session backs the HTTP handlers and
// the TUI model alike.
package session

import (
	"bytes"
	"sync"
	"time"

	"github.com/tsvsheet/go-tsvsheet"
)

// Session is a mutable spreadsheet. Its methods are safe for concurrent use.
type Session struct {
	view         tsvsheet.View
	doc          tsvsheet.Document
	computed     tsvsheet.Grid
	diagnostics  []tsvsheet.Diagnostic
	clean        []byte
	stored       []byte
	config       Config
	computedWith tsvsheet.ComputeOptions
	tick         int
	mu           sync.Mutex
	isDirty      bool
}

// Config is what a session computes and saves its sheet with. Each field has a default.
type Config struct {
	// Now is the clock that each compute reads once. The default is the system clock.
	Now func() time.Time
	// ClearImports drops the cached imports, so that the next compute fetches them again.
	// The default does nothing.
	ClearImports func()
	// Store is where Save writes the sheet. Without a store, Save fails.
	Store Store
	// Compute holds the loader, the base path, the fetcher and the limits of the sheet.
	// The session sets the time and the tick itself. The default resolves no reference to
	// another sheet and no import, and has the default limits of the engine.
	Compute tsvsheet.ComputeOptions
}

// withDefaults returns the configuration with each default filled in.
func (c Config) withDefaults() Config {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.ClearImports == nil {
		c.ClearImports = func() {}
	}
	if c.Compute.Limits == (tsvsheet.Limits{}) {
		c.Compute.Limits = tsvsheet.DefaultLimits()
	}
	return c
}

// New parses the source of a spreadsheet and computes it. It fails on a syntax error, and
// on a document over the cell budget of the limits: an editing session holds only what its
// own limits allow. A new session has no unsaved changes.
func New(src []byte, config Config) (*Session, error) {
	config = config.withDefaults()
	// A Document, not a bare Sheet: it carries the physical lines of the file, so the
	// comments, the shebang and the `#.` directives survive an edit.
	doc, err := tsvsheet.ParseDocumentWith(src, config.Compute.Limits)
	if err != nil {
		return nil, err
	}
	s := &Session{config: config, doc: doc, clean: doc.Text(), stored: bytes.Clone(src)}
	s.recompute()
	return s, nil
}

// recompute computes the current sheet and refreshes the read model. It reads the clock
// once.
func (s *Session) recompute() {
	s.computedWith = s.config.Compute
	s.computedWith.At = s.config.Now()
	s.computedWith.Tick = tsvsheet.Tick(s.tick)
	sheet := s.doc.Sheet()
	s.computed = sheet.ComputeWith(s.computedWith)
	view, viewDiags := s.doc.View()
	s.view = view
	// The directive findings first, then the cell findings: a reader meets them
	// in the order the file presents them.
	s.diagnostics = make([]tsvsheet.Diagnostic, 0, len(viewDiags))
	s.diagnostics = append(s.diagnostics, viewDiags...)
	s.diagnostics = append(s.diagnostics, tsvsheet.Check(sheet)...)
	s.tick++ // each pass advances the ordinal read by tick()/frame()
}

// change replaces the document with an edited one, and recomputes. When edit fails, the
// session stays as it was. The session has unsaved changes only while its text differs from
// the loaded or saved text, so an edit without an effect leaves it clean.
func (s *Session) change(edit func(tsvsheet.Document) (tsvsheet.Document, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	edited, err := edit(s.doc)
	if err != nil {
		return err
	}
	s.doc = edited
	s.isDirty = !bytes.Equal(edited.Text(), s.clean)
	s.recompute()
	return nil
}

// SetCell edits one cell's source text (a literal or a formula) and recomputes. A malformed
// formula is refused, and the sheet stays as it was.
func (s *Session) SetCell(at tsvsheet.Address, text string) error {
	return s.change(func(d tsvsheet.Document) (tsvsheet.Document, error) {
		return d.SetCell(at, text, s.config.Compute.Limits)
	})
}

// Recompute re-evaluates the sheet against the current clock without changing
// its source and returns the refreshed read model — for periodic refresh of
// volatile functions. It does not affect the dirty flag.
func (s *Session) Recompute() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recompute()
	return s.state()
}

// RefreshImports drops the cached imports and recomputes, returning the refreshed read
// model. It is the explicit "refresh imports" action and is separate from the clock
// auto-refresh: imports stay off the isnow ticker (ADR 0006 §6). It does not affect the
// unsaved changes.
func (s *Session) RefreshImports() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config.ClearImports()
	s.recompute()
	return s.state()
}

// Explain traces how the cell at addr got its value. It computes with the same time, tick,
// loader and fetcher as the current grid, so the two agree.
func (s *Session) Explain(addr tsvsheet.Address) (tsvsheet.Trace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return tsvsheet.ExplainWith(s.doc.Sheet(), addr, s.computedWith)
}

// References returns the cell at addr's precedents (the spans its formula reads)
// and dependents (the cells whose formulas read it) — the dependency edges a
// frontend highlights on selection.
func (s *Session) References(addr tsvsheet.Address) ([]tsvsheet.Span, []tsvsheet.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sheet := s.doc.Sheet()
	return sheet.Precedents(addr), sheet.Dependents(addr)
}

// Embedded returns the sub-sheet a SHEET(...) cell embeds: its resolved path and
// its own computed grid, for nested rendering. ok is false when the cell is not
// a SHEET call or the reference cannot be resolved.
func (s *Session) Embedded(at tsvsheet.Address) (tsvsheet.Path, tsvsheet.Grid, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, grid, ok := s.doc.Sheet().EmbeddedGrid(at, s.computedWith)
	return path, grid, ok
}

// Source returns the spreadsheet's cell source encoded as TSV for saving.
func (s *Session) Source() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Document.Text, never a grid re-serialization: it is the one sanctioned
	// way to write a .tsvt back out, and it keeps the comment, shebang and `#.`
	// directive lines that rebuilding from the grid silently destroyed.
	return s.doc.Text()
}

// grid deep-copies a grid to a plain [][]string for a State snapshot.
func grid(g tsvsheet.Grid) [][]string {
	out := make([][]string, len(g))
	for i, row := range g {
		out[i] = append([]string(nil), row...)
	}
	return out
}
