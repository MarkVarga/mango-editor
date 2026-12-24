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
	return overlayBoxInPane(lines, box, w, 0, minRow, w, len(lines)-minRow, cursorRow-minRow, cursorCol, preferAbove)
}

// overlayBoxInPane draws box (sized by the caller for paneW) over lines (each
// totalW cells wide), anchored to pane-local (cursorRow, cursorCol) within the
// active pane rectangle [paneX, paneX+paneW) x [paneY, paneY+paneH).
func overlayBoxInPane(lines, box []string, totalW, paneX, paneY, paneW, paneH, cursorRow, cursorCol int, preferAbove bool) []string {
	if len(box) == 0 || totalW <= 0 || paneW <= 0 || paneH <= 0 {
		return lines
	}
	bw := 0
	for _, b := range box {
		bw = max(bw, ansi.StringWidth(b))
	}
	drawW := min(bw, paneW)
	minRow := max(0, paneY)
	maxRow := min(len(lines), paneY+paneH)
	if minRow >= maxRow {
		return lines
	}
	absRow := paneY + cursorRow
	var at int
	if preferAbove {
		at = absRow - len(box)
		if at < minRow {
			at = absRow + 1
			if at+len(box) > maxRow {
				at = minRow
			}
		}
	} else {
		at = absRow + 1
		if at+len(box) > maxRow {
			at = max(minRow, absRow-len(box))
		}
	}
	col := paneX + max(0, min(cursorCol, paneW-drawW))
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := at + i
		if r < minRow || r >= maxRow {
			continue
		}
		if ansi.StringWidth(b) > drawW {
			b = ansi.Truncate(b, drawW, "")
			if w2 := ansi.StringWidth(b); w2 < drawW {
				b += strings.Repeat(" ", drawW-w2)
			}
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", max(0, col-ansi.StringWidth(left))) // a wide rune cut in half
		right := ansi.TruncateLeft(out[r], col+drawW, "")
		// ansi.Truncate first: a text row wider than totalW must be cut by cells,
		// not by bytes (padRight's cut would split the box's escape codes)
		out[r] = padRight(ansi.Truncate(left+b+right, totalW, ""), totalW)
	}
	return out
}
