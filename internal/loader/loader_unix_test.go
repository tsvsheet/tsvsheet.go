//go:build !windows

package loader_test

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/loader"
)

// TestLoader_FIFOIsRefusedWithoutWaiting proves that a reference to a FIFO that nobody
// writes to fails at once in both modes. A blocking open would hang the command.
func TestLoader_FIFOIsRefusedWithoutWaiting(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "pipe.tsvt"), 0o600))
	base := map[string]tsvsheet.Path{"fs": "main.tsvt", "unconfined": tsvsheet.Path(filepath.Join(dir, "main.tsvt"))}
	for name, ld := range map[string]tsvsheet.Loader{
		"fs":         loader.FS(loader.Dir(dir), tsvsheet.DefaultLimits()),
		"unconfined": loader.Unconfined(tsvsheet.DefaultLimits()),
	} {
		done := make(chan error, 1)
		go func() {
			_, _, err := ld(base[name], "pipe.tsvt")
			done <- err
		}()
		select {
		case err := <-done:
			require.ErrorIs(t, err, constants.ErrNotRegular, name)
		case <-time.After(10 * time.Second):
			t.Fatalf("%s waits for a writer", name)
		}
	}
}
