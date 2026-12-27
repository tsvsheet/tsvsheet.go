package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/importer"
)

// runImportFlags parses args against a throwaway command carrying the import
// flags and returns what resolveImport makes of them.
func runImportFlags(t *testing.T, args ...string) (tsvsheet.Fetcher, func(), error) {
	t.Helper()
	var (
		gotFetcher tsvsheet.Fetcher
		gotClear   func()
		gotErr     error
	)
	cmd := &cli.Command{
		Name:  "x",
		Flags: append(importFlags(), dataFlags()...),
		Action: func(ctx context.Context, c *cli.Command) error {
			base, closeData, err := processEnv().resolveData(ctx, c)
			if err != nil {
				gotErr = err
				return nil
			}
			defer func() { _ = closeData() }()
			gotFetcher, gotClear, gotErr = resolveImport(c, base)
			return nil
		},
	}
	require.NoError(t, cmd.Run(context.Background(), append([]string{"x"}, args...)))
	return gotFetcher, gotClear, gotErr
}

func TestResolveImport_OffByDefault(t *testing.T) {
	t.Parallel()

	// No --allow-import → imports disabled: nothing to fetch with and nothing to clear.
	fetcher, clearImports, err := runImportFlags(t)
	require.NoError(t, err)
	assert.Nil(t, fetcher)
	assert.Nil(t, clearImports)
}

func TestResolveImport_AllowWithoutHostErrors(t *testing.T) {
	t.Parallel()

	// --allow-import with an empty allowlist is a configuration error, not a
	// silent deny.
	_, _, err := runImportFlags(t, "--allow-import")
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrInvalidValue)
}

func TestResolveImport_AllowWithHostBuildsFetcher(t *testing.T) {
	t.Parallel()

	// --allow-import plus at least one host builds the Fetcher and the
	// function that drops what it has cached.
	fetcher, clearImports, err := runImportFlags(t, "--allow-import", "--import-host", "example.com")
	require.NoError(t, err)
	assert.IsType(t, &importer.Cache{}, fetcher)
	assert.NotNil(t, clearImports)
}

func TestHostPatterns_Converts(t *testing.T) {
	t.Parallel()

	got := hostPatterns([]string{"example.com", "*.internal"})
	assert.Equal(t, []importer.HostPattern{"example.com", "*.internal"}, got)
}

// TestLoadEditable_ARefreshFetchesAgain proves that an editor gets new data when the user
// asks for it, and not before.
func TestLoadEditable_ARefreshFetchesAgain(t *testing.T) {
	t.Parallel()

	var fetches atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/tab-separated-values")
		_, _ = fmt.Fprintf(w, "%d\n", fetches.Add(1))
	}))
	t.Cleanup(remote.Close)
	base, err := importer.NewDataBase(importer.BaseURL(remote.URL + "/"))
	require.NoError(t, err)
	cache := importer.NewCache(importer.New(importer.Config{Base: base, MaxBytes: importMaxBytes}))
	cfg := editing(sourcePath(writeTemp(t, "s.tsvt", "=importcell(\"n.tsv\")\n")))
	cfg.compute.fetcher, cfg.compute.clearImports = cache, cache.Clear

	sess, err := loadEditable(cfg)
	require.NoError(t, err)
	before := fetches.Load()
	_ = sess.RefreshImports()
	assert.Greater(t, fetches.Load(), before)
}

// TestResolveImport_ClearDropsTheCache proves that the returned function makes the fetcher
// fetch again.
func TestResolveImport_ClearDropsTheCache(t *testing.T) {
	t.Parallel()

	var fetches atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/tab-separated-values")
		_, _ = fmt.Fprintf(w, "%d\n", fetches.Add(1))
	}))
	t.Cleanup(remote.Close)
	fetcher, clearImports, err := runImportFlags(t, "--allow-import", "--import-host", "127.0.0.1")
	require.NoError(t, err)
	fetch := func() {
		_, err := fetcher.Fetch(tsvsheet.ImportURL(remote.URL+"/n.tsv"), "text/tab-separated-values")
		require.NoError(t, err)
	}
	fetch()
	fetch()
	assert.EqualValues(t, 1, fetches.Load())
	clearImports()
	fetch()
	assert.EqualValues(t, 2, fetches.Load())
}
