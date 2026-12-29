package mentor

import (
	"strings"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

const reanchorSearchRadius = 40

// ApplyChanges updates 1-based LiveLine and LiveEndLine on marks belonging to
// one file based on sequential incremental buffer edits.
func ApplyChanges(marks []*ResolvedMark, changes []buffer.Change) bool {
	if len(marks) == 0 || len(changes) == 0 {
		return false
	}
	changed := false
	for _, ch := range changes {
		oldSpan := ch.EndLine - ch.StartLine
		newSpan := strings.Count(ch.Text, "\n")
		delta := newSpan - oldSpan
		if delta == 0 {
			continue
		}
		for _, mk := range marks {
			s0 := mk.LiveLine - 1
			e0 := mk.LiveEndLine - 1
			origS, origE := s0, e0

			switch {
			case ch.EndLine < s0:
				// Edit strictly above the mark.
				s0 += delta
				e0 += delta
			case ch.StartLine == s0 && ch.EndLine == s0 && ch.StartUTF16 == 0 && delta > 0:
				// Pure newline insertion at column 0 of the mark's start line shifts it down.
				s0 += delta
				e0 += delta
			case ch.StartLine <= e0:
				// Edit overlaps or starts inside [s0, e0].
				if ch.StartLine < s0 {
					if ch.EndLine < s0 {
						s0 += delta
					} else {
						s0 = ch.StartLine
					}
				}
				if ch.EndLine <= e0 {
					e0 += delta
				} else {
					e0 = ch.StartLine + newSpan
				}
				if e0 < s0 {
					e0 = s0
				}
			}

			if s0 < 0 {
				s0 = 0
			}
			if e0 < s0 {
				e0 = s0
			}
			if s0 != origS || e0 != origE {
				mk.LiveLine = s0 + 1
				mk.LiveEndLine = e0 + 1
				changed = true
			}
		}
	}
	return changed
}

// ReanchorMarks aligns marks for one file against its current text lines using
// each mark's AnchorText when the file was modified externally or reloaded.
func ReanchorMarks(marks []*ResolvedMark, lines []string) bool {
	if len(marks) == 0 || len(lines) == 0 {
		return false
	}
	changed := false
	maxLine := len(lines)
	for _, mk := range marks {
		origL, origE := mk.LiveLine, mk.LiveEndLine
		span := max(0, mk.LiveEndLine-mk.LiveLine)
		curIdx := max(0, min(mk.LiveLine-1, maxLine-1))

		anchor := strings.TrimSpace(mk.AnchorText)
		if anchor != "" && !strings.Contains(lines[curIdx], anchor) {
			if found, ok := findNearestAnchor(lines, curIdx, anchor, reanchorSearchRadius); ok {
				curIdx = found
			}
		}

		newLine := curIdx + 1
		newEnd := min(maxLine, newLine+span)
		if newLine != origL || newEnd != origE {
			mk.LiveLine = newLine
			mk.LiveEndLine = newEnd
			changed = true
		}
	}
	return changed
}

func findNearestAnchor(lines []string, center int, anchor string, radius int) (int, bool) {
	// Pass 1: exact substring match scanning outward from center.
	for d := 1; d <= radius; d++ {
		if idx := center - d; idx >= 0 && strings.Contains(lines[idx], anchor) {
			return idx, true
		}
		if idx := center + d; idx < len(lines) && strings.Contains(lines[idx], anchor) {
			return idx, true
		}
	}
	// Pass 2: whitespace-normalized match scanning outward from center.
	normAnchor := collapseSpaces(anchor)
	if normAnchor == "" {
		return 0, false
	}
	for d := 0; d <= radius; d++ {
		if d == 0 {
			if strings.Contains(collapseSpaces(lines[center]), normAnchor) {
				return center, true
			}
			continue
		}
		if idx := center - d; idx >= 0 && strings.Contains(collapseSpaces(lines[idx]), normAnchor) {
			return idx, true
		}
		if idx := center + d; idx < len(lines) && strings.Contains(collapseSpaces(lines[idx]), normAnchor) {
			return idx, true
		}
	}
	return 0, false
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
