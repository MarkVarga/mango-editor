package git

import (
	"context"
	"strings"
)

// LineChange describes the Git diff state of a 0-based line in the editor buffer.
type LineChange uint8

const (
	LineUnchanged LineChange = iota
	LineAdded
	LineModified
	LineDeleted
)

// LineHunk is one contiguous diff block between HEAD and the current buffer.
// OldStart/OldLines are 0-based in HEAD; NewStart/NewLines are 0-based in the buffer.
type LineHunk struct {
	OldStart int
	OldLines []string
	NewStart int
	NewLines []string
}

// AnchorLine returns the 0-based buffer line where h should be anchored.
func (h LineHunk) AnchorLine(curLineCount int) int {
	if curLineCount <= 0 {
		return 0
	}
	if h.NewStart >= curLineCount {
		return curLineCount - 1
	}
	if h.NewStart < 0 {
		return 0
	}
	return h.NewStart
}

// ContainsLine reports whether 0-based buffer line falls on hunk h.
func (h LineHunk) ContainsLine(line, curLineCount int) bool {
	if len(h.NewLines) > 0 {
		return line >= h.NewStart && line < h.NewStart+len(h.NewLines)
	}
	return line == h.AnchorLine(curLineCount)
}

// ComputeLineHunks computes ordered diff hunks comparing committed headLines
// against current buffer curLines.
func ComputeLineHunks(headLines, curLines []string) []LineHunk {
	if len(headLines) == 0 && len(curLines) == 0 {
		return nil
	}
	prefix := 0
	for prefix < len(headLines) && prefix < len(curLines) && headLines[prefix] == curLines[prefix] {
		prefix++
	}
	if prefix == len(headLines) && prefix == len(curLines) {
		return nil
	}
	headEnd := len(headLines)
	curEnd := len(curLines)
	for headEnd > prefix && curEnd > prefix && headLines[headEnd-1] == curLines[curEnd-1] {
		headEnd--
		curEnd--
	}

	a := headLines[prefix:headEnd]
	b := curLines[prefix:curEnd]

	ops := myersDiff(a, b)
	if ops == nil {
		return []LineHunk{{
			OldStart: prefix,
			OldLines: append([]string(nil), a...),
			NewStart: prefix,
			NewLines: append([]string(nil), b...),
		}}
	}

	var hunks []LineHunk
	oldIdx, newIdx := prefix, prefix
	for i := 0; i < len(ops); {
		if ops[i] == opEqual {
			oldIdx++
			newIdx++
			i++
			continue
		}
		hOldStart, hNewStart := oldIdx, newIdx
		var oldL, newL []string
		for i < len(ops) && ops[i] != opEqual {
			if ops[i] == opDelete {
				oldL = append(oldL, headLines[oldIdx])
				oldIdx++
			} else {
				newL = append(newL, curLines[newIdx])
				newIdx++
			}
			i++
		}
		hunks = append(hunks, LineHunk{
			OldStart: hOldStart,
			OldLines: oldL,
			NewStart: hNewStart,
			NewLines: newL,
		})
	}
	return hunks
}

// HeadFile returns the committed contents of relPath at HEAD.
// If the file is not tracked in HEAD (e.g. untracked, newly added, or empty repo),
// it returns ("", false, nil).
func HeadFile(ctx context.Context, repoRoot, relPath string) (string, bool, error) {
	if repoRoot == "" || relPath == "" {
		return "", false, nil
	}
	out, err := run(ctx, repoRoot, "show", "HEAD:"+relPath)
	if err != nil {
		return "", false, nil
	}
	return string(out), true, nil
}

// SplitLines normalizes CRLF to LF and splits text into lines matching how the
// editor buffer indexes lines.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	return strings.Split(text, "\n")
}

// maxMyersEditDistance bounds Myers diff work on huge/binary-like edits so
// gutter computation never stalls the UI.
const maxMyersEditDistance = 1500

// ComputeGutter computes per-line gutter diff markers comparing committed
// headLines against the current buffer curLines (0-based line indices).
func ComputeGutter(headLines, curLines []string) map[int]LineChange {
	if len(headLines) == 0 && len(curLines) == 0 {
		return nil
	}

	// Fast-path: strip identical prefix and suffix lines.
	prefix := 0
	for prefix < len(headLines) && prefix < len(curLines) && headLines[prefix] == curLines[prefix] {
		prefix++
	}
	if prefix == len(headLines) && prefix == len(curLines) {
		return nil
	}
	headEnd := len(headLines)
	curEnd := len(curLines)
	for headEnd > prefix && curEnd > prefix && headLines[headEnd-1] == curLines[curEnd-1] {
		headEnd--
		curEnd--
	}

	a := headLines[prefix:headEnd]
	b := curLines[prefix:curEnd]

	ops := myersDiff(a, b)
	if ops == nil {
		// Edit distance exceeded cap: mark the changed middle range as modified.
		out := make(map[int]LineChange, len(b))
		if len(b) == 0 {
			if len(curLines) > 0 {
				idx := min(prefix, len(curLines)-1)
				out[idx] = LineDeleted
			}
			return out
		}
		for i := prefix; i < curEnd; i++ {
			out[i] = LineModified
		}
		return out
	}

	out := make(map[int]LineChange)
	curIdx := prefix
	for i := 0; i < len(ops); {
		if ops[i] == opEqual {
			curIdx++
			i++
			continue
		}
		// Collect a contiguous non-equal hunk of deletes and inserts.
		delCount, insCount := 0, 0
		for i < len(ops) && ops[i] != opEqual {
			if ops[i] == opDelete {
				delCount++
			} else {
				insCount++
			}
			i++
		}
		switch {
		case delCount > 0 && insCount == 0:
			// Pure deletion: mark the line at curIdx (or previous line at EOF).
			if len(curLines) > 0 {
				mark := curIdx
				if mark >= len(curLines) {
					mark = len(curLines) - 1
				}
				if _, exists := out[mark]; !exists {
					out[mark] = LineDeleted
				}
			}
		case delCount == 0 && insCount > 0:
			for k := 0; k < insCount; k++ {
				out[curIdx+k] = LineAdded
			}
		default:
			mod := min(delCount, insCount)
			for k := 0; k < mod; k++ {
				out[curIdx+k] = LineModified
			}
			for k := mod; k < insCount; k++ {
				out[curIdx+k] = LineAdded
			}
		}
		curIdx += insCount
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type diffOp uint8

const (
	opEqual diffOp = iota
	opDelete
	opInsert
)

// myersDiff computes a minimal edit script from a to b using Myers' O((N+M)D)
// algorithm. Returns nil if the edit distance exceeds maxMyersEditDistance.
func myersDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 {
		ops := make([]diffOp, m)
		for i := range ops {
			ops[i] = opInsert
		}
		return ops
	}
	if m == 0 {
		ops := make([]diffOp, n)
		for i := range ops {
			ops[i] = opDelete
		}
		return ops
	}

	maxD := n + m
	if maxD > maxMyersEditDistance {
		maxD = maxMyersEditDistance
	}
	offset := maxD
	v := make([]int, 2*maxD+1)
	// Store only the active diagonal window [-d, +d] (2*d+1 ints) per step
	// instead of cloning the full 2*maxD+1 array on every iteration.
	trace := make([][]int, 0, min(maxD+1, 64))

	foundD := -1
	for d := 0; d <= maxD; d++ {
		if d == 0 {
			trace = append(trace, nil)
		} else {
			prevW := d - 1
			snap := make([]int, 2*prevW+1)
			copy(snap, v[offset-prevW:offset+prevW+1])
			trace = append(trace, snap)
		}

		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		return nil
	}

	// Backtrack from (n, m) to (0, 0).
	var rev []diffOp
	x, y := n, m
	for d := foundD; d > 0; d-- {
		prev := trace[d]
		prevOff := d - 1
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[prevOff+k-1] < prev[prevOff+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevOff+prevK]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			rev = append(rev, opEqual)
			x--
			y--
		}
		if x == prevX {
			rev = append(rev, opInsert)
			y--
		} else {
			rev = append(rev, opDelete)
			x--
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, opEqual)
		x--
		y--
	}

	// Reverse rev in place.
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}
