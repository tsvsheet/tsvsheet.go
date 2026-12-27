package cli

import (
	"context"
	"io"

	"github.com/tsvsheet/go-tsvsheet"
	"github.com/tsvsheet/go-tsvsheet/render"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// The flags of render, with their usage text.
const (
	flagFormat  = "format"
	usageFormat = "Output format for the computed grid: tsv (default), csv, html, or markdown (md)"
	flagHidden  = "hidden"
	usageHidden = "What to do with rows and columns the sheet hides: keep (default) or drop"
	flagCell    = "cell"
	usageCell   = "Print only this cell's computed value, verbatim (A1 notation), instead of the grid"
)

// rendering is what render writes: one cell, or the grid in a format.
type rendering struct {
	format render.Format
	hidden hiddenPolicy
	cell   cellRef
}

// runRender parses the spreadsheet, computes it (resolving SHEET(...) references
// when the source is a file), and writes the resulting value grid in the chosen
// format. Errors go to the caller (and thence stderr); stdout carries only the
// computed grid, so render composes in unix pipelines.
func runRender(streams Streams, source sourcePath, x computation, how rendering) error {
	reader, release, err := source.open(streams.In)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()

	doc, err := parseDocument(reader, x.limits)
	if err != nil {
		return err
	}
	grid := doc.Sheet().ComputeWith(x.options(source))
	if how.cell != "" {
		return writeCell(streams.Out, grid, how.cell)
	}
	view, _ := doc.View()
	table, err := tableOf(grid, view, how.hidden)
	if err != nil {
		return err
	}
	return table.Write(streams.Out, how.format)
}

// cellRef is an A1 address naming the single cell --cell extracts.
type cellRef string

// writeCell prints one computed cell verbatim — no tab joining, no format, no
// escaping — with a single trailing newline;
// TestRender_CellPrintsOneValueVerbatim asserts those bytes, terminator
// included. This is the emitter-sheet escape hatch: a cell whose computed
// value is a whole SVG, dot graph or JSON document does not survive the TSV
// grid, which refuses a value with a line break.
// `tsv render --cell B2 chart.tsvt > chart.svg` is the whole pipeline.
//
// The trailing newline follows the unix convention and suits every text
// target; a variant that omits it would be its own flag, left uninvented
// until someone needs it.
func writeCell(w io.Writer, grid tsvsheet.Grid, cell cellRef) error {
	addr, err := tsvsheet.ParseAddress(tsvsheet.AddressText(cell))
	if err != nil {
		return tsvsheet.ErrInvalidValue.With(err, flagCell, string(cell))
	}
	if addr.Row < 0 || addr.Row >= len(grid) || addr.Col < 0 || addr.Col >= len(grid[addr.Row]) {
		// Outside the computed grid: the sheet does not have that cell, which
		// is a usage error, not an empty answer.
		return constants.ErrOutsideGrid.With(nil, flagCell, string(cell))
	}
	return writeLine(w, outputLine(grid[addr.Row][addr.Col]))
}

// outputLine is one text that a command writes.
type outputLine string

// writeLine writes a text and a line break.
func writeLine(w io.Writer, line outputLine) error {
	if _, err := io.WriteString(w, string(line)+"\n"); err != nil {
		return tsvsheet.ErrWriteFile.With(err)
	}
	return nil
}

// renderCommand builds the `render` command.
func renderCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdRender,
		Usage:     "Compute a spreadsheet and write the values (TSV, CSV, HTML, or Markdown).",
		ArgsUsage: argSheetOptional,
		Description: `Compute a .tsvt spreadsheet — a grid of literal and =formula cells — and
write the computed value grid to stdout. The sheet is positional; omitted or
"-" reads stdin. --format selects the serialization: tsv (the default), csv,
html (a <table>), or markdown (a pipe table; md is an alias).

A sheet's own hide directives are advisory to a viewport, not to a pipeline,
so hidden rows and columns are written out like any other data.
--hidden=drop asks for the projected artifact instead, with them removed.
Declared header rows are marked up where a format can carry them (HTML thead).

--cell REF prints one computed cell verbatim instead of the grid — no tabs,
no escaping, embedded newlines intact — which is how a sheet that computes a
whole SVG, dot graph or JSON document hands it to the next program. A value with
a TAB or a line break has no form in a TSV grid, so tsv refuses such a grid and
names the cell; use --cell or another format.

Examples:
  tsv render sheet.tsvt
  tsv render --cell B2 chart.tsvt > chart.svg
  tsv render --cell A1 graph.tsvt | dot -Tsvg
  tsv render --format csv sheet.tsvt
  tsv render -f markdown sheet.tsvt
  cat sheet.tsvt | tsv render`,
		Flags: computeFlags(
			&cli.StringFlag{
				Name:    flagFormat,
				Aliases: []string{"f"},
				Sources: cli.EnvVars("TSV_FORMAT"),
				Value:   string(render.TSV),
				Usage:   usageFormat,
			},
			&cli.StringFlag{
				Name:    flagHidden,
				Sources: cli.EnvVars("TSV_HIDDEN"),
				Value:   string(hiddenKeep),
				Usage:   usageHidden,
			},
			&cli.StringFlag{
				Name:    flagCell,
				Sources: cli.EnvVars("TSV_CELL"),
				Value:   "", // empty is the default: the whole grid, as always
				Usage:   usageCell,
			},
			allowAnyPathsFlag(),
		),
		Action: env.computing(1, func(ctx context.Context, c *cli.Command, x computation) error {
			return runRender(env.streams(ctx), sourcePath(c.Args().First()), x, rendering{
				format: render.Format(c.String(flagFormat)),
				hidden: hiddenPolicy(c.String(flagHidden)),
				cell:   cellRef(c.String(flagCell)),
			})
		}),
	}
}
