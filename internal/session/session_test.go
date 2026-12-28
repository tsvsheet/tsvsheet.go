package session_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/importer"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

// countingFetcher is a fake tsvsheet.Fetcher that tallies its calls and returns a
// fixed single-cell import body, so a test can observe whether a recompute
// actually re-fetches.
type countingFetcher struct {
	calls *int32
}

func (f countingFetcher) Fetch(_ tsvsheet.ImportURL, accept tsvsheet.MediaType) (tsvsheet.FetchResult, error) {
	atomic.AddInt32(f.calls, 1)
	return tsvsheet.FetchResult{ContentType: accept, Body: []byte("42\n")}, nil
}

func TestRefreshImports_ClearsCacheAndRefetches(t *testing.T) {
	t.Parallel()

	var calls int32
	cache := importer.NewCache(countingFetcher{calls: &calls})
	s, err := session.New([]byte(`=importcell("https://x/a")`+"\n"), session.Config{
		ClearImports: cache.Clear,
		Compute:      tsvsheet.ComputeOptions{Fetcher: cache},
	})
	require.NoError(t, err)

	// The eager initial compute fetched once.
	assert.Equal(t, "42", s.Snapshot().Computed[0][0])
	assert.EqualValues(t, 1, atomic.LoadInt32(&calls))

	// A plain recompute reuses the cross-pass cache — no new fetch.
	s.Recompute()
	assert.EqualValues(t, 1, atomic.LoadInt32(&calls))

	// RefreshImports clears the cache first, so the recompute re-fetches.
	st := s.RefreshImports()
	assert.Equal(t, "42", st.Computed[0][0])
	assert.EqualValues(t, 2, atomic.LoadInt32(&calls))
}

func TestRefreshImports_NoClearIsPlainRecompute(t *testing.T) {
	t.Parallel()

	// With no clear registered and no imports, RefreshImports is a safe recompute
	// that does not dirty the session.
	s := newSession(t)
	st := s.RefreshImports()
	assert.Equal(t, "5", st.Computed[1][3])
	assert.False(t, st.IsDirty)
}

// sampleSheet is a small spreadsheet: three data columns and a formula in D
// that sums B and C for each row.
var sampleSheet = []byte(
	"name\tb\tc\ttotal\n" +
		"Alice\t2\t3\t=B2+C2\n" +
		"Bob\t4\t5\t=B3+C3\n",
)

func newSession(t *testing.T) *session.Session {
	t.Helper()
	s, err := session.New(sampleSheet, session.Config{})
	require.NoError(t, err)
	return s
}

func TestReferences_PrecedentsAndDependents(t *testing.T) {
	t.Parallel()

	// B2 is read by D2 (=B2+C2); D2 reads B2 and C2.
	s := newSession(t)
	prec, deps := s.References(tsvsheet.Address{Row: 1, Col: 3})
	require.Len(t, prec, 2)
	assert.Equal(t, tsvsheet.Address{Row: 1, Col: 1}, prec[0].From) // B2
	assert.Empty(t, deps)                                           // nothing reads D2

	_, deps = s.References(tsvsheet.Address{Row: 1, Col: 1})
	assert.Equal(t, []tsvsheet.Address{{Row: 1, Col: 3}}, deps) // B2 read by D2
}

func TestNew_ZeroLimitsUseDefault(t *testing.T) {
	t.Parallel()

	// A zero (unset) Limits falls back to DefaultLimits, so an edit within the
	// generous default grid dimension succeeds — a degenerate zero cap would
	// reject every edit.
	s, err := session.New([]byte("1\n"), session.Config{})
	require.NoError(t, err)
	require.NoError(t, s.SetCell(tsvsheet.Address{Row: 3, Col: 0}, "x"))
}

func TestNew_HonorsInjectedLimits(t *testing.T) {
	t.Parallel()

	// A non-zero Limits is threaded into the session's edit path: an address
	// beyond the injected grid dimension is rejected.
	s, err := session.New([]byte("1\n"), limited(tsvsheet.Limits{ResultCells: 5, GridDim: 5, ResultBytes: 5}))
	require.NoError(t, err)
	err = s.SetCell(tsvsheet.Address{Row: 5, Col: 0}, "x")
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrInvalidValue)
}

func TestNew_ResolvesSheetOutput(t *testing.T) {
	t.Parallel()

	loader := func(_, ref tsvsheet.Path) (tsvsheet.Sheet, tsvsheet.Path, error) {
		s, err := tsvsheet.Parse([]byte("=output(7)\n"))
		return s, ref, err
	}
	s, err := session.New([]byte("=sheet(\"child\")\n"), session.Config{
		Compute: tsvsheet.ComputeOptions{Loader: loader, Base: "root"},
	})
	require.NoError(t, err)
	assert.Equal(t, "7", s.Snapshot().Computed[0][0])
}

func TestEmbedded_ReturnsSubSheetOrNotOK(t *testing.T) {
	t.Parallel()

	loader := func(_, ref tsvsheet.Path) (tsvsheet.Sheet, tsvsheet.Path, error) {
		s, err := tsvsheet.Parse([]byte("=output(9)\n"))
		return s, ref, err
	}
	s, err := session.New([]byte("=sheet(\"c\")\n"), session.Config{
		Compute: tsvsheet.ComputeOptions{Loader: loader, Base: "root"},
	})
	require.NoError(t, err)

	path, grid, ok := s.Embedded(tsvsheet.Address{Row: 0, Col: 0})
	require.True(t, ok)
	assert.Equal(t, tsvsheet.Path("c"), path)
	assert.Equal(t, "9", grid[0][0])
	assert.NotEmpty(t, s.Snapshot().Computed, "the answer releases the session")

	// A non-embed session returns ok=false.
	_, _, ok = newSession(t).Embedded(tsvsheet.Address{Row: 0, Col: 0})
	assert.False(t, ok)
}

func TestNew_ComputesEagerly(t *testing.T) {
	t.Parallel()

	state := newSession(t).Snapshot()
	assert.Equal(t, "5", state.Computed[1][3]) // D2 = B2+C2 = 2+3
	assert.Equal(t, "9", state.Computed[2][3]) // D3 = B3+C3 = 4+5
	assert.Equal(t, "=B2+C2", state.Source[1][3])
	assert.False(t, state.IsDirty)
	assert.Empty(t, state.Diagnostics)
}

func TestNew_SyntaxError(t *testing.T) {
	t.Parallel()

	_, err := session.New([]byte("1\t=sum(\n"), session.Config{})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)
}

func TestSetCell_EditsLiteralAndRecomputes(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.SetCell(tsvsheet.Address{Row: 1, Col: 1}, "10")) // B2 = 10
	state := s.Snapshot()
	assert.Equal(t, "10", state.Source[1][1])
	assert.Equal(t, "13", state.Computed[1][3]) // D2 = 10+3
	assert.True(t, state.IsDirty)
}

func TestSetCell_EditsFormula(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.SetCell(tsvsheet.Address{Row: 1, Col: 3}, "=B2*C2")) // D2 = 2*3
	assert.Equal(t, "6", s.Snapshot().Computed[1][3])
}

func TestSetCell_AtomicOnSyntaxError(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	before := s.Snapshot()

	err := s.SetCell(tsvsheet.Address{Row: 1, Col: 3}, "=sum(")
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)

	after := s.Snapshot()
	assert.Equal(t, before.Computed, after.Computed)
	assert.Equal(t, before.Source, after.Source)
	assert.False(t, after.IsDirty) // rejected before any mutation
}

func TestSetCell_GrowsGridOnAppend(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	require.NoError(t, s.SetCell(tsvsheet.Address{Row: 3, Col: 0}, "Carol")) // one past last row
	state := s.Snapshot()
	require.Len(t, state.Source, 4)
	assert.Equal(t, "Carol", state.Source[3][0])
}

func TestSource_EncodesTSV(t *testing.T) {
	t.Parallel()

	assert.Equal(t, string(sampleSheet), string(newSession(t).Source()))
}

func TestExplain(t *testing.T) {
	t.Parallel()

	trace, err := newSession(t).Explain(tsvsheet.Address{Row: 1, Col: 3}) // D2 = B2+C2
	require.NoError(t, err)
	assert.Equal(t, "5", trace.Value)
	assert.Equal(t, "B2 + C2", trace.Formula)
}

func TestExplain_OutOfGrid(t *testing.T) {
	t.Parallel()

	_, err := newSession(t).Explain(tsvsheet.Address{Row: 99, Col: 0})
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrNotFound)
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.SetCell(tsvsheet.Address{Row: 0, Col: 0}, "x")
			_ = s.Snapshot()
			_ = s.Source()
		}()
	}
	wg.Wait()
}

// TestNew_RefusesOverBudgetDocuments pins the 018 boundary at the
// session: an editing session must never hold a document its own limits
// forbid — the bounded parse refuses as ErrDocTooLarge before anything
// materializes, and the same document under a raised budget loads.
func TestNew_RefusesOverBudgetDocuments(t *testing.T) {
	t.Parallel()

	src := []byte("a\tb\nc\td\n")
	tight := tsvsheet.DefaultLimits()
	tight.ResidentCells = 1
	_, err := session.New(src, limited(tight))
	require.ErrorIs(t, err, tsvsheet.ErrDocTooLarge)

	raised := tight
	raised.ResidentCells = 4
	sess, err := session.New(src, limited(raised))
	require.NoError(t, err, "the same document under a raised budget loads — budgets are policy")
	assert.NotNil(t, sess)
}

// limited is a configuration with limits.
func limited(limits tsvsheet.Limits) session.Config {
	return session.Config{Compute: tsvsheet.ComputeOptions{Limits: limits}}
}

// TestExplain_AgreesWithTheGrid proves that an explanation computes as the grid did: with
// its loader, its clock and its tick. A click on a cell otherwise shows another value than
// the cell.
func TestExplain_AgreesWithTheGrid(t *testing.T) {
	t.Parallel()

	reads := 0
	clock := func() time.Time {
		reads++
		return time.Date(2026, 1, reads, 12, 0, 0, 0, time.UTC)
	}
	loader := func(_, ref tsvsheet.Path) (tsvsheet.Sheet, tsvsheet.Path, error) {
		sheet, err := tsvsheet.Parse([]byte("=output(7)\n"))
		return sheet, ref, err
	}
	s, err := session.New([]byte("=sheet(\"child\")\t=now()\t=tick()\n"), session.Config{
		Now:     clock,
		Compute: tsvsheet.ComputeOptions{Loader: loader, Base: "root"},
	})
	require.NoError(t, err)
	s.Recompute()

	row := s.Snapshot().Computed[0]
	assert.Equal(t, "7", row[0])
	assert.Contains(t, row[1], "2026-01-02", "the session reads its own clock once for each compute")
	assert.Equal(t, "1", row[2])
	for col, value := range row {
		trace, err := s.Explain(tsvsheet.Address{Col: col})
		require.NoError(t, err)
		assert.Equal(t, value, trace.Value)
	}
}

// TestRefreshImports_ReleasesTheSession proves that a refresh leaves the session
// free for the next request.
func TestRefreshImports_ReleasesTheSession(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	assert.Equal(t, s.RefreshImports(), s.RefreshImports())
}
