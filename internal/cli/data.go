package cli

import (
	"context"
	"net/url"

	"github.com/tsvsheet/tsvsheet.api/server"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/dataserve"
	"github.com/tsvsheet/tsvsheet.go/internal/importer"
)

// The data-base flag, registered on every command that computes. It names where
// a sheet's relative IMPORT* references resolve — so the sheet itself carries no
// scheme, host, or port and stays portable across machines.
const (
	flagData = "data"

	usageData = "Data base for relative IMPORT* references: a URL naming an existing " +
		"data server, or a directory to publish for this run (bound to loopback, stopped on exit)"
)

// dataSpec is the raw --data value before it is classified: either a URL naming
// an existing data server, or a directory to publish for this run.
type dataSpec string

// dataCloser releases a data server started for the duration of a command. It is
// a no-op when --data named an existing server, or was not given at all, so every
// caller can defer it unconditionally.
type dataCloser func() error

// noCloseData is the release for a run that started no server.
func noCloseData() error { return nil }

// dataFlags returns the --data flag, appended beside importFlags() on every
// command that computes a sheet.
func dataFlags() []cli.Flag {
	return []cli.Flag{&cli.StringFlag{
		Name:    flagData,
		Sources: cli.EnvVars("TSV_DATA"),
		Value:   "", // empty means no data base; a scheme-carrying value names a server
		Usage:   usageData,
	}}
}

// resolveData builds the data base from --data. A value carrying a scheme names
// an existing server and is validated by the same transport policy every import
// obeys — https anywhere, plain http only to loopback, with no exemption for
// being named on the command line — and a bad one fails here at startup, never
// as a deferred #IMPORT! at compute time. Anything else is a directory: a server
// is started on loopback for this run, and the returned closer stops it.
func (e Env) resolveData(ctx context.Context, c *cli.Command) (importer.DataBase, dataCloser, error) {
	spec := dataSpec(c.String(flagData))
	if spec == "" {
		return importer.DataBase{}, noCloseData, nil
	}
	if !spec.hasScheme() {
		return e.publish(ctx, dataserve.Root(spec))
	}
	base, err := importer.NewDataBase(importer.BaseURL(spec))
	return base, noCloseData, err
}

// hasScheme reports whether raw is an absolute URL, which is what distinguishes
// "use this server" from "publish this directory". A single-letter scheme is
// treated as a path so a Windows drive ("C:\data") stays a directory.
func (d dataSpec) hasScheme() bool {
	parsed, err := url.Parse(string(d))
	return err == nil && len(parsed.Scheme) > 1
}

// scopedAddress is where --data publishes a directory: this computer only, on a port that
// the system chooses.
const scopedAddress = "127.0.0.1:0"

// publish serves a directory for the life of one command. It returns the data base of the
// server, and the closer that stops it.
func (e Env) publish(ctx context.Context, dir dataserve.Root) (importer.DataBase, dataCloser, error) {
	handler, err := dataserve.Handler(dir)
	if err != nil {
		return importer.DataBase{}, noCloseData, err
	}
	listener, err := e.Listen("tcp", scopedAddress)
	if err != nil {
		return importer.DataBase{}, noCloseData, constants.ErrListen.With(err, flagAddr, scopedAddress)
	}
	serving, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(serving, listener, server.LoopbackOnly(handler)) }()
	closeData := func() error {
		stop()
		return <-stopped
	}
	return importer.LoopbackBase(importer.HostPort(listener.Addr().String())), closeData, nil
}

// dataCommand builds the `data` command: the same server --data starts, run in
// the foreground until interrupted.
func dataCommand(env Env) *cli.Command {
	return &cli.Command{
		Name:      cmdData,
		Usage:     "Serve a directory of tabular data for relative import references.",
		ArgsUsage: "<dir>",
		Description: `Publish a directory of .tsv and .csv files over HTTP so sheets computed
elsewhere resolve their relative IMPORT* references against it — pass the
printed base URL as another command's --data.

Only .tsv and .csv are served: read-only, GET only, confined to the directory,
with no listing. It binds 127.0.0.1 by default, and while it runs the directory
is readable by every process on this machine; do not bind a non-loopback --host
on an untrusted network.

For a single command prefer the flag — ` + "`tsv render --data ./data sheet.tsvt`" + ` —
which starts this same server and stops it on exit.

Examples:
  tsv data ./data
  tsv data --port 8137 ./data`,
		Flags: []cli.Flag{
			hostFlag(),
			&cli.IntFlag{
				Name:    flagPort,
				Aliases: []string{"p"},
				Sources: cli.EnvVars("PORT"),
				Value:   0, // the documented default: 0 asks the kernel for a free port
				Usage:   "Port to listen on (0 asks the kernel for a free one)",
			},
		},
		Action: atMost(1, func(ctx context.Context, c *cli.Command) error {
			root := dataserve.Root(c.Args().First())
			if root == "" {
				return missingArgument(c)
			}
			return serveData(ctx, env, bindingOf(c, env.logger(c)), root)
		}),
	}
}

// serveData publishes a directory over HTTP until ctx is cancelled (Ctrl-C). The
// directory is required: a default would publish whatever happened to be in the working
// directory.
func serveData(ctx context.Context, env Env, at binding, root dataserve.Root) error {
	handler, err := dataserve.Handler(root)
	if err != nil {
		return err
	}
	at.warnExposed(ctx)
	return env.serve(ctx, at.logger, surface{
		handler: handler, address: at.address, metrics: "tsv_data", title: "serving data",
	})
}
