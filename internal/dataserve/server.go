// Package dataserve is the local data server behind `tsv data` and the --data
// flag: it publishes a directory of tabular files to loopback so a sheet's
// relative import references resolve without the sheet ever naming a transport.
//
// It is the sole home of the extension→media-type mapping. Content-Type is
// HTTP's business, and keeping it here is what lets the engine stay
// extension-blind: nothing in the tsvsheet language ascribes meaning to a file's
// suffix, and this design must not be what changes that.
package dataserve

import (
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// Root is the directory a server publishes. Every request is confined to it via
// os.Root — the same boundary the sheet loader applies to sheet().
type Root string

// MediaType is the Content-Type a published file is served as — the value an
// IMPORT* handshake matches against.
type MediaType string

// filePath is the path of a request, which names a file under the root.
type filePath string

// mediaTypeOf returns the media type that an IMPORT* handshake accepts for a file. A file
// with any other extension is not served at all — this server publishes tabular data, not
// a directory.
func mediaTypeOf(name filePath) (MediaType, bool) {
	switch strings.ToLower(path.Ext(string(name))) {
	case ".tsv":
		return "text/tab-separated-values", true
	case ".csv":
		return "text/csv", true
	}
	return "", false
}

// Handler serves root read-only over GET: a request for a published extension
// is answered with that file and its media type; everything else is refused.
// There is no directory listing — a data server publishes what a sheet asks for
// by name, not an inventory of the directory it was pointed at.
func Handler(root Root) (http.Handler, error) {
	if err := checkRoot(root); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		media, ok := mediaTypeOf(filePath(r.URL.Path))
		if !ok {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, root, media)
	}), nil
}

// checkRoot verifies the directory is publishable now, so an operator who
// mistypes --data learns at startup instead of collecting an #IMPORT! per
// reference. The root is still opened per request: this is a startup check, not
// a cached capability.
func checkRoot(root Root) error {
	confined, err := os.OpenRoot(string(root))
	if err != nil {
		return constants.ErrDataRoot.With(err)
	}
	return confined.Close()
}

// serveFile writes the requested file. The path is cleaned and opened through
// os.Root, so a traversal is refused at the syscall even though the importer already
// refuses one — the two checks are independent, and this one also holds for a
// client that is not the importer.
//
// The open is non-blocking (openFlags). A blocking open of a FIFO waits for a
// writer that may not come, which would pin the handler — and, for a scoped
// server, the command that started it — indefinitely. Opening first and judging
// the mode afterwards also closes the race a stat-then-open would leave.
func serveFile(w http.ResponseWriter, r *http.Request, root Root, media MediaType) {
	confined, err := os.OpenRoot(string(root))
	if err != nil {
		http.Error(w, "data root unavailable", http.StatusInternalServerError)
		return
	}
	defer func() { _ = confined.Close() }()
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	file, err := confined.OpenFile(name, openFlags, 0)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()
	writeFile(w, file, media)
}

// writeFile streams a regular file with its media type. Anything else — a
// directory, a FIFO, a device — is refused before a single header is written.
func writeFile(w http.ResponseWriter, file *os.File, media MediaType) {
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "not a regular file", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", string(media))
	_, _ = io.Copy(w, file)
}
