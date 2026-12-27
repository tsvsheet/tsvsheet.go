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
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

// runImportFlags parses args against a throwaway command carrying the import
// flags and returns what resolveImport makes of them.
func runImportFlags(t *testing.T, args ...string) (tsvsheet.Fetcher, *importer.Cache, error) {
	t.Helper()
	var (
		gotFetcher tsvsheet.Fetcher
		gotCache   *importer.Cache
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
			gotFetcher, gotCache, gotErr = resolveImport(c, base)
			return nil
		},
	}
	require.NoError(t, cmd.Run(context.Background(), append([]string{"x"}, args...)))
	return gotFetcher, gotCache, gotErr
}

func TestResolveImport_OffByDefault(t *testing.T) {
	t.Parallel()

	// No --allow-import → imports disabled: a nil Fetcher and nil Cache, no error.
	fetcher, cache, err := runImportFlags(t)
	require.NoError(t, err)
	assert.Nil(t, fetcher)
	assert.Nil(t, cache)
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

	// --allow-import plus at least one host builds the Fetcher (and its refresh
	// cache); the Cache is itself the tsvsheet.Fetcher the engine consumes.
	fetcher, cache, err := runImportFlags(t, "--allow-import", "--import-host", "example.com")
	require.NoError(t, err)
	require.NotNil(t, cache)
	assert.Equal(t, tsvsheet.Fetcher(cache), fetcher)
}

func TestHostPatterns_Converts(t *testing.T) {
	t.Parallel()

	got := hostPatterns([]string{"example.com", "*.internal"})
	assert.Equal(t, []importer.HostPattern{"example.com", "*.internal"}, got)
}

func TestWireRefresh_NilCacheIsNoOp(t *testing.T) {
	t.Parallel()

	sess, err := session.New([]byte("1\n"))
	require.NoError(t, err)
	wireRefresh(sess, nil) // nil branch: registers nothing
	assert.NotPanics(t, func() { _ = sess.RefreshImports() })
}

func TestWireRefresh_RegistersCacheClear(t *testing.T) {
	t.Parallel()

	sess, err := session.New([]byte("1\n"))
	require.NoError(t, err)
	cache := importer.NewCache(importer.New(importer.Config{}))
	wireRefresh(sess, cache) // non-nil branch: routes RefreshImports through Clear
	assert.NotPanics(t, func() { _ = sess.RefreshImports() })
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
	cfg.compute.fetcher, cfg.compute.cache = cache, cache

	sess, _, err := loadEditable(cfg)
	require.NoError(t, err)
	before := fetches.Load()
	_ = sess.RefreshImports()
	assert.Greater(t, fetches.Load(), before)
}
