package ui

import (
	"sort"
	"strings"
	"unicode"

	"vsgo/internal/buffer"
	"vsgo/internal/lsp"
)

// plainSnippet reduces LSP snippet syntax to plain text: placeholders keep
// their text (nested ones recursively), choices keep the first option, bare
// tab stops vanish, and \$ \} \\ are unescaped.
func plainSnippet(s string) string {
	r := []rune(s)
	out, _ := snippetRun(r, 0, false)
	return string(out)
}

// snippetRun converts r from i until the closing } (when inBrace) or the end.
// It returns the text and the index after the consumed input.
func snippetRun(r []rune, i int, inBrace bool) ([]rune, int) {
	var out []rune
	for i < len(r) {
		c := r[i]
		switch {
		case c == '\\' && i+1 < len(r) && (r[i+1] == '$' || r[i+1] == '}' || r[i+1] == '\\'):
			out = append(out, r[i+1])
			i += 2
		case c == '}' && inBrace:
			return out, i + 1
		case c == '$' && i+1 < len(r) && r[i+1] >= '0' && r[i+1] <= '9':
			i++
			for i < len(r) && r[i] >= '0' && r[i] <= '9' {
				i++
			}
		case c == '$' && i+1 < len(r) && r[i+1] == '{':
			j := i + 2
			for j < len(r) && r[j] >= '0' && r[j] <= '9' {
				j++
			}
			if j == i+2 {
				out = append(out, c)
				i++
				continue
			}
			switch {
			case j < len(r) && r[j] == ':':
				var inner []rune
				inner, i = snippetRun(r, j+1, true)
				out = append(out, inner...)
			case j < len(r) && r[j] == '|':
				k := j + 1
				var first []rune
				for k < len(r) && r[k] != ',' && r[k] != '|' {
					if r[k] == '\\' && k+1 < len(r) {
						k++
					}
					first = append(first, r[k])
					k++
				}
				for k < len(r) && r[k] != '}' {
					k++
				}
				out = append(out, first...)
				i = min(k+1, len(r))
			default: // ${1} or ${0}
				for j < len(r) && r[j] != '}' {
					j++
				}
				i = min(j+1, len(r))
			}
		default:
			out = append(out, c)
			i++
		}
	}
	return out, i
}

// redit is a text edit in buffer coordinates (rune columns).
type redit struct {
	start, end buffer.Pos
	text       string
}

// bufPos converts an LSP position (UTF-16) to a buffer position, clamping
// anything a server sends past the end of the text.
func bufPos(b *buffer.Buffer, p lsp.Position) buffer.Pos {
	line := max(0, p.Line)
	if line >= b.LineCount() {
		line = b.LineCount() - 1
		return buffer.Pos{Line: line, Col: len(b.Line(line))}
	}
	return buffer.Pos{Line: line, Col: lsp.UTF16ToRuneCol(b.Line(line), max(0, p.Character))}
}

func toRedit(b *buffer.Buffer, e lsp.TextEdit) redit {
	s, en := buffer.Ordered(bufPos(b, e.Range.Start), bufPos(b, e.Range.End))
	return redit{start: s, end: en, text: e.NewText}
}

// cleanInsert normalizes line breaks to \n and drops control characters
// other than tab, as typed and pasted text is.
func cleanInsert(s string) []rune {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			out = append(out, r)
		}
	}
	return out
}

// insertRunes inserts rs at p (newlines split lines) and returns the end.
func insertRunes(b *buffer.Buffer, p buffer.Pos, rs []rune) buffer.Pos {
	for _, r := range rs {
		if r == '\n' {
			p = b.InsertNewline(p)
		} else {
			p = b.Insert(p, r)
		}
	}
	return p
}

// replaceRange replaces start..end with text and returns the end of the text.
func replaceRange(b *buffer.Buffer, start, end buffer.Pos, text []rune) buffer.Pos {
	p := b.DeleteRange(start, end)
	return insertRunes(b, p, text)
}

// applyAll applies edits bottom-up inside one Atomic. When track >= 0 it
// returns where the end of edits[track]'s inserted text ends up after the
// edits above it have shifted it.
func applyAll(b *buffer.Buffer, edits []redit, track int) buffer.Pos {
	idx := make([]int, len(edits))
	for i := range idx {
		idx[i] = i
	}
	// At equal starts the tracked edit sorts last, so it is applied first and
	// the other edits' text lands before it (LSP: array order at one point).
	sort.SliceStable(idx, func(x, y int) bool {
		a, b := edits[idx[x]], edits[idx[y]]
		if a.start != b.start {
			return buffer.Less(a.start, b.start)
		}
		return idx[y] == track && idx[x] != track
	})
	var cur buffer.Pos
	b.Atomic(func() {
		for k := len(idx) - 1; k >= 0; k-- {
			e := edits[idx[k]]
			rs := cleanInsert(e.text)
			end := replaceRange(b, e.start, e.end, rs)
			if idx[k] == track {
				cur = end
				continue
			}
			// Applied after the tracked edit, so it sits above it (earlier start, or
			// the same start and earlier in the array): shift the cursor. Edits applied
			// before it only touch cur, which the tracked edit then overwrites.
			if cur.Line == e.end.Line {
				cur.Col += end.Col - e.end.Col
			}
			cur.Line += end.Line - e.end.Line
		}
	})
	return cur
}

// applyEdits applies server edits (all ranges in the current text) bottom-up
// as one undo step.
func applyEdits(b *buffer.Buffer, edits []lsp.TextEdit) {
	rs := make([]redit, len(edits))
	for i, e := range edits {
		rs[i] = toRedit(b, e)
	}
	applyAll(b, rs, -1)
}

// applyCompletion inserts the item at the request anchor and cursor, with its
// additional edits, as one undo step, and returns the new cursor. reqCol is the
// cursor column (runes) the request was made at: a server range ending there
// ends at the current cursor instead (the word was typed on or erased since),
// one reaching past it keeps that overshoot.
func applyCompletion(b *buffer.Buffer, it lsp.CompletionItem, anchor, cur buffer.Pos, reqCol int) buffer.Pos {
	anchor, cur = b.Clamp(anchor), b.Clamp(cur)
	text := it.InsertText
	if it.Edit != nil {
		text = it.Edit.NewText
	}
	if text == "" && it.Edit == nil {
		text = it.Label
	}
	if it.Snippet {
		text = plainSnippet(text)
	}
	main := redit{start: anchor, end: cur, text: text}
	if it.Edit != nil {
		main = toRedit(b, *it.Edit)
		main.text = text
		if main.end.Line == cur.Line {
			main.end.Col = cur.Col + max(0, main.end.Col-reqCol)
			if buffer.Less(main.end, main.start) {
				main.end = main.start
			}
		}
	}
	edits := []redit{main}
	for _, a := range it.AdditionalEdits {
		e := toRedit(b, a)
		overlap := buffer.Less(e.start, main.end) && buffer.Less(main.start, e.end) ||
			e.start != e.end && !buffer.Less(main.start, e.start) && buffer.Less(main.start, e.end)
		if !overlap {
			edits = append(edits, e)
		}
	}
	return applyAll(b, edits, 0)
}
