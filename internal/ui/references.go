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

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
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
	m.defSeq++    // a pending F12 answer must not land after this
	m.hoverSeq++  // nor a hover answer
	m.renameSeq++ // nor a rename answer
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
		keys := newPathKeys()
		refs := m.sortReferences(msg.locs, keys)
		code := m.codeLines(refs, msg.disk, keys)
		m.status = ""
		m.endCompletion() // a pick list and a completion session never coexist
		m.awaitingPaste = false
		m.pick = newPickList("reference", refs.locs(), code, m.preselect(refs))
		m.fitPick()
	}
}

// pathKey canonicalizes a path for comparison (a file system round trip,
// hundreds of microseconds on Windows). Tests replace it to count calls.
var pathKey = lsp.PathKey

// pathKeys memoizes pathKey: Update must not canonicalize a path twice, or a
// list of hundreds of references freezes the editor.
type pathKeys map[string]string

func newPathKeys() pathKeys { return pathKeys{} }

func (k pathKeys) of(path string) string {
	key, ok := k[path]
	if !ok {
		key = pathKey(path)
		k[path] = key
	}
	return key
}

// refEntry is a location with the facts the sort, the preselection and the
// code lookup need, each computed once.
type refEntry struct {
	loc    lsp.Location
	path   string // as in the URI; only meaningful for a file
	key    string // canonical comparison key; the URI itself for a non-file
	file   bool
	active bool // in the file being edited
}

type refList []refEntry

func (r refList) locs() []lsp.Location {
	out := make([]lsp.Location, len(r))
	for i, e := range r {
		out[i] = e.loc
	}
	return out
}

// sortReferences orders locs: the active file first, then by canonical path,
// line and character. The input is left alone.
func (m *Model) sortReferences(locs []lsp.Location, keys pathKeys) refList {
	active := keys.of(m.buf.Path)
	out := make(refList, len(locs))
	for i, l := range locs {
		e := refEntry{loc: l, key: l.URI, file: strings.HasPrefix(l.URI, "file:")}
		if e.file {
			e.path = lsp.URIToPath(l.URI)
			e.key = keys.of(e.path)
			e.active = e.key == active
		}
		out[i] = e
	}
	slices.SortStableFunc(out, func(a, b refEntry) int {
		if a.active != b.active {
			if a.active {
				return -1
			}
			return 1
		}
		return cmp.Or(
			cmp.Compare(a.key, b.key),
			cmp.Compare(a.loc.Range.Start.Line, b.loc.Range.Start.Line),
			cmp.Compare(a.loc.Range.Start.Character, b.loc.Range.Start.Character),
		)
	})
	return out
}

// preselect picks the entry to start on: the first one in the active file
// whose range holds the cursor (end inclusive, so a cursor right after the
// word counts), else the first in the active file at or after the cursor,
// else the first entry. refs is sorted, the active file first.
func (m *Model) preselect(refs refList) int {
	cur := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	before := func(a, b lsp.Position) bool { return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character }
	for i, e := range refs {
		if e.active && !before(cur, e.loc.Range.Start) && !before(e.loc.Range.End, cur) {
			return i
		}
	}
	for i, e := range refs {
		if e.active && !before(e.loc.Range.Start, cur) {
			return i
		}
	}
	return 0
}

// codeLines is the source line of each entry: from the buffer if a tab has the
// file open (its unsaved text is what the user sees), else from disk. "" when
// the line does not exist or the file could not be read. The tabs are looked up
// here, not in the command, because they may change while the request runs.
func (m *Model) codeLines(refs refList, disk map[string][]string, keys pathKeys) []string {
	open := map[string]*buffer.Buffer{} // key -> buffer of the first tab with that file
	for _, t := range m.tabs {
		if k := keys.of(t.buf.Path); open[k] == nil {
			open[k] = t.buf
		}
	}
	code := make([]string, len(refs))
	for i, e := range refs {
		if !e.file {
			continue
		}
		line := e.loc.Range.Start.Line
		if b := open[e.key]; b != nil {
			if line >= 0 && line < b.LineCount() {
				code[i] = string(b.Line(line))
			}
		} else if lines := disk[e.path]; line >= 0 && line < len(lines) {
			code[i] = lines[line]
		}
	}
	return code
}
