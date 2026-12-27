// The pager's source-drift guard (spec 017): a file mutated in place while
// the TUI pages it must refuse honestly, not render a mix of stale cache and
// live reads under a stale census.
package cli

import (
	"os"
	"time"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// statter is an open file that reports its size and its modification time.
type statter interface {
	Stat() (os.FileInfo, error)
}

// sourceDrift builds the pager's per-window guard: it re-stats the HELD
// descriptor and refuses with ErrSourceChanged when the inode's size or mtime
// has drifted from what was opened (an in-place truncate, append, or
// rewrite). Detection is bounded by the filesystem's stat resolution: a
// same-length rewrite landing inside one mtime granule is invisible to stat —
// nanoseconds on APFS/ext4, coarser on FAT-class filesystems.
// A rename-replace — the ordinary safe save — swaps the path to a
// NEW inode, so the held descriptor sees no drift and paging continues on the
// opened snapshot, the same consistency the pre-016 editor's read-once load
// gave; TestDriftGuard_RenameReplaceKeepsTheSnapshot states that half, and
// TestDriftGuard_RefusesTruncateAndRewrite the refusing half.
func sourceDrift(f statter, opened os.FileInfo) func() error {
	return func() error {
		now, err := f.Stat()
		if err != nil {
			return constants.ErrSourceChanged.With(err)
		}
		if now.Size() != opened.Size() {
			return constants.ErrSourceChanged.With(nil, "size", now.Size(), "was", opened.Size())
		}
		if !now.ModTime().Equal(opened.ModTime()) {
			return constants.ErrSourceChanged.With(
				nil,
				"modified", now.ModTime().Format(time.RFC3339Nano),
				"was", opened.ModTime().Format(time.RFC3339Nano),
			)
		}
		return nil
	}
}
