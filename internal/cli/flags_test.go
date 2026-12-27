package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/tsvsheet/tsvsheet.go/internal/constants"
)

// TestAtMost_EachCommandRefusesAnExtraArgument proves that no command ignores an
// argument. The program computed the first of two sheets and said nothing before.
func TestAtMost_EachCommandRefusesAnExtraArgument(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{cmdRender, "a"},
		{cmdParse, "a"},
		{cmdFromJSON, "a"},
		{cmdExplain, "A1", "a"},
		{cmdEval, "1"},
		{cmdApply, "a", "b"},
		{cmdServe, cmdServeSheet, "a"},
		{cmdServe, cmdServeAPI},
		{cmdData, "a"},
		{cmdTUI, "a"},
		{cmdComplete, "bash"},
		{cmdMan},
	} {
		_, err := runCLI(t, append(args, "surplus")...)
		require.ErrorIs(t, err, constants.ErrTooManyArguments, args)
		assert.Contains(t, err.Error(), "surplus")
	}
}

func TestPositional_SheetsFallBackToStdin(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []sourcePath{""}, positional{}.sheets())
	assert.Equal(t, []sourcePath{"a", "b"}, positional{"a", "b"}.sheets())
}

// TestArgsUsageSheet_EverySheetCommandDeclaresTheSameForm pins why the
// positional form is a shared constant: help output is a contract with the
// reader, and three commands spelling the same argument three ways is a
// documentation bug that no compiler catches.
func TestArgsUsageSheet_EverySheetCommandDeclaresTheSameForm(t *testing.T) {
	t.Parallel()

	root := Command(processEnv())
	// serve's sheet editor is a subcommand now, so the form it declares lives
	// one level down; tui still takes the sheet directly.
	for _, cmd := range []*cli.Command{root.Command(cmdServe).Command(cmdServeSheet), root.Command(cmdTUI)} {
		require.NotNil(t, cmd)
		assert.Equal(t, argsUsageSheet, cmd.ArgsUsage, cmd.Name)
	}
}
