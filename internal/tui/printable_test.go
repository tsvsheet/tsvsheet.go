package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/tsvsheet/go-tsvsheet"
)

func TestPrintable(t *testing.T) {
	t.Parallel()

	for in, want := range map[displayText]displayText{
		"\x1b]0;owned\a": "␛]0;owned␇",    // P1: set the title
		"a\nb\r\t\x00":   "a␊b␍␉␀",        // P1: move the cursor
		"\x7f\u009b2J":   "␡\uFFFD2J",     // P1: delete, and the 8-bit start of a sequence
		"\u202egpj.exe":  "\uFFFDgpj.exe", // P2: right to left
		"漢字 é 👩‍🚀 ␛":     "漢字 é 👩‍🚀 ␛",    // P3
	} {
		assert.Equal(t, want, printable(in))
	}
}

func TestPrintableGrid_KeepsTheShape(t *testing.T) {
	t.Parallel()

	in := tsvsheet.Grid{{"a\x1b", "b"}, {}}
	assert.Equal(t, tsvsheet.Grid{{"a␛", "b"}, {}}, printableGrid(in))
	assert.Equal(t, "a\x1b", in[0][0], "the computed grid stays as it was")
}

// hostile is a sheet whose text would act on a terminal: in a cell, in the source line of
// the cursor, and as a computed value.
const hostile = "x\x1b[2J\t=\"a\"&\"\x1b]52;c;eA==\a\"\n漢漢漢漢漢漢漢漢\tb\n"

// TestView_NoTextOfASheetReachesTheTerminalRaw proves that the editor prints the text of a
// sheet as text, in each place that shows it.
func TestView_NoTextOfASheetReachesTheTerminalRaw(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, hostile)
	views := map[string]string{"cell": m.View(), "source": typed(t, m, "right").View()}
	views["edit"] = typed(t, m, "right", "enter").View()
	m.status = "refused \x1b[2J"
	views["status"] = m.View()
	for name, view := range views {
		text := stripANSI(view) // the colors of the editor itself
		assert.NotContains(t, text, "\x1b", name)
		assert.NotContains(t, text, "\a", name)
	}
	assert.Contains(t, views["source"], "␛]52;c;")
}

// TestView_AWideValueStaysOnItsLine proves that a value wider than its cell is cut by its
// display width. A cut by its characters let the terminal wrap the row.
func TestView_AWideValueStaysOnItsLine(t *testing.T) {
	t.Parallel()

	m, _ := modelOf(t, hostile)
	lines := strings.Split(m.grid(), "\n")
	assert.Len(t, lines, 3, "the column header and 2 rows")
	for _, line := range lines {
		assert.Equal(t, 3*cellWidth+2*columnGap, lipgloss.Width(line))
	}
}
