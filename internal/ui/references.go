package ui

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/lsp"
)

const (
	defaultRefTimeout = 10 * time.Second
	refWaiting        = "finding references…"
	refMaxFileSize    = 10 << 20 // bigger files are not read for their code lines
)

// referencesMsg is a server's answer to the Shift+F12 request numbered seq.
// disk holds the lines (trailing \r trimmed) of every file in locs that could
// be read, by path; a missing key means unreadable.
type referencesMsg struct {
	seq  int
	locs []lsp.Location
	disk map[string][]string
	err  error
}

// findReferences asks the active file's server for the references to the
// symbol at the cursor. The request, and the reading of the files it names,
// run in the returned command; the editor stays live.
func (m *Model) findReferences() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		m.status = "no language server for this file"
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		m.status = "no references: " + spec.Name + " is not ready"
		return nil
	}
	m.refSeq++
	m.defSeq++   // a pending F12 answer must not land after this
	m.hoverSeq++ // nor a hover answer
	m.refWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.status = refWaiting
	seq, path, timeout, parent := m.refSeq, m.buf.Path, m.refTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		locs, err := c.References(ctx, path, pos)
		msg := referencesMsg{seq: seq, locs: locs, err: err}
		if err == nil {
			msg.disk = readLines(locs)
		}
		return msg
	}
}

// readLines reads each distinct local file named in locs once.
func readLines(locs []lsp.Location) map[string][]string {
	disk := map[string][]string{}
	tried := map[string]bool{}
	for _, l := range locs {
		if !strings.HasPrefix(l.URI, "file:") {
			continue
		}
		path := lsp.URIToPath(l.URI)
		if tried[path] {
			continue
		}
		tried[path] = true
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Size() > refMaxFileSize {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		for i, s := range lines {
			lines[i] = strings.TrimSuffix(s, "\r")
		}
		disk[path] = lines
	}
	return disk
}

// applyReferences handles a reply. Replies to an older request, or arriving
// after the user typed, moved or switched tabs, are dropped.
func (m *Model) applyReferences(msg referencesMsg) {
	if msg.seq != m.refSeq || m.pick != nil {
		return
	}
	m.refSeq++ // answered: nothing else may use this request
	if m.editorMovedFrom(m.refWant) {
		if m.status == refWaiting {
			m.status = ""
		}
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "references failed: timed out"
	case msg.err != nil:
		m.status = "references failed: " + msg.err.Error()
	case len(msg.locs) == 0:
		m.status = "no references found"
	default:
		locs := m.sortReferences(msg.locs)
		code := make([]string, len(locs))
		for i, l := range locs {
			code[i] = m.codeLine(l, msg.disk)
		}
		m.status = ""
		m.endCompletion() // a pick list and a completion session never coexist
		m.awaitingPaste = false
		m.pick = newPickList("reference", locs, code, m.preselect(locs))
		m.fitPick()
	}
}

// inActiveFile reports whether l is in the file being edited.
func (m *Model) inActiveFile(l lsp.Location) bool {
	return strings.HasPrefix(l.URI, "file:") && lsp.SamePath(lsp.URIToPath(l.URI), m.buf.Path)
}

// sortReferences orders locs: the active file first, then by path, line and
// character. The input is left alone.
func (m *Model) sortReferences(locs []lsp.Location) []lsp.Location {
	out := slices.Clone(locs)
	slices.SortStableFunc(out, func(a, b lsp.Location) int {
		ain, bin := m.inActiveFile(a), m.inActiveFile(b)
		if ain != bin {
			if ain {
				return -1
			}
			return 1
		}
		return cmp.Or(
			cmp.Compare(lsp.URIToPath(a.URI), lsp.URIToPath(b.URI)),
			cmp.Compare(a.Range.Start.Line, b.Range.Start.Line),
			cmp.Compare(a.Range.Start.Character, b.Range.Start.Character),
		)
	})
	return out
}

// preselect picks the entry to start on: the first one in the active file
// whose range holds the cursor (end inclusive, so a cursor right after the
// word counts), else the first in the active file at or after the cursor,
// else the first entry. locs is sorted, the active file first.
func (m *Model) preselect(locs []lsp.Location) int {
	cur := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	before := func(a, b lsp.Position) bool { return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character }
	for i, l := range locs {
		if m.inActiveFile(l) && !before(cur, l.Range.Start) && !before(l.Range.End, cur) {
			return i
		}
	}
	for i, l := range locs {
		if m.inActiveFile(l) && !before(l.Range.Start, cur) {
			return i
		}
	}
	return 0
}

// codeLine is the source line of l: from the buffer if a tab has the file
// open (its unsaved text is what the user sees), else from disk. "" when the
// line does not exist or the file could not be read.
func (m *Model) codeLine(l lsp.Location, disk map[string][]string) string {
	if !strings.HasPrefix(l.URI, "file:") {
		return ""
	}
	path, line := lsp.URIToPath(l.URI), l.Range.Start.Line
	for _, t := range m.tabs {
		if lsp.SamePath(t.buf.Path, path) {
			if line < 0 || line >= t.buf.LineCount() {
				return ""
			}
			return string(t.buf.Line(line))
		}
	}
	if lines := disk[path]; line >= 0 && line < len(lines) {
		return lines[line]
	}
	return ""
}
