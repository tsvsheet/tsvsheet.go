package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
	"github.com/tsvsheet/tsvsheet.go/internal/tui"
)

// runTUI opens the spreadsheet at any size: within the resident cell budget
// it loads into an editing session exactly as before; over it, the census
// (one sequential scan, nothing materialized) routes to the view-only pager,
// which reads bounded viewport windows while the file stays on disk (spec
// 016). Raising --max-cells makes any size editable — budgets are policy.
func runTUI(ctx context.Context, env Env, cfg editorConfig) error {
	if windowed, drift, closeSource := openWindowed(cfg.source, cfg.compute.limits); windowed != nil {
		defer func() { _ = closeSource() }()
		// No loader: the pager reads one file, so a reference to another sheet is #REF!.
		return env.Terminal(ctx, tui.NewPager(windowed, cfg.compute.options(""), drift), env.In, env.Out)
	}
	sess, persist, err := loadEditable(cfg)
	if err != nil {
		return err
	}
	next, err := buildRefresh(cfg.refresh, sess)
	if err != nil {
		return err
	}
	return env.Terminal(ctx, tui.New(sess, tui.Saver(persist), next), env.In, env.Out)
}

// openWindowed opens the file through the engine's residency policy — one
// OpenSheet call with the caller's real limits, so policy lives in the engine
// and is never mirrored here. Only an over-budget document returns: the
// windowed capability with its block cache bounded by those same limits, plus
// a closer that keeps the file open for the pager's lifetime. EVERY other
// outcome — in budget (the resident sheet is discarded; a bounded double
// parse the budget itself caps), stdin, a missing file, a directory, a
// refused scan — returns nil and falls through to loadEditable, which stays
// the single voice for every load and every error, byte-identical to the
// pre-016 surface. The expensive case — a huge file — costs exactly one scan.
// The second result is the drift guard that re-stats the held descriptor per
// window (spec 017); the third keeps the file open for the pager's lifetime.
func openWindowed(
	source sourcePath,
	limits tsvsheet.Limits,
) (*tsvsheet.WindowedSheet, func() error, func() error) {
	if source.isStdin() {
		return nil, nil, nil // stdin is refused by loadEditable's own message, even if a file named "-" exists
	}
	f, err := os.Open(filepath.Clean(string(source)))
	if err != nil {
		return nil, nil, nil
	}
	return windowOf(f, limits)
}

// windowFile is the open file that the pager reads.
type windowFile interface {
	io.ReaderAt
	io.Closer
	statter
}

// windowOf returns the windowed sheet of an open file. It closes the file when the
// document is not windowed.
func windowOf(f windowFile, limits tsvsheet.Limits) (*tsvsheet.WindowedSheet, func() error, func() error) {
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, nil
	}
	_, windowed, err := tsvsheet.OpenSheet(tsvsheet.ByteSource{ReadAt: f, Size: info.Size()}, limits)
	if err != nil || windowed == nil {
		_ = f.Close()
		return nil, nil, nil
	}
	return windowed, sourceDrift(f, info), f.Close
}

// loadEditable reads a file-backed spreadsheet into a session and returns it
// with a persist function that writes edits back to that file. Shared by serve
// and tui, both of which require a file source so edits can be saved.
//
// References of the sheet resolve within its own directory (or any path, unconfined), and
// a refresh of its imports drops the cached ones.
func loadEditable(cfg editorConfig) (*session.Session, func() error, error) {
	if cfg.source.isStdin() {
		const msg = "requires a spreadsheet file path (e.g. `tsv serve sheet sheet.tsvt`)"
		return nil, nil, tsvsheet.ErrInvalidValue.With(nil, "message", msg)
	}
	src, err := os.ReadFile(filepath.Clean(string(cfg.source)))
	if err != nil {
		return nil, nil, constants.ErrOpenFile.With(err)
	}
	if vetErr := vetBytes(src, cfg.compute.limits); vetErr != nil {
		return nil, nil, vetErr
	}
	opts := cfg.compute.options(cfg.source)
	sess, err := session.NewEmbeddable(src, opts.Loader, opts.Base, opts.Limits, opts.Fetcher)
	if err != nil {
		return nil, nil, err
	}
	wireRefresh(sess, cfg.compute.cache)
	return sess, saver(sess, cfg.source), nil
}
