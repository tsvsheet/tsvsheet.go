package cli

import (
	"context"

	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// arity is a number of arguments.
type arity int

// atMost returns an action that refuses more than n arguments, and else runs action. An
// argument that a command ignores is a mistake that the user does not see.
func atMost(n arity, action cli.ActionFunc) cli.ActionFunc {
	return func(ctx context.Context, c *cli.Command) error {
		if c.Args().Len() > int(n) {
			return constants.ErrTooManyArguments.With(nil, "unexpected", c.Args().Get(int(n)))
		}
		return action(ctx, c)
	}
}

// jsonFlag names the explain command's --json option.
const jsonFlag = "json"

// argsUsageSheet is the positional form every command that computes a sheet
// declares, so the three that spell it cannot drift apart in help output.
const argsUsageSheet = "<sheet>"

// positional is a command's positional arguments. Required inputs (the .tsvt
// spreadsheet path, and the cell address for explain) are positional — never
// flags — so invocations read as `tsv explain D2 sheet.tsvt`.
type positional []string

// sheets returns one source per positional argument, or a lone stdin source
// when none were given. Commands that accept many sheets read every argument
// through this, so an extra path is never silently dropped.
func (p positional) sheets() []sourcePath {
	if len(p) == 0 {
		return []sourcePath{""}
	}
	sources := make([]sourcePath, len(p))
	for i, arg := range p {
		sources[i] = sourcePath(arg)
	}
	return sources
}
