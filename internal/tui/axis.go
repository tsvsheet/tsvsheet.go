package tui

import "slices"

// The part of the terminal that is not grid.
const (
	// chromeLines is the lines around the grid: the title, the formula bar, the column
	// header, the status bar and its top margin, and the trailing newline.
	chromeLines = 6
	// columnGap is the space between two columns.
	columnGap = 1
)

// extent is a size along one direction of the terminal or of the grid.
type extent int

// scrollOffset is how many visible positions are scrolled off the start of an axis.
type scrollOffset int

// direction is a step of the cursor.
type direction int

const (
	back    direction = -1
	forward direction = 1
)

// axis is the rows or the columns of the grid as the terminal shows them.
type axis struct {
	// visible is the 0-based positions that are not hidden, in order.
	visible []int
	// fit is how many positions the terminal shows at a time.
	fit int
}

// rows is the axis of the rows.
func (m Model) rows() axis {
	visible := visible(extent(m.height()), m.hiddenRow)
	return axis{visible: visible, fit: fitting(extent(m.viewHeight), chromeLines, 1, extent(len(visible)))}
}

// cols is the axis of the columns, beside the row numbers.
func (m Model) cols() axis {
	visible := visible(extent(m.width()), m.hiddenCol)
	return axis{
		visible: visible,
		fit:     fitting(extent(m.viewWidth), cellWidth, cellWidth+columnGap, extent(len(visible))),
	}
}

// visible lists the positions below count that are not hidden, in order.
func visible(count extent, isHidden func(int) bool) []int {
	shown := make([]int, 0, count)
	for at := range int(count) {
		if !isHidden(at) {
			shown = append(shown, at)
		}
	}
	return shown
}

// fitting is how many cells of a size fit in the terminal and 1 at least, or all of them before the first
// resize, when the size of the terminal is not known.
func fitting(terminal, chrome, size, all extent) int {
	if terminal <= 0 {
		return int(all)
	}
	return max(int((terminal-chrome)/size), 1)
}

// settled puts the cursor on a cell that the grid shows, and scrolls to it. It is the only
// place where top and left change.
func (m Model) settled() Model {
	rows, cols := m.rows(), m.cols()
	m.row, m.col = rows.nearest(cursorPos(m.row)), cols.nearest(cursorPos(m.col))
	m.top = rows.scrolled(m.top, cursorPos(m.row))
	m.left = cols.scrolled(m.left, cursorPos(m.col))
	return m
}

// window is the positions that the terminal shows from a scroll offset.
func (a axis) window(first scrollOffset) []int {
	return a.visible[first:min(int(first)+a.fit, len(a.visible))]
}

// nearest is the visible position for a cursor: the next one from it, or else the last one.
// When nothing is visible, it is the first position.
func (a axis) nearest(cursor cursorPos) int {
	if len(a.visible) == 0 {
		return 0
	}
	at, _ := slices.BinarySearch(a.visible, int(cursor))
	return a.visible[min(at, len(a.visible)-1)]
}

// stepped is the visible position one step from the cursor, or the cursor at an edge.
func (a axis) stepped(cursor cursorPos, step direction) int {
	next := slices.Index(a.visible, int(cursor)) + int(step)
	if next < 0 || next >= len(a.visible) {
		return int(cursor)
	}
	return a.visible[next]
}

// scrolled is the offset nearest to first that shows the cursor and leaves no empty space
// after the last position.
func (a axis) scrolled(first scrollOffset, cursor cursorPos) scrollOffset {
	at := slices.Index(a.visible, int(cursor))
	shown := min(max(int(first), at-a.fit+1), at)
	return scrollOffset(max(min(shown, len(a.visible)-a.fit), 0))
}
