package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/tsvsheet/go-tsvsheet"
	"github.com/urfave/cli/v3"
)

// sheetView is the JSON projection of a spreadsheet: the source grid (rows) and
// — with --value — the computed grid (values). Both are 2-D row-major arrays, so
// a .tsvt round-trips through JSON (rows are lossless) and the grid is clean to
// munge with jq (e.g. `.rows[1][3]`, `.values`).
type sheetView struct {
	Rows   tsvsheet.Grid `json:"rows"`
	Values tsvsheet.Grid `json:"values,omitempty"`
}

// flagValue names the flag that adds the computed grid to the JSON.
const flagValue = "value"

// valueOutput requests the computed grid in the JSON output (the --value flag).
type valueOutput bool

// runParse parses a spreadsheet and writes its source grid as JSON — a stable,
// jq-friendly, round-trippable surface (see from-json). With isValues, the
// computed grid is included too (the sheet is evaluated, resolving embeds).
func runParse(streams Streams, source sourcePath, x computation, isValues valueOutput) error {
	reader, release, err := source.open(streams.In)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()

	parsed, err := parseSheet(reader, x.limits)
	if err != nil {
		return err
	}
	view := sheetView{Rows: parsed.Source()}
	if isValues {
		view.Values = parsed.ComputeWith(x.options(source))
	}
	return writeJSON(streams.Out, view)
}

// runFromJSON reads a sheetView JSON (from parse) and writes its source rows as
// TSV — the inverse of parse, so a spreadsheet round-trips through JSON. Any
// computed values in the input are ignored; the source rows are authoritative.
func runFromJSON(streams Streams, source sourcePath, limits tsvsheet.Limits) error {
	reader, release, err := source.open(streams.In)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()

	view, err := decodeSheetView(reader)
	if err != nil {
		return err
	}
	if err := vetGrid(view.Rows, limits); err != nil {
		return err
	}
	return tsvsheet.WriteTSV(streams.Out, view.Rows)
}

// decodeSheetView reads one sheetView. A key that parse does not write, a document without
// rows, and data after the document are syntax errors. Each would else give a wrong or an
// empty sheet without a word.
func decodeSheetView(r io.Reader) (sheetView, error) {
	var view sheetView
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&view); err != nil {
		return sheetView{}, tsvsheet.ErrSyntax.With(err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return sheetView{}, tsvsheet.ErrSyntax.With(err, "message", "data after the JSON document")
	}
	if view.Rows == nil {
		return sheetView{}, tsvsheet.ErrSyntax.With(nil, "message", "the JSON document has no rows")
	}
	return view, nil
}

// vetGrid refuses a decoded grid whose cell count exceeds the resident
// ceiling — the JSON round trip obeys the same budget as every load
// (spec 018); the decode transient is bounded by the input's own bytes.
func vetGrid(rows tsvsheet.Grid, limits tsvsheet.Limits) error {
	var cells int64
	for _, row := range rows {
		cells += int64(len(row))
	}
	budget := limits.EffectiveResidentCells()
	if cells > budget {
		return tsvsheet.ErrDocTooLarge.With(nil,
			"cells", cells, "budget", budget,
			"hint", "raise --max-cells to accept the cost")
	}
	return nil
}

// parseCommand builds the `parse` command.
func parseCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdParse,
		Usage:     "Parse a spreadsheet and emit its grid as JSON.",
		ArgsUsage: argSheetOptional,
		Description: `Parse a .tsvt spreadsheet (positional; omitted or "-" reads stdin) and write
its source grid as JSON {"rows": [[...]]} to stdout — round-trippable via
from-json and clean to munge with jq. With --value, the computed grid is
included as "values".

Examples:
  tsv parse sheet.tsvt | jq '.rows[1]'
  tsv parse --value sheet.tsvt | jq '.values'
  tsv parse sheet.tsvt | tsv from-json   # round-trip
  cat sheet.tsvt | tsv parse`,
		Flags: computeFlags(
			&cli.BoolFlag{
				Name:    flagValue,
				Sources: cli.EnvVars("TSV_PARSE_VALUE"),
				Usage:   "Include the computed grid as \"values\"",
			},
			allowAnyPathsFlag(),
		),
		Action: env.computing(1, func(ctx context.Context, c *cli.Command, x computation) error {
			return runParse(env.streams(ctx), sourcePath(c.Args().First()), x, valueOutput(c.Bool(flagValue)))
		}),
	}
}

// fromJSONCommand builds the `from-json` command.
func fromJSONCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdFromJSON,
		Usage:     "Reconstruct a spreadsheet from parse's JSON.",
		ArgsUsage: argSheetOptional,
		Description: `Read a {"rows": [[...]]} JSON document (as emitted by parse; positional,
omitted or "-" reads stdin) and write the spreadsheet back as TSV to stdout —
the inverse of parse. Computed "values" in the input are ignored.

Examples:
  tsv parse sheet.tsvt | tsv from-json
  jq '.rows[0] |= ascii_upcase' data.json | tsv from-json`,
		Action: atMost(1, func(ctx context.Context, c *cli.Command) error {
			return runFromJSON(env.streams(ctx), sourcePath(c.Args().First()), maxCellsLimits(c))
		}),
	}
}
