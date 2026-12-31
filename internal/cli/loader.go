package cli

import (
	"path/filepath"

	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/loader"
)

// pathAccess selects sheet-reference confinement: references stay within the
// sheet's own directory (the secure default), or reach any path when the
// operator opts in.
type pathAccess bool

// The --allow-any-paths flag: its name and (shared) usage text. The flag itself
// is declared inline in each command bound to that command's local bool.
const (
	flagAllowAnyPaths  = "allow-any-paths"
	usageAllowAnyPaths = `Allow sheet references (SHEET(…), "file"!A1) to reach any path — absolute or outside the sheet's directory; the default confines them to it`
)

// references returns the loader for the references of the sheet file at path, and the base
// that they resolve from. By default the loader is confined to the directory of the sheet,
// and the base is relative to it. When isUnconfined is set the loader reads any path, and
// the base is the path itself. Loads are bounded by limits (spec 018) — a referenced sheet
// pays the same budget as the sheet that names it.
func references(path sourcePath, isUnconfined pathAccess, limits tsvsheet.Limits) (tsvsheet.Loader, tsvsheet.Path) {
	clean := filepath.Clean(string(path))
	if isUnconfined {
		return loader.Unconfined(limits), tsvsheet.Path(clean)
	}
	return loader.FS(loader.Dir(filepath.Dir(clean)), limits), tsvsheet.Path(filepath.Base(clean))
}
