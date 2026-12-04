package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"mango-editor/internal/buffer"
	"mango-editor/internal/lsp"
)

type fileDiag struct {
	pos      buffer.Pos
	severity int
	msg      string
}

func severityTag(sev int) string {
	switch sev {
	case lsp.SeverityError:
		return "[E]"
	case lsp.SeverityWarning:
		return "[W]"
	case lsp.SeverityInfo:
		return "[I]"
	case lsp.SeverityHint:
		return "[H]"
	default:
		return "[?]"
	}
}

func cleanDiagLine(msg string) string {
	first, _, _ := strings.Cut(msg, "\n")
	first = strings.TrimSpace(first)
	var sb strings.Builder
	for _, r := range first {
		if r == '\t' {
			sb.WriteByte(' ')
		} else if !unicode.IsControl(r) && !isInvisible(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func sortedFileDiags(b *buffer.Buffer, ds []lsp.Diagnostic) []fileDiag {
	if len(ds) == 0 {
		return nil
	}
	out := make([]fileDiag, 0, len(ds))
	for _, d := range ds {
		line := max(0, min(d.Range.Start.Line, b.LineCount()-1))
		col := lsp.UTF16ToRuneCol(b.Line(line), max(0, d.Range.Start.Character))
		out = append(out, fileDiag{
			pos:      buffer.Pos{Line: line, Col: col},
			severity: d.Severity,
			msg:      cleanDiagLine(d.Message),
		})
	}
	slices.SortStableFunc(out, func(a, b fileDiag) int {
		if a.pos.Line != b.pos.Line {
			return cmp.Compare(a.pos.Line, b.pos.Line)
		}
		if a.pos.Col != b.pos.Col {
			return cmp.Compare(a.pos.Col, b.pos.Col)
		}
		return cmp.Compare(a.severity, b.severity)
	})
	return out
}

// jumpDiagnostic moves the cursor to the next (delta > 0) or previous
// (delta < 0) diagnostic in the active file, wrapping around the ends.
func (m *Model) jumpDiagnostic(delta int) {
	if m.buf == nil {
		return
	}
	ds := sortedFileDiags(m.buf, m.lsp.diags[m.bufKey])
	if len(ds) == 0 {
		m.status = "no diagnostics in file"
		return
	}

	idx := -1
	if delta > 0 {
		for i, d := range ds {
			if buffer.Less(m.cur, d.pos) {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = 0
		}
	} else {
		for i := len(ds) - 1; i >= 0; i-- {
			if buffer.Less(ds[i].pos, m.cur) {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = len(ds) - 1
		}
	}

	target := ds[idx]
	if target.pos != m.cur {
		m.pushBack(place{path: m.buf.Path, pos: m.cur})
	}
	m.clearSelection()
	m.endCompletion()
	m.endSignature()
	m.cur = m.buf.Clamp(target.pos)
	m.buf.BreakUndoGroup()
	m.scrollToCursor()
	m.status = fmt.Sprintf("[%d/%d] %s %s", idx+1, len(ds), severityTag(target.severity), target.msg)
}

// openDiagnosticsList opens a pick list of all known diagnostics across open
// and reported files (active file first), preselecting the nearest diagnostic
// at or after the cursor.
func (m *Model) openDiagnosticsList() {
	// Map canonical file key -> display path (prefer open tab paths).
	pathByKey := map[string]string{}
	for _, t := range m.tabs {
		pathByKey[t.bufKey] = t.buf.Path
	}

	var keys []string
	for k, ds := range m.lsp.diags {
		if len(ds) == 0 {
			continue
		}
		keys = append(keys, k)
		if _, ok := pathByKey[k]; !ok {
			pathByKey[k] = k
		}
	}
	if len(keys) == 0 {
		m.status = "no diagnostics"
		return
	}

	activeKey := ""
	if m.buf != nil {
		activeKey = m.bufKey
	}
	slices.SortFunc(keys, func(a, b string) int {
		if a == activeKey && b != activeKey {
			return -1
		}
		if b == activeKey && a != activeKey {
			return 1
		}
		return cmp.Compare(m.relPath(pathByKey[a]), m.relPath(pathByKey[b]))
	})

	var locs []lsp.Location
	var msgs []string
	sel := 0
	foundSel := false

	for _, k := range keys {
		p := pathByKey[k]
		uri := lsp.PathToURI(p)
		ds := append([]lsp.Diagnostic(nil), m.lsp.diags[k]...)
		slices.SortStableFunc(ds, func(a, b lsp.Diagnostic) int {
			if a.Range.Start.Line != b.Range.Start.Line {
				return cmp.Compare(a.Range.Start.Line, b.Range.Start.Line)
			}
			if a.Range.Start.Character != b.Range.Start.Character {
				return cmp.Compare(a.Range.Start.Character, b.Range.Start.Character)
			}
			return cmp.Compare(a.Severity, b.Severity)
		})
		for _, d := range ds {
			if !foundSel && k == activeKey && m.buf != nil {
				line := max(0, min(d.Range.Start.Line, m.buf.LineCount()-1))
				col := lsp.UTF16ToRuneCol(m.buf.Line(line), max(0, d.Range.Start.Character))
				pos := buffer.Pos{Line: line, Col: col}
				if !buffer.Less(pos, m.cur) {
					sel = len(locs)
					foundSel = true
				}
			}
			locs = append(locs, lsp.Location{URI: uri, Range: d.Range})
			msgs = append(msgs, severityTag(d.Severity)+" "+cleanDiagLine(d.Message))
		}
	}

	m.awaitingPaste = false
	m.hover = nil
	m.endCompletion()
	m.pick = newPickList("diagnostic", locs, msgs, sel)
	m.fitPick()
}
