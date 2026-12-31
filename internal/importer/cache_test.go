package importer

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

func TestCache_MissThenHitNoSecondFetch(t *testing.T) {
	t.Parallel()

	inner := &countingFetcher{res: tsvsheet.FetchResult{ContentType: cellMedia, Body: []byte("v")}}
	c := NewCache(inner)

	first, err := c.Fetch("https://x/a", cellMedia)
	require.NoError(t, err)
	assert.Equal(t, "v", string(first.Body))

	second, err := c.Fetch("https://x/a", cellMedia)
	require.NoError(t, err)
	assert.Equal(t, "v", string(second.Body))
	assert.Equal(t, int64(1), inner.calls.Load()) // second served from cache
}

func TestCache_ClearDropsEntries(t *testing.T) {
	t.Parallel()

	inner := &countingFetcher{res: tsvsheet.FetchResult{ContentType: cellMedia, Body: []byte("v")}}
	c := NewCache(inner)

	_, _ = c.Fetch("https://x/a", cellMedia)
	c.Clear()
	_, _ = c.Fetch("https://x/a", cellMedia)
	assert.Equal(t, int64(2), inner.calls.Load()) // refetched after Clear
}

func TestCache_KeyedByURLAndAccept(t *testing.T) {
	t.Parallel()

	inner := &countingFetcher{res: tsvsheet.FetchResult{ContentType: cellMedia, Body: []byte("v")}}
	c := NewCache(inner)

	_, _ = c.Fetch("https://x/a", cellMedia)
	_, _ = c.Fetch("https://x/b", cellMedia)               // different url
	_, _ = c.Fetch("https://x/a", "application/other+tsv") // different accept
	assert.Equal(t, int64(3), inner.calls.Load())
}

func TestCache_ErrorNotCached(t *testing.T) {
	t.Parallel()

	inner := &countingFetcher{err: constants.ErrImportFetch}
	c := NewCache(inner)

	_, err := c.Fetch("https://x/a", cellMedia)
	assert.ErrorIs(t, err, constants.ErrImportFetch)
	_, err = c.Fetch("https://x/a", cellMedia)
	assert.ErrorIs(t, err, constants.ErrImportFetch)
	assert.Equal(t, int64(2), inner.calls.Load()) // retried, not cached
}

func TestCache_ConcurrentAccess(t *testing.T) {
	t.Parallel()

	inner := &countingFetcher{res: tsvsheet.FetchResult{ContentType: cellMedia, Body: []byte("v")}}
	c := NewCache(inner)

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			url := tsvsheet.ImportURL("https://x/a")
			if n%2 == 0 {
				c.Clear()
			}
			_, _ = c.Fetch(url, cellMedia)
		}(i)
	}
	wg.Wait()
}

// gatedFetcher holds its first fetch until release is closed, and numbers its answers.
type gatedFetcher struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int64
}

func (g *gatedFetcher) Fetch(tsvsheet.ImportURL, tsvsheet.MediaType) (tsvsheet.FetchResult, error) {
	n := g.calls.Add(1)
	if n == 1 {
		close(g.started)
		<-g.release
	}
	return tsvsheet.FetchResult{ContentType: cellMedia, Body: []byte(strconv.FormatInt(n, 10))}, nil
}

// TestCache_ClearDuringAFetch proves that a refresh also drops what is still on its way:
// the answer of a fetch from before the refresh is not kept after it.
func TestCache_ClearDuringAFetch(t *testing.T) {
	t.Parallel()

	inner := &gatedFetcher{started: make(chan struct{}), release: make(chan struct{})}
	c := NewCache(inner)
	before := make(chan string, 1)
	go func() {
		res, _ := c.Fetch("https://x/a", cellMedia)
		before <- string(res.Body)
	}()
	<-inner.started
	c.Clear()
	close(inner.release)
	assert.Equal(t, "1", <-before, "the fetch itself still answers its caller")

	for range 2 {
		res, err := c.Fetch("https://x/a", cellMedia)
		require.NoError(t, err)
		assert.Equal(t, "2", string(res.Body), "fetched once after the refresh, then cached")
	}
}
