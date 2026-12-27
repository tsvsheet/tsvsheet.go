package cli

import (
	"context"

	"github.com/tsvsheet/tsvsheet.api/api"
	"github.com/tsvsheet/tsvsheet.api/server"
	"github.com/tsvsheet/tsvsheet.api/store"
	"github.com/urfave/cli/v3"
)

// The `serve api` flag names.
const (
	flagRoot      = "root"
	flagAddr      = "addr"
	flagNoCompute = "no-compute"
)

// defaultAPIAddress is where `serve api` listens: loopback, because the server
// carries no TLS and no authentication of its own.
const defaultAPIAddress = "127.0.0.1:8787"

// apiCommand builds the `serve api` command: the sheet API over a directory of
// documents.
//
// It composes rather than reimplements: the handler, the confined store, the loopback
// rule and the wire contract all come from github.com/tsvsheet/tsvsheet.api. What lives
// here is the composition — which directory, which address, which limits.
func apiCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:  cmdServeAPI,
		Usage: "Serve the document API for a directory of spreadsheets.",
		Description: `Serve the documents under --root over HTTP: read a sheet, edit it by sending
an edits batch (a TSV stream of semantic operations), watch it change, and read
its computed values in the media types the language's IMPORT* functions request
— so a served sheet can be imported by another sheet.

Every path is confined to the root, every mutation is conditioned on the
revision it expects, and the address must be loopback: this server carries no
TLS and no authentication of its own, so a wider exposure is refused rather
than served insecurely. A request must also name this computer in its Host
header, so a web page cannot reach the documents under a name of its own.

Examples:
  tsv serve api --root ./sheets
  tsv serve api --root ./sheets --addr 127.0.0.1:9000 --no-compute`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    flagRoot,
				Sources: cli.EnvVars("TSV_ROOT"),
				// Deliberately no directory default: a missing --root is a
				// usage mistake (help, exit 2), never an implicit cwd.
				Value: "",
				Usage: "directory of .tsvt documents to serve",
			},
			&cli.StringFlag{
				Name:    flagAddr,
				Sources: cli.EnvVars("TSV_ADDR"),
				Usage:   "loopback address to bind",
				Value:   defaultAPIAddress,
			},
			&cli.BoolFlag{
				Name:    flagNoCompute,
				Sources: cli.EnvVars("TSV_NO_COMPUTE"),
				Usage:   "serve the document plane only: no computed reads, no computed events",
			},
		},
		Action: atMost(0, func(ctx context.Context, c *cli.Command) error { return serveAPI(ctx, env, c) }),
	}
}

// serveAPI serves the documents of the flags. A missing --root is a usage mistake, and
// not the error of a required flag, which would exit with the code of a runtime failure.
func serveAPI(ctx context.Context, env Env, c *cli.Command) error {
	if c.String(flagRoot) == "" {
		return missingArgument(c)
	}
	address := server.Address(c.String(flagAddr))
	if err := server.RequireLoopback(address); err != nil {
		return err
	}
	limits := maxCellsLimits(c)
	documents, err := store.Open(store.RootDir(c.String(flagRoot)), limits)
	if err != nil {
		return err
	}
	logger := env.logger(c)
	handler := api.NewHandler(api.Config{
		Port:           documents,
		Logger:         logger,
		Limits:         limits,
		ComputeEnabled: api.ComputePlane(!c.Bool(flagNoCompute)),
		Clock:          api.Clock(env.Now),
	})
	return env.serve(ctx, logger, surface{
		handler: handler, address: address, metrics: "tsv_serve_api", title: "serving the document api",
	})
}
