package cli

import (
	"context"

	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/refresh"
)

// editorConfig is what an editor of one sheet, in the terminal or in the browser, opens:
// the sheet, what it is computed with, and the auto-refresh cadence (a duration or an
// isnow pattern; empty = auto).
type editorConfig struct {
	source  sourcePath
	refresh refresh.Spec
	compute computation
}

// editing returns the action of a command that edits the sheet of its one argument.
func (e Env) editing(run func(context.Context, *cli.Command, editorConfig) error) cli.ActionFunc {
	return e.computing(1, func(ctx context.Context, c *cli.Command, x computation) error {
		source := sourcePath(c.Args().First())
		if source.isStdin() {
			return missingArgument(c)
		}
		return run(ctx, c, editorConfig{
			source:  source,
			refresh: refresh.Spec(c.String(flagRefreshInterval)),
			compute: x,
		})
	})
}

// tuiCommand builds the `tui` command.
func tuiCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdTUI,
		Usage:     "Edit a spreadsheet in a terminal UI.",
		ArgsUsage: argsUsageSheet,
		Description: `Open the spreadsheet in a terminal grid: navigate cells, edit any cell (a
value or an =formula), recompute, and save — the same capabilities as the
browser editor, driven by the same engine. The sheet is a required positional
file path.

Examples:
  tsv tui sheet.tsvt`,
		Flags: computeFlags(
			allowAnyPathsFlag(),
			&cli.StringFlag{
				Name:    flagRefreshInterval,
				Sources: cli.EnvVars("TSV_REFRESH_INTERVAL"),
				Value:   "", // empty selects the documented auto default: 1s with clock functions, else off
				Usage:   `Recompute the view: a duration (30s) or an isnow pattern ("M-F +[30mn]"); 0 disables. Default: 1s when the sheet has clock functions, else off`,
			},
		),
		Action: env.editing(func(ctx context.Context, _ *cli.Command, cfg editorConfig) error {
			return runTUI(ctx, env, cfg)
		}),
	}
}
