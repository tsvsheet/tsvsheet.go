package cli

import (
	"context"
	"path/filepath"

	"github.com/tsvsheet/go-tsvsheet"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/importer"
	"github.com/tsvsheet/tsvsheet.go/internal/loader"
)

// computation is what a command computes a sheet with: the flags that each computing
// command has in common, resolved.
type computation struct {
	// fetcher gets the imports of a sheet. It is nil when imports are off.
	fetcher tsvsheet.Fetcher
	// cache is the cache of fetcher, which a frontend clears to fetch again.
	cache        *importer.Cache
	now          Clock
	limits       tsvsheet.Limits
	isUnconfined pathAccess
}

// computing returns the action of a command that computes a sheet and takes at most n
// arguments. It resolves the data base and the imports, runs run, and then stops the data
// server that --data started, also when run fails.
func (e Env) computing(n arity, run func(context.Context, *cli.Command, computation) error) cli.ActionFunc {
	return atMost(n, func(ctx context.Context, c *cli.Command) error {
		base, closeData, err := e.resolveData(ctx, c)
		if err != nil {
			return err
		}
		defer func() { _ = closeData() }()
		fetcher, cache, err := resolveImport(c, base)
		if err != nil {
			return err
		}
		return run(ctx, c, computation{
			fetcher:      fetcher,
			cache:        cache,
			now:          e.Now,
			limits:       maxCellsLimits(c),
			isUnconfined: pathAccess(c.Bool(flagAllowAnyPaths)),
		})
	})
}

// options returns the compute options for a source. The references of a file resolve
// against its own directory. Those of stdin have no directory, so they are #REF!.
func (x computation) options(source sourcePath) tsvsheet.ComputeOptions {
	opts := tsvsheet.ComputeOptions{At: x.now(), Limits: x.limits, Fetcher: x.fetcher}
	if source.isStdin() {
		return opts
	}
	path := filepath.Clean(string(source))
	opts.Loader = sheetLoader(loader.Dir(filepath.Dir(path)), x.isUnconfined, x.limits)
	opts.Base = tsvsheet.Path(filepath.Base(path))
	return opts
}

// computeFlags returns the flags of a command that computes a sheet: its own, and those
// of the imports and the data base.
func computeFlags(own ...cli.Flag) []cli.Flag {
	return append(append(own, importFlags()...), dataFlags()...)
}

// allowAnyPathsFlag returns the flag that lets a sheet read files outside its directory.
func allowAnyPathsFlag() cli.Flag {
	return &cli.BoolFlag{
		Name:    flagAllowAnyPaths,
		Sources: cli.EnvVars("TSV_ALLOW_ANY_PATHS"),
		Usage:   usageAllowAnyPaths,
	}
}
