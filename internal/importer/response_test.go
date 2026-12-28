package importer

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

func TestFetch_Non2xxStatus(t *testing.T) {
	t.Parallel()

	f, srv := tlsFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	})
	_, err := f.Fetch(tsvsheet.ImportURL(srv.URL), cellMedia)
	assert.ErrorIs(t, err, constants.ErrImportStatus)
}

func TestFetch_MalformedContentType(t *testing.T) {
	t.Parallel()

	f, srv := tlsFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/foo; bar") // param without value → parse error
		_, _ = w.Write([]byte("x"))
	})
	_, err := f.Fetch(tsvsheet.ImportURL(srv.URL), cellMedia)
	assert.ErrorIs(t, err, constants.ErrImportContentType)
}

func TestFetch_BodyAtLimitOK(t *testing.T) {
	t.Parallel()

	body := make([]byte, 1024) // exactly MaxBytes
	for i := range body {
		body[i] = 'a'
	}
	f, srv := tlsFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", string(cellMedia))
		_, _ = w.Write(body)
	})
	res, err := f.Fetch(tsvsheet.ImportURL(srv.URL), cellMedia)
	require.NoError(t, err)
	assert.Len(t, res.Body, 1024)
}

func TestFetch_BodyOverLimitRejected(t *testing.T) {
	t.Parallel()

	body := make([]byte, 1025) // one past MaxBytes
	f, srv := tlsFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", string(cellMedia))
		_, _ = w.Write(body)
	})
	_, err := f.Fetch(tsvsheet.ImportURL(srv.URL), cellMedia)
	assert.ErrorIs(t, err, constants.ErrImportTooLarge)
}

func TestReadCapped_ReadError(t *testing.T) {
	t.Parallel()

	f := Fetcher{maxBytes: 16}
	_, err := f.readCapped(errReader{})
	assert.ErrorIs(t, err, constants.ErrImportRead)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

// closing is a transport that answers with a status, and records whether the
// body was closed.
type closing struct {
	io.Reader
	isClosed *bool
	status   int
}

func (c closing) Close() error {
	*c.isClosed = true
	return nil
}

func (c closing) RoundTrip(req *http.Request) (*http.Response, error) {
	header := http.Header{"Content-Type": {string(cellMedia)}, "Location": {"https://elsewhere.test/"}}
	return &http.Response{StatusCode: c.status, Header: header, Body: c, Request: req}, nil
}

// TestFetch_ClosesTheBody covers each way out of a fetch that has a response: a
// result, a status that is refused, and a redirect that is. A body left open
// holds its connection for the life of the program.
func TestFetch_ClosesTheBody(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]error{
		http.StatusOK:              nil,
		http.StatusMultipleChoices: constants.ErrImportStatus,
		http.StatusNotFound:        constants.ErrImportStatus,
		http.StatusFound:           constants.ErrImportRedirect,
	} {
		isClosed := false
		transport := closing{Reader: strings.NewReader("1"), isClosed: &isClosed, status: status}
		f := New(
			Config{Client: &http.Client{Transport: transport}, AllowedHosts: []HostPattern{"here.test"}, MaxBytes: 16},
		)

		_, err := f.Fetch("https://here.test/", cellMedia)
		require.ErrorIs(t, err, want, "status %d", status)
		assert.True(t, isClosed, "status %d leaves the body open", status)
	}
}
