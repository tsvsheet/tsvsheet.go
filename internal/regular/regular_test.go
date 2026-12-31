package regular_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/regular"
)

func TestOpen_ReadsARegularFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "a.tsv")
	require.NoError(t, os.WriteFile(path, []byte("1\t2\n"), 0o600))
	file, err := regular.Open(os.OpenFile, regular.Path(path))
	require.NoError(t, err)
	data, err := io.ReadAll(file)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	assert.Equal(t, "1\t2\n", string(data))
}

// TestOpen_RefusesAndCloses proves that a file which is not regular is refused by name,
// and that its descriptor does not stay open.
func TestOpen_RefusesAndCloses(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	var opened *os.File
	_, err := regular.Open(func(name string, flag int, perm os.FileMode) (*os.File, error) {
		var openErr error
		opened, openErr = os.OpenFile(name, flag, perm)
		return opened, openErr
	}, regular.Path(dir))
	require.ErrorIs(t, err, constants.ErrNotRegular)
	assert.Contains(t, err.Error(), dir)
	require.ErrorIs(t, opened.Close(), os.ErrClosed)
}

func TestOpen_MissingFile(t *testing.T) {
	t.Parallel()

	_, err := regular.Open(os.OpenFile, regular.Path(filepath.Join(t.TempDir(), "absent")))
	require.ErrorIs(t, err, os.ErrNotExist)
}

// TestOpen_StatFails proves that a file whose kind is unknown is an error, not data.
func TestOpen_StatFails(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "a.tsv")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	_, err := regular.Open(func(name string, flag int, perm os.FileMode) (*os.File, error) {
		file, openErr := os.OpenFile(name, flag, perm)
		if openErr != nil {
			return nil, openErr
		}
		return file, file.Close()
	}, regular.Path(path))
	require.ErrorIs(t, err, os.ErrClosed)
}
