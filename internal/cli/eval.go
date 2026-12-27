package cli

import (
	"context"
	"io"
	"strings"

	"github.com/tsvsheet/go-tsvsheet"
	"github.com/tsvsheet/go-tsvsheet/render"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// evalArg is the raw expression argument: the first positional, or "" to read
// the expression from stdin.
type evalArg string

// evalExpr is a resolved, non-empty expression ready to compute — the input
// with surrounding whitespace and a single leading '=' stripped.
type evalExpr string

// runEval computes a single formula/expression and writes its value to stdout,
// followed by a newline. A formula with more than one value writes its grid as TSV. The expression comes from arg, or from stdin when arg
// is empty (unix discipline). A leading '=' is optional. The expression is
// wrapped as the sole cell of a one-cell sheet and computed, so it may use any
// function or operator the engine supports; a reference to another cell has no
// surrounding grid to resolve against and yields #REF!, which is correct.
func runEval(streams Streams, arg evalArg, x computation) error {
	expr, err := resolveExpr(streams.In, arg)
	if err != nil {
		return err
	}
	parsed, err := tsvsheet.Parse([]byte("=" + string(expr) + "\n"))
	if err != nil {
		return err
	}
	return writeEvaluated(streams.Out, parsed.ComputeWith(x.options("")))
}

// writeEvaluated writes the grid of a one-cell sheet. The grid grows when the formula has
// more than one value. A lone value is written verbatim, so it can hold line breaks.
func writeEvaluated(w io.Writer, grid tsvsheet.Grid) error {
	if len(grid) == 1 && len(grid[0]) == 1 {
		return writeLine(w, outputLine(grid[0][0]))
	}
	return render.All(grid, tsvsheet.View{}).Write(w, render.TSV)
}

// resolveExpr resolves the expression to compute: arg when non-empty, otherwise
// the whole of stdin. Surrounding whitespace and a single leading '=' are
// stripped; an expression that is empty after stripping is ErrMissingArgument.
func resolveExpr(in io.Reader, arg evalArg) (evalExpr, error) {
	raw := string(arg)
	if raw == "" {
		data, err := readAll(in)
		if err != nil {
			return "", err
		}
		raw = string(data)
	}
	expr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "="))
	if expr == "" {
		return "", constants.ErrMissingArgument.With(nil, "argument", "expression")
	}
	if strings.ContainsAny(expr, "\t\n\r") {
		return "", constants.ErrMultiCellExpression.With(nil)
	}
	return evalExpr(expr), nil
}

// evalCommand builds the `eval` command.
func evalCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdEval,
		Usage:     "Compute a single formula or expression and print its value.",
		ArgsUsage: "[expression]",
		Description: `Evaluate one formula or expression and write its value to stdout. The
expression is positional; omitted (or empty) reads it from stdin. A leading
'=' is optional. There is no surrounding grid, so a reference to another cell
(A2, B3) resolves to #REF! — eval is for self-contained expressions.

IMPORT* works here as it does anywhere: an absolute URL needs --allow-import
and an --import-host, and a relative reference resolves against --data.

Examples:
  tsv eval '=1+2'          # 3
  tsv eval 'SUM(1,2,3)'    # 6
  tsv eval '1/0'           # #DIV/0!
  tsv eval 'sequence(3)'   # 1, 2 and 3, one on each line
  echo '=2^10' | tsv eval  # 1024
  tsv eval --data ./data '=importcell("rate.tsv")'`,
		Flags: computeFlags(),
		Action: env.computing(1, func(ctx context.Context, c *cli.Command, x computation) error {
			return withUsageHelp(c, runEval(env.streams(ctx), evalArg(c.Args().First()), x))
		}),
	}
}
