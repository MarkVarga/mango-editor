package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// overlayBox draws box (already sized by the caller) over lines, each exactly
// w cells: below cursorRow, or above it when there is no room, and never
// above minRow (the tab bar; a box too tall for the room above is pinned
// there). Its left edge is cursorCol, moved left to fit. A box wider than w
// is cut off, so no output line is ever wider than w cells.
func overlayBox(lines, box []string, w, minRow, cursorRow, cursorCol int) []string {
	return overlayBoxPos(lines, box, w, minRow, cursorRow, cursorCol, false)
}

// overlayBoxAbove is like overlayBox but prefers placing the box above
// cursorRow (falling back to below when there is no room above).
func overlayBoxAbove(lines, box []string, w, minRow, cursorRow, cursorCol int) []string {
	return overlayBoxPos(lines, box, w, minRow, cursorRow, cursorCol, true)
}

func overlayBoxPos(lines, box []string, w, minRow, cursorRow, cursorCol int, preferAbove bool) []string {
	if len(box) == 0 || w <= 0 {
		return lines
	}
	bw := 0
	for _, b := range box {
		bw = max(bw, ansi.StringWidth(b))
	}
	var at int
	if preferAbove {
		at = cursorRow - len(box)
		if at < minRow {
			at = cursorRow + 1
			if at+len(box) > len(lines) {
				at = minRow
			}
		}
	} else {
		at = cursorRow + 1
		if at+len(box) > len(lines) {
			at = max(minRow, cursorRow-len(box))
		}
	}
	col := max(0, min(cursorCol, w-bw))
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := at + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", col-ansi.StringWidth(left)) // a wide rune cut in half
		right := ansi.TruncateLeft(out[r], col+bw, "")
		// ansi.Truncate first: a text row wider than w must be cut by cells,
		// not by bytes (padRight's cut would split the box's escape codes)
		out[r] = padRight(ansi.Truncate(left+b+right, w, ""), w)
	}
	return out
}
