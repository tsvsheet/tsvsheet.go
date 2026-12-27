package cli

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

// defaultServeHost is the loopback address serve binds by default — a single-user
// local editor stays off the network unless the operator opts in.
const defaultServeHost = "127.0.0.1"

// flagRefreshInterval sets the browser's auto-refresh cadence for volatile
// (clock-dependent) cells.
const flagRefreshInterval = "refresh-interval"

// serveCommand builds the `serve` command group: one front door for every
// surface this binary can serve. The sheet editor and the document API are
// separate subcommands rather than one flag-switched server, because they
// answer different questions — "let me edit this file" and "let a client edit
// documents under this directory" — and a reader should not have to infer
// which from the arguments.
func serveCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:  cmdServe,
		Usage: "Serve a surface: a browser editor for one sheet, or the document API for a directory.",
		Description: `Every server this binary can run, under one command.

  tsv serve sheet <sheet.tsvt>   a browser editor for one spreadsheet file
  tsv serve api --root DIR       the document API: read, edit by op batches,
                                 watch, and read computed values over HTTP

Both bind loopback by default. The editor writes host files; the API confines
every path to its root.`,
		Commands: []*cli.Command{sheetCommand(env), apiCommand(env)},
		// A bare `tsv serve` or an old-style `tsv serve sheet.tsvt` lands
		// here. Without an Action, urfave answers the latter with "No help
		// topic for 'sheet.tsvt'" and exits 3 — a code this repo does not use,
		// produced by an os.Exit inside the parser that bypasses the exit-code
		// mapping entirely. Since `serve` took a sheet positional until this
		// change, that is precisely the path every existing invocation takes,
		// so it says what happened and exits like any other usage mistake.
		Action: func(_ context.Context, c *cli.Command) error {
			if named := c.Args().First(); named != "" {
				_, _ = fmt.Fprintf(env.Err, serveMovedNotice, named, named)
			}
			return missingArgument(c)
		},
	}
}

// serveMovedNotice explains the one breaking change of this command group to
// whoever typed the form that used to work.
const serveMovedNotice = "tsv serve now takes a surface: did you mean `tsv serve sheet %s`?\n" +
	"  tsv serve sheet %s   browser editor for one spreadsheet\n" +
	"  tsv serve api --root DIR   the document API for a directory\n"

// sheetCommand builds the `serve sheet` command: the single-document browser
// editor. It is an explicit subcommand because `serve` also takes a positional
// sheet: a file literally named "sheet" would otherwise be ambiguous to a
// reader and to the parser.
func sheetCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdServeSheet,
		Usage:     "Serve a browser spreadsheet editor for one sheet.",
		ArgsUsage: argsUsageSheet,
		Description: `Host a local web spreadsheet backed by the tsvsheet engine: edit any cell
(a value or an =formula) in the browser, recompute live, and save. The sheet
is a required positional file path (serve saves edits back to it, so stdin is
not accepted).

This is a single-user local editor: the browser reads and WRITES host files
(Save overwrites the sheet, and references can read its directory). It binds
127.0.0.1 by default. It then answers only a request that names this computer,
and it refuses cross-origin requests; do not bind a non-loopback --host on an
untrusted network.

Examples:
  tsv serve sheet sheet.tsvt
  tsv serve sheet --host 0.0.0.0 --port 8080 sheet.tsvt`,
		Flags: computeFlags(
			hostFlag(),
			&cli.IntFlag{
				Name:    flagPort,
				Aliases: []string{"p"},
				Sources: cli.EnvVars("PORT"),
				Value:   8080,
				Usage:   "Port to listen on (0 asks the kernel for a free one)",
			},
			allowAnyPathsFlag(),
			&cli.StringFlag{
				Name:    flagRefreshInterval,
				Sources: cli.EnvVars("TSV_REFRESH_INTERVAL"),
				Value:   "", // empty selects the documented auto default: 1s with clock functions, else off
				Usage:   `Auto-recompute the browser view: a duration (30s) or an isnow pattern ("M-F +[30mn] >=9 <=17"); 0 disables. Default: 1s when the sheet has clock functions (TODAY/NOW/ISNOW), else off`,
			},
		),
		Action: env.editing(func(ctx context.Context, c *cli.Command, cfg editorConfig) error {
			return serveSheet(ctx, env, bindingOf(c, env.logger(c)), cfg)
		}),
	}
}
