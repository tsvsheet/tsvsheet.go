package cli

import (
	"github.com/tsvsheet/go-tsvsheet"
	"github.com/tsvsheet/go-tsvsheet/render"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// hiddenPolicy decides what render does with the rows and columns a sheet's
// `#.hide` directives declare. Keeping them is the default and the only safe
// one for a pipeline: a hidden row is still data, and silently dropping it
// would make `tsv render` lose values a reader never asked it to lose.
type hiddenPolicy string

// The policies --hidden accepts.
const (
	hiddenKeep hiddenPolicy = "keep"
	hiddenDrop hiddenPolicy = "drop"
)

// tableOf returns the table that render writes for a computed grid.
func tableOf(grid tsvsheet.Grid, view tsvsheet.View, policy hiddenPolicy) (render.Table, error) {
	switch policy {
	case hiddenKeep:
		return render.All(grid, view), nil
	case hiddenDrop:
		return render.Visible(grid, view), nil
	}
	return render.Table{}, constants.ErrUnknownHiddenPolicy.With(nil, "hidden", string(policy))
}
