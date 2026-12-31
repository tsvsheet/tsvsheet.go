package importer

import (
	"sync"

	"github.com/tsvsheet/go-tsvsheet"
)

// cacheKey identifies a cached fetch by the (url, accept) pair the engine asked
// for — the same key the handshake is keyed on.
type cacheKey struct {
	url    tsvsheet.ImportURL
	accept tsvsheet.MediaType
}

// entries are the successful fetches since one refresh.
type entries map[cacheKey]tsvsheet.FetchResult

// Cache is the frontend-owned, cross-pass import cache (ADR 0006 §6): it wraps a
// tsvsheet.Fetcher and memoizes successes so ordinary and clock-ticker recomputes
// reuse fetched values with NO network, and only an explicit refresh (Clear)
// drops them. Errors are never cached — a transient failure is retried next
// pass.
//
// Its methods take pointer receivers (the sanctioned exception, like
// session.Session): Cache wraps mutable state — a map guarded by a mutex — that
// must not be copied, and serve fetches concurrently.
type Cache struct {
	inner tsvsheet.Fetcher
	cache entries
	mu    sync.Mutex
}

// NewCache wraps inner with a cross-pass memoizing cache.
func NewCache(inner tsvsheet.Fetcher) *Cache {
	return &Cache{inner: inner, cache: entries{}}
}

// Fetch returns the cached result for (url, accept) when present, otherwise
// delegates to the inner Fetcher and caches a success. It is safe for
// concurrent use. A result is kept only for the refresh period its fetch began in:
// when Clear runs during the fetch, the result can be older than the refresh, so the
// next Fetch asks the inner Fetcher again.
func (c *Cache) Fetch(url tsvsheet.ImportURL, accept tsvsheet.MediaType) (tsvsheet.FetchResult, error) {
	key := cacheKey{url: url, accept: accept}
	current, res, ok := c.load(key)
	if ok {
		return res, nil
	}
	res, err := c.inner.Fetch(url, accept)
	if err != nil {
		return tsvsheet.FetchResult{}, err
	}
	c.store(current, key, res)
	return res, nil
}

// Clear drops every cached entry — the explicit "refresh imports" action.
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache = entries{}
}

// load returns the cached result for key, if any, and the entries it looked in.
func (c *Cache) load(key cacheKey) (entries, tsvsheet.FetchResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	res, ok := c.cache[key]
	return c.cache, res, ok
}

// store records a successful fetch under key in the entries that its load looked in.
// Clear replaces the entries, so a result from before it goes to the old ones, which
// nothing reads any more.
func (c *Cache) store(into entries, key cacheKey, res tsvsheet.FetchResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	into[key] = res
}
