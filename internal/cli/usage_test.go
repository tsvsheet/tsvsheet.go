package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// TestMissingArgument_ShowsHelpInsteadOfLoggingAnError pins the contract for
// every command with a required positional: omitting it prints that command's
// own help — which names the argument and shows a worked example — and exits
// non-zero. A log line would tell the reader only that something is missing,
// which they already know, and would put a usage mistake into the log stream
// that real failures share.
func TestMissingArgument_ShowsHelpInsteadOfLoggingAnError(t *testing.T) {
	// serve's sheet editor is a subcommand, so its missing positional is
	// reported one level down — the same way, with the same help.
	for _, cmd := range [][]string{{cmdData}, {cmdExplain}, {cmdComplete}, {cmdTUI}, {cmdServe, cmdServeSheet}} {
		t.Run(strings.Join(cmd, " "), func(t *testing.T) {
			out, help, err := run(t, "", cmd...)
			require.ErrorIs(t, err, constants.ErrUsage, "a usage mistake, not a runtime failure")
			assert.Empty(t, out, "the output can be a pipe, so it stays empty")
			assert.Contains(t, help, "USAGE:", "the command's own help is printed")
			assert.Contains(t, help, cmd[len(cmd)-1], "and it is the help for THIS command")
			assert.Equal(t, exitSyntaxError, exitCode(err), "exits non-zero")
		})
	}
}

// TestEval_MissingExpressionShowsHelpEvenFromStdin covers the deep case: eval's
// expression may arrive on stdin, so it is not known to be absent until stdin
// has been read — the answer is still the help.
func TestEval_MissingExpressionShowsHelpEvenFromStdin(t *testing.T) {
	_, help, err := run(t, "   \n", cmdEval)
	require.ErrorIs(t, err, constants.ErrUsage)
	assert.Contains(t, help, "USAGE:")
}
