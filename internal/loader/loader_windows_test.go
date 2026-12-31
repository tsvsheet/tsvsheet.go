//go:build windows

package loader_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/loader"
)

// TestFS_RootedWindowsReferences covers the rooted forms that filepath.IsAbs denies.
func TestFS_RootedWindowsReferences(t *testing.T) {
	t.Parallel()

	ld := loader.FS(loader.Dir(t.TempDir()), tsvsheet.DefaultLimits())
	for _, ref := range []tsvsheet.Path{`\x.tsvt`, `C:x.tsvt`, `C:\x.tsvt`, `\\host\share\x.tsvt`} {
		_, _, err := ld("main.tsvt", ref)
		require.ErrorIs(t, err, constants.ErrReferenceRooted, string(ref))
	}
}
