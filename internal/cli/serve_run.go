package cli

import (
	"context"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/tsvsheet/go-tsvsheet"
	"github.com/tsvsheet/tsvsheet.api/server"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
	"github.com/tsvsheet/tsvsheet.go/internal/refresh"
	"github.com/tsvsheet/tsvsheet.go/internal/serve"
	"github.com/tsvsheet/tsvsheet.go/internal/session"
)

// The flags that name where a server listens.
const (
	flagHost = "host"
	flagPort = "port"
)

// hostFlag returns the flag that names the address of a server.
func hostFlag() cli.Flag {
	return &cli.StringFlag{
		Name:    flagHost,
		Sources: cli.EnvVars("HOST"),
		Value:   defaultServeHost,
		Usage:   "Host address to bind",
	}
}

// binding is where a server listens, and the logger that reports it.
type binding struct {
	logger  *slog.Logger
	address server.Address
}

// bindingOf returns the binding of the parsed --host and --port.
func bindingOf(c *cli.Command, logger *slog.Logger) binding {
	address := net.JoinHostPort(c.String(flagHost), strconv.Itoa(c.Int(flagPort)))
	return binding{logger: logger, address: server.Address(address)}
}

// isLoopback reports whether only this computer can reach the binding.
func (b binding) isLoopback() bool { return server.RequireLoopback(b.address) == nil }

// warnExposed warns that a binding that other computers can reach exposes the directory.
func (b binding) warnExposed(ctx context.Context) {
	if !b.isLoopback() {
		b.logger.WarnContext(ctx, exposedWarning, "addr", string(b.address))
	}
}

const exposedWarning = "serving on a non-loopback address exposes the directory to the network"

// serveSheet loads the spreadsheet into a session, hosts it over HTTP, and serves
// until ctx is cancelled (Ctrl-C).
//
// It refuses imports on an address that other computers can reach: a server must not
// fetch on behalf of its clients (ADR 0006 §8).
func serveSheet(ctx context.Context, env Env, at binding, cfg editorConfig) error {
	if cfg.compute.fetcher != nil && !at.isLoopback() {
		return constants.ErrImportServeExposed.With(nil, "addr", string(at.address))
	}
	at.warnExposed(ctx)
	editor, err := loadServer(cfg)
	if err != nil {
		return err
	}
	return env.serve(ctx, at.logger, surface{
		handler: editor.Handler(), address: at.address, metrics: "tsv_serve_sheet", title: "serving spreadsheet",
	})
}

// defaultRefresh is the auto-refresh interval applied when a sheet has volatile
// functions and no interval was named on the command line.
const defaultRefresh = time.Second

// loadServer reads the spreadsheet file into a session and builds the HTTP
// server with a saver and the effective auto-refresh cadence.
func loadServer(cfg editorConfig) (serve.Server, error) {
	sess, persist, err := loadEditable(cfg)
	if err != nil {
		return serve.Server{}, err
	}
	next, err := buildRefresh(cfg.refresh, sess)
	if err != nil {
		return serve.Server{}, err
	}
	return serve.NewServer(sess, persist, next), nil
}

// buildRefresh is the auto-refresh cadence shared by serve and the TUI: an
// explicit --refresh-interval (a duration or an isnow pattern, or 0 to disable)
// overrides everything when given; otherwise the sheet's own volatile(…)
// cadences are unioned to the soonest next instant, with a 1s default for any
// volatile() carrying no schedule of its own, else off. A malformed pattern is
// an error.
func buildRefresh(spec refresh.Spec, sess *session.Session) (refresh.Next, error) {
	if spec != "" {
		next, err := refresh.Parse(spec)
		if err != nil {
			return nil, tsvsheet.ErrInvalidValue.With(err, flagRefreshInterval, string(spec))
		}
		return next, nil
	}
	return refresh.Union(scheduleSpecs(sess.VolatileSchedules()), refresh.Every(defaultRefresh))
}

// scheduleSpecs adapts a session's volatile-cadence strings to refresh specs.
func scheduleSpecs(schedules []string) []refresh.Spec {
	specs := make([]refresh.Spec, len(schedules))
	for i, s := range schedules {
		specs[i] = refresh.Spec(s)
	}
	return specs
}
