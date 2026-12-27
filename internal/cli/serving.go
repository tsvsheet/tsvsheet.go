package cli

import (
	"context"
	"log/slog"
	"net"
	"net/http"

	"github.com/tsvsheet/tsvsheet.api/observe"
	"github.com/tsvsheet/tsvsheet.api/server"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// surface is one thing that the program serves over HTTP.
type surface struct {
	handler http.Handler
	address server.Address
	metrics observe.MetricsPrefix
	title   string
}

// serve answers the requests of a surface until ctx ends.
//
// Contract:
//   - S1: the log names the address that a client can use. For the port 0 that is the port
//     that the system chose.
//   - S2: a surface with a loopback address refuses a request whose Host header does not
//     name this computer. A web page that points its own name at this computer would else
//     read and change the sheet.
//   - S3: each request is one log record and one metric observation.
//   - S4: when ctx ends, serve lets the open requests finish, and returns nil.
func (e Env) serve(ctx context.Context, logger *slog.Logger, s surface) error {
	listener, err := e.Listen("tcp", string(s.address))
	if err != nil {
		return constants.ErrListen.With(err, "addr", string(s.address))
	}
	logger.InfoContext(ctx, s.title, "url", reachableURL(s.address, listener.Addr()))
	metrics := observe.NewExpvarMetrics(s.metrics)
	return server.Serve(ctx, listener, observe.Handler(s.guarded(), logger, metrics))
}

// guarded returns the handler of S2.
func (s surface) guarded() http.Handler {
	if server.RequireLoopback(s.address) != nil {
		return s.handler
	}
	return server.LoopbackOnly(s.handler)
}

// reachableURL returns the host of the configured address with the port that is bound.
func reachableURL(configured server.Address, bound net.Addr) string {
	host, _, _ := net.SplitHostPort(string(configured))
	_, port, _ := net.SplitHostPort(bound.String())
	return "http://" + net.JoinHostPort(host, port) + "/"
}
