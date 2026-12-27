package cli

import (
	"context"
	"io"
	"net"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gomatic/go-app/input"
)

// Clock returns the current instant.
type Clock func() time.Time

// Listen opens a listener on an address, as net.Listen does.
type Listen func(network, address string) (net.Listener, error)

// Terminal runs a model on a terminal until the user leaves it or ctx ends.
type Terminal func(ctx context.Context, model tea.Model, in io.Reader, out io.Writer) error

// Env is what the program takes from its process: its streams, its clock, its listener,
// its terminal and its version.
type Env struct {
	In       io.Reader
	Out      io.Writer
	Err      io.Writer
	Now      Clock
	Listen   Listen
	Terminal Terminal
	Version  string
}

// RunTerminal is the Terminal of a real process.
func RunTerminal(ctx context.Context, model tea.Model, in io.Reader, out io.Writer) error {
	program := tea.NewProgram(
		model,
		tea.WithContext(ctx),
		tea.WithoutSignalHandler(),
		tea.WithInput(in),
		tea.WithOutput(out),
	)
	_, err := program.Run()
	return err
}

// Streams are the input, the output and the diagnostics of one command.
type Streams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// streams returns the streams of a command. A read of a pipe or a terminal ends with
// ctx, so that a signal stops a command that waits for input.
func (e Env) streams(ctx context.Context) Streams {
	return Streams{In: interruptible(ctx, e.In), Out: e.Out, Err: e.Err}
}

// interruptible returns a reader of in that ends with ctx. It returns a regular file as
// it is: a read of it does not wait, and its size lets the census run before the read.
func interruptible(ctx context.Context, in io.Reader) io.Reader {
	if file, ok := in.(statReaderAt); ok && isRegular(file) {
		return in
	}
	return input.New(ctx, in)
}

// isRegular reports whether a file is a regular file.
func isRegular(file statReaderAt) bool {
	info, err := file.Stat()
	return err == nil && info.Mode().IsRegular()
}

var (
	_ Terminal     = RunTerminal
	_ statReaderAt = (*os.File)(nil)
)
