package tui

import (
	"strings"
	"unicode"

	"github.com/tsvsheet/go-tsvsheet"
)

// printable returns text that a terminal shows and does not act on.
//
// The text of a sheet can come from anyone. A terminal obeys the control sequences in the
// text that it prints: they clear the screen, set the title, or write the clipboard. A line
// break would also split a row of the grid.
//
// Contract:
//   - P1: each control character becomes one visible character: its control picture, such as
//     ␛ for the escape character, or � when it has none.
//   - P2: each character that sets the direction of text becomes �. It could make a cell
//     show other text than it holds.
//   - P3: any other text stays as it is.
func printable(s displayText) displayText {
	return displayText(strings.Map(func(r rune) rune { return character(r).shown() }, string(s)))
}

// The control pictures: one block that starts at the picture of NUL, and the one of DEL.
const (
	controlPictures = '\u2400'
	deletePicture   = '\u2421'
	deleteCharacter = '\u007f'
)

// character is one character of the text of a sheet.
type character rune

// shown is the character that a terminal shows for c.
func (c character) shown() rune {
	switch r := rune(c); {
	case r < ' ':
		return controlPictures + r
	case r == deleteCharacter:
		return deletePicture
	case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
		return unicode.ReplacementChar
	default:
		return r
	}
}

// printableGrid returns the grid with each cell printable.
func printableGrid(grid tsvsheet.Grid) tsvsheet.Grid {
	out := make(tsvsheet.Grid, len(grid))
	for r, row := range grid {
		out[r] = make([]string, len(row))
		for c, text := range row {
			out[r][c] = string(printable(displayText(text)))
		}
	}
	return out
}
