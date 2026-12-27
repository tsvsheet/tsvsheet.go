package cli

import (
	"context"
	"errors"
	"log/slog"

	golog "github.com/gomatic/go-log"
	"github.com/tsvsheet/go-tsvsheet"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

const (
	name        = "tsv"
	usage       = "A spreadsheet in plain text: a .tsvt grid of values and =formulas."
	description = `tsv computes a .tsvt spreadsheet — a TAB-separated grid whose cells are
literal values or =formulas that address other cells in A1 notation (B2,
D2:D4) — and emits the computed grid, kept diffable as text.

The sheet is a positional argument; an omitted sheet (or "-") is read from
stdin.

Non-interactive commands write to stdout, so they compose in unix pipelines:
  tsv render sheet.tsvt | column -t
  cat sheet.tsvt | tsv check`
)

// ExitCode is the exit code of the program.
type ExitCode int

// The exit codes of M1.
const (
	exitOK          ExitCode = 0
	exitError       ExitCode = 1
	exitSyntaxError ExitCode = 2
)

// command names.
const (
	cmdRender     = "render"
	cmdParse      = "parse"
	cmdFromJSON   = "from-json"
	cmdCheck      = "check"
	cmdExplain    = "explain"
	cmdEval       = "eval"
	cmdApply      = "apply"
	cmdData       = "data"
	cmdServe      = "serve"
	cmdServeSheet = "sheet"
	cmdServeAPI   = "api"
	cmdTUI        = "tui"
	cmdComplete   = "completion"
	cmdMan        = "man"
)

// builtinCompletionName renames urfave/cli's auto-added (hidden) shell-completion
// command so it does not collide with this repo's own visible `completion`
// command. EnableShellCompletion still drives on-the-fly <TAB> completion via the
// --generate-shell-completion flag; the renamed built-in only supplies the
// per-shell script templates that the `completion` command delegates to.
const builtinCompletionName = "__completion"

// argSheetOptional is the ArgsUsage for commands whose sheet argument may be
// omitted to read stdin.
const argSheetOptional = "[sheet]"

// argSheetsOptional is the ArgsUsage for commands that accept any number of
// sheets and fall back to stdin when given none.
const argSheetsOptional = "[sheet...]"

// flagMaxCells names the global resource-cap flag.
const flagMaxCells = "max-cells"

// The global logging flag names, read back from the parsed command.
const (
	flagLogLevel  = "log-level"
	flagLogFormat = "log-format"
)

// Command returns the command tree of the program.
func Command(env Env) *cli.Command {
	root := &cli.Command{
		Name:                       name,
		Usage:                      usage,
		Description:                description,
		Version:                    env.Version,
		EnableShellCompletion:      true,
		ShellCompletionCommandName: builtinCompletionName,
		DefaultCommand:             cmdRender,
		Writer:                     env.Out,
		ErrWriter:                  env.Err,
		Before:                     checkGlobals,
		// Main reports an error, so the library must not.
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Flags:          append(loggerFlags(), maxCellsFlag()),
		Commands: []*cli.Command{
			renderCommand(env),
			parseCommand(env),
			fromJSONCommand(env),
			checkCommand(env),
			explainCommand(env),
			evalCommand(env),
			applyCommand(env),
			serveCommand(env),
			dataCommand(env),
			tuiCommand(env),
			completionCommand(),
			manCommand(),
		},
	}
	refuseBadFlags(root)
	return root
}

// refuseBadFlags makes each command of a tree return a flag error as it is. The library
// would else print the help into the output of the pipeline.
func refuseBadFlags(c *cli.Command) {
	c.OnUsageError = func(_ context.Context, _ *cli.Command, err error, _ bool) error {
		return constants.ErrInvalidFlag.With(err)
	}
	for _, sub := range c.Commands {
		refuseBadFlags(sub)
	}
}

// checkGlobals refuses a global flag with a value that has no meaning.
func checkGlobals(ctx context.Context, c *cli.Command) (context.Context, error) {
	if err := logging(c).Validate(); err != nil {
		return ctx, constants.ErrInvalidFlag.With(err)
	}
	if n := c.Int(flagMaxCells); n < 0 {
		return ctx, constants.ErrInvalidFlag.With(nil, flagMaxCells, n)
	}
	return ctx, nil
}

// logging returns the logging configuration of the global flags.
func logging(c *cli.Command) golog.LoggerConfig {
	return golog.LoggerConfig{
		Level:  golog.Level(c.Root().String(flagLogLevel)),
		Format: golog.Format(c.Root().String(flagLogFormat)),
	}
}

// logger returns the logger of a command. It writes to the diagnostics of the process.
func (e Env) logger(c *cli.Command) *slog.Logger { return logging(c).NewLogger(e.Err) }

// maxCellsFlag caps how large any single formula result or grid may grow, so an
// untrusted sheet cannot exhaust memory. Zero (the default) keeps DefaultLimits.
func maxCellsFlag() cli.Flag {
	return &cli.IntFlag{
		Name:    flagMaxCells,
		Sources: cli.EnvVars("TSV_MAX_CELLS"),
		Usage:   "cap on the cells, grid dimension, and bytes a single formula result or grid may reach (0 = built-in default)",
		Value:   0,
	}
}

// maxCellsLimits resolves the global --max-cells flag to resource limits: a
// positive cap is the single ceiling for every budget — the cells one written
// reference may span (SpanCells), the cells and bytes one formula result may
// reach, and the grid dimension an edit may grow to; zero (the default) keeps
// the engine's generous DefaultLimits. An over-budget reference or result
// computes to #LIMIT! (SPECIFICATION §6).
func maxCellsLimits(c *cli.Command) tsvsheet.Limits {
	if n := c.Root().Int(flagMaxCells); n > 0 {
		return tsvsheet.Limits{ResultCells: n, GridDim: n, ResultBytes: n, SpanCells: n}
	}
	return tsvsheet.DefaultLimits()
}

// loggerFlags builds the global --log-level / --log-format flags. They have no
// Destination: each command reads its own parsed values.
func loggerFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name:    flagLogLevel,
			Sources: cli.EnvVars("TSV_LOG_LEVEL"),
			Value:   "info",
			Usage:   "Logging level (debug, info, warn, error)",
		},
		&cli.StringFlag{
			Name:    flagLogFormat,
			Sources: cli.EnvVars("TSV_LOG_FORMAT"),
			Value:   "text",
			Usage:   "Log output format (text, json)",
		},
	}
}

// Main runs the program and returns its exit code.
//
// Contract:
//   - M1: 0 is success. 2 is a syntax error of a sheet, or a mistake in the command line.
//     1 is any other error, and a check that found diagnostics.
//   - M2: an error is one log record on env.Err. A command that printed its help or its
//     diagnostics has no record.
//   - M3: env.Out gets only the result of a command.
func Main(ctx context.Context, env Env, args []string) ExitCode {
	root := Command(env)
	err := root.Run(ctx, args)
	if err != nil && !isUsage(err) && !isDiagnostics(err) {
		env.logger(root).ErrorContext(ctx, name, "error", err)
	}
	return exitCode(err)
}

// exitCode maps an error to the exit code of M1.
func exitCode(err error) ExitCode {
	switch {
	case err == nil:
		return exitOK
	case isSyntaxError(err), isUsage(err), isMistake(err):
		return exitSyntaxError
	default:
		return exitError
	}
}

// isMistake reports whether an error is about the flags or the number of arguments.
func isMistake(err error) bool {
	return errors.Is(err, constants.ErrInvalidFlag) || errors.Is(err, constants.ErrTooManyArguments)
}
