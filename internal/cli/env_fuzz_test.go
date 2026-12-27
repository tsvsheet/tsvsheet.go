package cli

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/session"
	"github.com/tsvsheet/tsvsheet.go/internal/tui"
)

// endingReader gives its keys, and then ends the program as a signal does.
type endingReader struct {
	end  context.CancelFunc
	keys []byte
}

func (r *endingReader) Read(p []byte) (int, error) {
	if len(r.keys) == 0 {
		r.end()
		return 0, io.EOF
	}
	n := copy(p, r.keys)
	r.keys = r.keys[n:]
	return n, nil
}

// FuzzRunTerminal proves that no sequence of keys stops the editor with an error: it ends
// when the user quits or when the context ends.
func FuzzRunTerminal(f *testing.F) {
	for _, keys := range []string{"", "q", "jjl=A1\r", "\x1b[200~=1+\x1b[201~\r", "\x03", "i\x1b[B\xff"} {
		f.Add([]byte(keys))
	}
	f.Fuzz(func(t *testing.T, keys []byte) {
		sess, err := session.New([]byte(sampleSheet), session.Config{})
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		model := tui.New(sess, nil, time.Now)
		err = RunTerminal(ctx, model, &endingReader{end: cancel, keys: keys}, io.Discard)
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("keys %q: %v", keys, err)
		}
	})
}
