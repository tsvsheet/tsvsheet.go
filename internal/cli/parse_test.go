package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsvsheet/go-tsvsheet"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

func TestRunParse_JSON(t *testing.T) {
	t.Parallel()

	// The source grid is emitted verbatim as "rows"; without --value there is
	// no "values".
	streams, out, _ := streamsWith("a\t\t=A1\n")
	require.NoError(t, runParse(streams, "-", plain(), false))
	body := out.String()
	assert.Contains(t, body, `"rows"`)
	assert.Contains(t, body, `"=A1"`)
	assert.NotContains(t, body, `"values"`)
}

func TestRunParse_WithValues(t *testing.T) {
	t.Parallel()

	// --value adds the computed grid.
	streams, out, _ := streamsWith("2\t=A1*10\n")
	require.NoError(t, runParse(streams, "-", plain(), true))
	body := out.String()
	assert.Contains(t, body, `"values"`)
	assert.Contains(t, body, `"20"`) // A1*10 = 20
}

func TestRunFromJSON_RoundTrip(t *testing.T) {
	t.Parallel()

	streams, out, _ := streamsWith(`{"rows":[["a","","=A1"],["1","2","3"]]}`)
	require.NoError(t, runFromJSON(streams, "-", tsvsheet.DefaultLimits()))
	assert.Equal(t, "a\t\t=A1\n1\t2\t3\n", out.String())
}

func TestRunFromJSON_BadJSON(t *testing.T) {
	t.Parallel()

	streams, _, _ := streamsWith("not json")
	err := runFromJSON(streams, "-", tsvsheet.DefaultLimits())
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)
}

func TestRunFromJSON_FileMissing(t *testing.T) {
	t.Parallel()

	streams, _, _ := streamsWith("")
	err := runFromJSON(streams, "/no/such.json", tsvsheet.DefaultLimits())
	require.Error(t, err)
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

func TestRunParse_SyntaxError(t *testing.T) {
	t.Parallel()

	streams, _, _ := streamsWith("1\t=sum(\n")
	err := runParse(streams, "-", plain(), false)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrSyntax)
}

func TestRunParse_FileMissing(t *testing.T) {
	t.Parallel()

	streams, _, _ := streamsWith("")
	err := runParse(streams, "/no/such.tsvt", plain(), false)
	require.Error(t, err)
	assert.ErrorIs(t, err, constants.ErrOpenFile)
}

func TestCLI_Parse(t *testing.T) {
	out, err := runPiped(t, sampleSheet, "parse")
	require.NoError(t, err)
	assert.Contains(t, out, `"rows"`)
	assert.Contains(t, out, `=A1+B1`)      // source grid carries the formula
	assert.NotContains(t, out, `"values"`) // computed grid omitted without the flag
}

func TestCLI_ParseWithValue(t *testing.T) {
	out, err := runPiped(t, sampleSheet, "parse", "--value")
	require.NoError(t, err)
	assert.Contains(t, out, `"values"`)
	assert.Contains(t, out, `"5"`) // C1 = A1+B1 = 5, in the computed grid
}

func TestCLI_ParseRoundTripsThroughFromJSON(t *testing.T) {
	// parse → from-json reconstructs the original source.
	json, err := runCLI(t, "parse", writeTemp(t, "s.tsvt", sampleSheet))
	require.NoError(t, err)
	back, err := runPiped(t, json, "from-json")
	require.NoError(t, err)
	assert.Equal(t, sampleSheet, back)
}

func TestRunParse_ReadError(t *testing.T) {
	t.Parallel()

	streams := Streams{In: failReader{}, Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}
	err := runParse(streams, "-", plain(), false)
	require.Error(t, err)
	assert.ErrorIs(t, err, tsvsheet.ErrReadInput)
}

// TestRunFromJSON_RefusesOverBudgetGrids pins the JSON round trip's budget at
// the unit level (the integration suite drives it through the full CLI): a
// decoded grid over the resident ceiling refuses as ErrDocTooLarge with the
// flag hint; in budget it round-trips.
func TestRunFromJSON_RefusesOverBudgetGrids(t *testing.T) {
	t.Parallel()

	tight := tsvsheet.DefaultLimits()
	tight.ResidentCells = 2
	path := writeTemp(t, "grid.json", `{"rows":[["a","b"],["c","d"]]}`)
	err := runFromJSON(Streams{Out: &bytes.Buffer{}}, sourcePath(path), tight)
	require.ErrorIs(t, err, tsvsheet.ErrDocTooLarge)
	assert.Contains(t, err.Error(), "--max-cells")

	tight.ResidentCells = 4
	require.NoError(
		t,
		runFromJSON(Streams{Out: &bytes.Buffer{}}, sourcePath(path), tight),
		"the budget itself is allowed",
	)

	out := &bytes.Buffer{}
	require.NoError(t, runFromJSON(Streams{Out: out}, sourcePath(path), tsvsheet.DefaultLimits()))
	assert.Equal(t, "a\tb\nc\td\n", out.String())
}

// TestRunFromJSON_RefusesADocumentThatIsNotASheet proves that a mistyped key, a document
// without rows and trailing data are errors. Each gave an empty or a wrong sheet before.
func TestRunFromJSON_RefusesADocumentThatIsNotASheet(t *testing.T) {
	t.Parallel()

	for _, in := range []string{
		`{"rwos":[["a"]]}`, `{}`, `null`, `{"rows":null}`, `{"rows":[["a"]],"note":1}`, `{"rows":[["a"]]} x`, `{"rows":[["a"]]}{"rows":[]}`,
	} {
		out, err := runPiped(t, in, cmdFromJSON)
		require.ErrorIs(t, err, tsvsheet.ErrSyntax, in)
		assert.Empty(t, out, in)
	}
	out, err := runPiped(t, `{"rows":[]}`, cmdFromJSON)
	require.NoError(t, err)
	assert.Empty(t, out)
}

// TestFromJSON_AcceptsWhatParseWrites proves that the computed grid of --value, which
// from-json has no use for, does not stop the round trip.
func TestFromJSON_AcceptsWhatParseWrites(t *testing.T) {
	t.Parallel()

	for _, sheet := range []string{sampleSheet, "", "\n"} {
		document, err := runPiped(t, sheet, cmdParse, "--"+flagValue)
		require.NoError(t, err)
		back, err := runPiped(t, document, cmdFromJSON)
		require.NoError(t, err)
		assert.Equal(t, sheet, back)
	}
}
