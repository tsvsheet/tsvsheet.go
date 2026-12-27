// Command tsv computes a .tsvt spreadsheet — a TAB-separated grid of
// literal and =formula cells — and edits it in the browser or terminal. The
// command tree lives in internal/cli.
package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tsvsheet/tsvsheet.go/internal/cli"
)

// version is the application version, set via ldflags: -X main.version=1.0.0.
var version = "dev"

// main runs the program until it ends or gets a signal. The first signal stops the
// command. It also gives the signals their default action back, so that a second signal
// ends a command that does not stop.
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, cancel)
	os.Exit(int(cli.Main(ctx, cli.Env{
		In:       os.Stdin,
		Out:      os.Stdout,
		Err:      os.Stderr,
		Now:      time.Now,
		Listen:   net.Listen,
		Terminal: cli.RunTerminal,
		Version:  version,
	}, os.Args)))
}
