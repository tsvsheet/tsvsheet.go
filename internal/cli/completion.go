package cli

import (
	"context"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// shellName is a shell the completion command can emit a script for. It is the
// positional argument to `tsv completion <shell>`.
type shellName string

// The shells for which tsv emits a completion script, in help/message
// order. Each maps to a subcommand of urfave/cli's built-in (renamed) shell
// completion command, whose per-shell script templates are reused verbatim.
const (
	shellBash shellName = "bash"
	shellZsh  shellName = "zsh"
	shellFish shellName = "fish"
)

// supportedShells returns the shells that the completion command accepts, in order.
func supportedShells() []string {
	return []string{string(shellBash), string(shellZsh), string(shellFish)}
}

// runCompletion writes the completion script for a shell with the templates of the
// library. EnableShellCompletion adds them to the root under builtinCompletionName.
func runCompletion(ctx context.Context, root *cli.Command, shell shellName) error {
	if !slices.Contains(supportedShells(), string(shell)) {
		return constants.ErrUnsupportedShell.With(
			nil, "shell", string(shell), "supported", strings.Join(supportedShells(), ", "),
		)
	}
	script := root.Command(builtinCompletionName).Command(string(shell))
	return script.Action(ctx, script)
}

// completionCommand builds the `completion` command: it prints the shell
// completion script for the requested shell so a user can source it.
func completionCommand() *cli.Command {
	return &cli.Command{
		Name:      cmdComplete,
		Usage:     "Print a shell completion script for bash, zsh, or fish.",
		ArgsUsage: "<shell>",
		Description: `Print the shell completion script for the named shell (bash, zsh, or fish)
to stdout. Source the output to enable completion of tsv's commands and
flags.

Examples:
  source <(tsv completion bash)                       # .bashrc
  source <(tsv completion zsh)                        # .zshrc
  tsv completion fish > ~/.config/fish/completions/tsv.fish`,
		Action: atMost(1, func(ctx context.Context, c *cli.Command) error {
			shell := shellName(c.Args().First())
			if shell == "" {
				return missingArgument(c)
			}
			return runCompletion(ctx, c.Root(), shell)
		}),
	}
}
