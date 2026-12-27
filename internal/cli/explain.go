package cli

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/tsvsheet/go-tsvsheet"
	"github.com/urfave/cli/v3"
)

// explainConfig binds the explain command's source, target cell, output form,
// and the compute environment a trace resolves against.
type explainConfig struct {
	source  sourcePath
	cell    tsvsheet.AddressText
	compute computation
	isJSON  jsonOutput
}

// jsonOutput selects the JSON rendering of a trace.
type jsonOutput bool

// runExplain traces how the target cell was computed, writing a human-readable
// report or JSON to the output stream.
func runExplain(streams Streams, cfg explainConfig) error {
	at, err := tsvsheet.ParseAddress(cfg.cell)
	if err != nil {
		return err
	}
	reader, release, err := cfg.source.open(streams.In)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()

	parsed, err := parseSheet(reader, cfg.compute.limits)
	if err != nil {
		return err
	}
	trace, err := tsvsheet.ExplainWith(parsed, at, cfg.compute.options(cfg.source))
	if err != nil {
		return err
	}
	return writeTrace(streams.Out, trace, cfg.isJSON)
}

// writeTrace renders a trace as JSON or a human-readable report.
func writeTrace(w io.Writer, trace tsvsheet.Trace, isJSON jsonOutput) error {
	if isJSON {
		return writeJSON(w, trace)
	}
	return writeTraceText(w, trace)
}

// writeTraceText writes the human-readable trace report.
//
// The report names where each IMPORT* went. Every import failure is the same #IMPORT! in
// the grid, so this is the only place where the specific reason is visible. A note says
// where the cell reads differently than the same text would in a conventional
// spreadsheet. `check` says so at authoring time; a reader who has not run check still
// learns here why the cell holds its value.
func writeTraceText(w io.Writer, trace tsvsheet.Trace) error {
	lines := make([]string, 0, 2+len(trace.Inputs)+len(trace.Imports)+len(trace.Notes))
	lines = append(lines, trace.Cell+" = "+trace.Value)
	if trace.Formula != "" {
		lines = append(lines, "  formula: "+trace.Formula)
	}
	for _, in := range trace.Inputs {
		lines = append(lines, "  "+in.Ref+" = "+in.Value)
	}
	for _, imp := range trace.Imports {
		lines = append(lines, "  import "+imp.Source+" -> "+importOutcome(imp))
	}
	for _, note := range trace.Notes {
		lines = append(lines, "  note: "+note)
	}
	return writeLine(w, outputLine(strings.Join(lines, "\n")))
}

// importOutcome renders one import's result: the URL it reached, or why it
// did not.
func importOutcome(imp tsvsheet.TraceImport) string {
	if imp.Error != "" {
		return "FAILED: " + imp.Error
	}
	return imp.URL
}

// writeJSON encodes v as indented JSON followed by a newline.
func writeJSON(w io.Writer, v any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(v); err != nil {
		return tsvsheet.ErrWriteFile.With(err)
	}
	return nil
}

// explainCommand builds the `explain` command.
func explainCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdExplain,
		Usage:     "Trace how one cell was computed.",
		ArgsUsage: "<cell> [sheet]",
		Description: `Explain a single cell: its value, the formula that produced it (empty for a
literal), and the resolved value of each cell the formula reads. The cell is
required and positional; the sheet follows (omitted or "-" reads stdin).

An IMPORT* formula also reports where each import went — the URL it resolved
to, or the specific reason it failed. Every import failure is the same opaque
#IMPORT! in the grid, so this is the only place a denied host and a traversal
above the data base look different.

A cell whose formula reads differently here than the same text would in a
conventional spreadsheet carries a "note:" line saying so — =-2^2 is -4 here and
4 in Excel — so the difference is something you are told rather than something
you find later in a wrong total. tsv check reports the same at authoring time.

Examples:
  tsv explain D2 sheet.tsvt
  tsv explain D2 --json sheet.tsvt
  tsv explain A1 --data ./data sheet.tsvt`,
		Flags: computeFlags(
			&cli.BoolFlag{
				Name:    jsonFlag,
				Sources: cli.EnvVars("TSV_EXPLAIN_JSON"),
				Usage:   "Emit the trace as JSON",
			},
			allowAnyPathsFlag(),
		),
		Action: env.computing(2, func(ctx context.Context, c *cli.Command, x computation) error {
			if c.Args().First() == "" {
				return missingArgument(c)
			}
			return runExplain(env.streams(ctx), explainConfig{
				source:  sourcePath(c.Args().Get(1)),
				cell:    tsvsheet.AddressText(c.Args().First()),
				compute: x,
				isJSON:  jsonOutput(c.Bool(jsonFlag)),
			})
		}),
	}
}
