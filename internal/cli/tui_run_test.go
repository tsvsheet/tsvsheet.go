package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/tui"
)

// framing is a terminal that gives a model a size and keeps its first frame, while the
// source of the pager is still open.
func framing(frame *string) Terminal {
	return func(_ context.Context, model tea.Model, _ io.Reader, _ io.Writer) error {
		sized, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
		*frame = sized.View()
		return nil
	}
}

// capturing is a terminal that keeps the model that it is given.
func capturing(model *tea.Model) Terminal {
	return func(_ context.Context, m tea.Model, _ io.Reader, _ io.Writer) error {
		*model = m
		return nil
	}
}

// paged opens a sheet with a budget that any real sheet exceeds.
func paged(source sourcePath) editorConfig {
	cfg := editing(source)
	cfg.compute.limits = tinyLimits()
	return cfg
}

func TestRunTUI_RequiresFile(t *testing.T) {
	t.Parallel()

	assert.ErrorIs(t, runTUI(t.Context(), processEnv(), editing("-")), tsvsheet.ErrInvalidValue)
}

func TestRunTUI_ReportsTheErrorOfTheTerminal(t *testing.T) {
	t.Parallel()

	env := processEnv()
	env.Terminal = func(context.Context, tea.Model, io.Reader, io.Writer) error { return assert.AnError }
	require.ErrorIs(t, runTUI(t.Context(), env, editing(sheetFile(t))), assert.AnError)
	assert.ErrorIs(t, runTUI(t.Context(), env, paged(overBudgetFile(t))), assert.AnError)
}

// TestRunTUI_BadRefreshSpec proves that a malformed --refresh-interval fails before the
// terminal starts.
func TestRunTUI_BadRefreshSpec(t *testing.T) {
	t.Parallel()

	var model tea.Model
	env := processEnv()
	env.Terminal = capturing(&model)
	err := Command(
		env,
	).Run(t.Context(), []string{name, cmdTUI, "--" + flagRefreshInterval, "garbage!!!", string(sheetFile(t))})
	require.ErrorIs(t, err, tsvsheet.ErrInvalidValue)
	assert.Nil(t, model)
}

// TestRunTUI_QuitsOnInput runs the editor and the pager in the real terminal program.
func TestRunTUI_QuitsOnInput(t *testing.T) {
	t.Parallel()

	for _, cfg := range []editorConfig{editing(sheetFile(t)), paged(overBudgetFile(t))} {
		env := processEnv()
		env.In = strings.NewReader("q")
		assert.NoError(t, runTUI(t.Context(), env, cfg))
	}
}

// TestRunTUI_PagesAnOverBudgetDocument pins the 016 routing: a document over
// the resident cell budget runs the view-only pager, never the editor — and
// the same file under default limits still gets the editor, so the budget is
// the only thing that decides.
func TestRunTUI_PagesAnOverBudgetDocument(t *testing.T) {
	t.Parallel()

	var model tea.Model
	env := processEnv()
	env.Terminal = capturing(&model)
	source := overBudgetFile(t)

	require.NoError(t, runTUI(t.Context(), env, paged(source)))
	assert.IsType(t, tui.Pager{}, model)

	require.NoError(t, runTUI(t.Context(), env, editing(source)))
	assert.IsType(t, tui.Model{}, model)
}

// tinyLimits is a cell budget small enough that any real sheet file pages.
func tinyLimits() tsvsheet.Limits {
	return tsvsheet.Limits{ResultCells: 1, GridDim: 100, ResultBytes: 100}
}

// overBudgetFile writes a sheet whose census exceeds tinyLimits' one-cell
// resident fallback.
func overBudgetFile(t *testing.T) sourcePath {
	t.Helper()
	path := filepath.Join(t.TempDir(), "big.tsvt")
	require.NoError(t, os.WriteFile(path, []byte("a\tb\n=A1&B1\tc\n"), 0o600))
	return sourcePath(path)
}

// TestRunTUI_PagerCarriesTheCallersLimits kills the adversary's surviving
// mutation: the pager's ComputeOptions must carry cfg.limits, so a formula
// over the touched-cells budget answers #LIMIT! in the frame — zeroed options
// would fall back to DefaultLimits and compute it.
func TestRunTUI_PagerCarriesTheCallersLimits(t *testing.T) {
	var frame string
	env := processEnv()
	env.Terminal = framing(&frame)
	path := filepath.Join(t.TempDir(), "limited.tsvt")
	require.NoError(t, os.WriteFile(path, []byte("=A2+A3\n1\n2\n"), 0o600))

	require.NoError(t, runTUI(t.Context(), env, paged(sourcePath(path))))
	assert.Contains(t, frame, "#LIMIT!",
		"the one-cell touched budget must refuse the two-cell walk")
}

// recordingFetcher is a Fetcher fake that reports whether it was called.
type recordingFetcher struct{ called bool }

func (r *recordingFetcher) Fetch(_ tsvsheet.ImportURL, accept tsvsheet.MediaType) (tsvsheet.FetchResult, error) {
	r.called = true
	return tsvsheet.FetchResult{ContentType: accept, Body: []byte("42")}, nil
}

// TestRunTUI_PagerCarriesTheCallersFetcher kills the other half of the same
// surviving mutation: an IMPORT cell in the visible window must fetch through
// cfg.fetcher — zeroed options carry a nil Fetcher and answer #IMPORT!.
func TestRunTUI_PagerCarriesTheCallersFetcher(t *testing.T) {
	var frame string
	env := processEnv()
	env.Terminal = framing(&frame)
	path := filepath.Join(t.TempDir(), "imported.tsvt")
	require.NoError(t, os.WriteFile(path, []byte("=importcell(\"https://x/v\")\nx\n"), 0o600))

	fetcher := &recordingFetcher{}
	limits := tsvsheet.DefaultLimits()
	limits.ResidentCells = 1
	cfg := editing(sourcePath(path))
	cfg.compute.limits, cfg.compute.fetcher = limits, fetcher
	require.NoError(t, runTUI(t.Context(), env, cfg))
	assert.True(t, fetcher.called, "the import must fetch through the injected fetcher")
	assert.Contains(t, frame, "42", "the fetched value renders in the window")
}

// TestOpenWindowed_StdinPassesThrough pins that stdin skips the probe so
// loadEditable's own file-required message stays the one the user sees.
func TestOpenWindowed_StdinPassesThrough(t *testing.T) {
	t.Parallel()

	windowed, _, closeSource := openWindowed("-", tinyLimits())
	assert.Nil(t, windowed)
	assert.Nil(t, closeSource)
}

// TestOpenWindowed_MissingFileFallsThrough pins the fall-through contract: a
// file the probe cannot open reports nothing windowed, and runTUI surfaces
// loadEditable's own pre-016 sentinel.
func TestOpenWindowed_MissingFileFallsThrough(t *testing.T) {
	t.Parallel()

	absent := sourcePath(filepath.Join(t.TempDir(), "absent.tsvt"))
	windowed, _, closeSource := openWindowed(absent, tinyLimits())
	assert.Nil(t, windowed)
	assert.Nil(t, closeSource)

	err := runTUI(t.Context(), processEnv(), editing(absent))
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

// TestOpenWindowed_DirectoryKeepsTheOldErrorSurface pins the adversary's
// finding: a directory source must fail exactly as it always has — through
// loadEditable's os.ReadFile with ErrOpenFile — never with a new engine
// sentinel from the probe.
func TestOpenWindowed_DirectoryKeepsTheOldErrorSurface(t *testing.T) {
	t.Parallel()

	dir := sourcePath(t.TempDir())
	windowed, _, closeSource := openWindowed(dir, tinyLimits())
	assert.Nil(t, windowed)
	assert.Nil(t, closeSource)

	err := runTUI(t.Context(), processEnv(), editing(dir))
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

// TestWindowOf_ClosesAFileThatItDoesNotPage proves that no descriptor stays open when a
// sheet is in budget, when its state is not known, or when the engine refuses a line.
func TestWindowOf_ClosesAFileThatItDoesNotPage(t *testing.T) {
	t.Parallel()

	small, err := os.Stat(string(sheetFile(t)))
	require.NoError(t, err)
	long := strings.Repeat("a", (1<<20)+2) + "\n"
	longInfo, err := os.Stat(writeTemp(t, "long.tsvt", long))
	require.NoError(t, err)
	for title, f := range map[string]fakeWindow{
		"in budget":      {FileInfo: small, ReaderAt: strings.NewReader(sampleSheet)},
		"no state":       {err: assert.AnError},
		"a refused line": {FileInfo: longInfo, ReaderAt: strings.NewReader(long)},
	} {
		isClosed := false
		f.closed = &isClosed
		windowed, drift, closeSource := windowOf(f, tsvsheet.DefaultLimits())
		assert.Nil(t, windowed, title)
		assert.Nil(t, drift, title)
		assert.Nil(t, closeSource, title)
		assert.True(t, isClosed, title)
	}

	refused := editing(sourcePath(writeTemp(t, "long.tsvt", long)))
	err = runTUI(t.Context(), processEnv(), refused)
	assert.ErrorIs(t, err, tsvsheet.ErrReadInput, "the refusal is the one of the editor")
}
