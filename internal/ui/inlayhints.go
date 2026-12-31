package ui

import (
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	inlayHintTimeout  = 5 * time.Second
	inlayHintDebounce = 250 * time.Millisecond
)

type inlayHintsDebounceMsg struct {
	tab     *tab
	seq     int
	version int
	from    int
	to      int
}

type inlayHintsMsg struct {
	tab     *tab
	seq     int
	version int
	from    int
	to      int
	hints   []lsp.InlayHint
	err     error
}

func (m *Model) toggleInlayHints() tea.Cmd {
	m.cfg.InlayHints = !m.cfg.InlayHints
	if m.recordState {
		_ = config.Save(m.cfg)
	}
	if !m.cfg.InlayHints {
		for _, t := range m.tabs {
			t.inlayHints = nil
			t.inlayPending = false
			t.inlaySeq++
			if m.lsp != nil {
				m.lsp.cancelReq("inlay:" + t.bufKey)
			}
		}
		m.status = "inlay hints: off"
		return nil
	}
	m.status = "inlay hints: on"
	if m.tab != nil {
		m.tab.inlayVersion = -1
		m.tab.inlayPending = false
	}
	return m.syncInlayHints()
}

// syncInlayHints fetches LSP inlay hints for the visible viewport of the
// active tab whenever inlay hints are enabled and the server supports them.
func (m *Model) syncInlayHints() tea.Cmd {
	if !m.cfg.InlayHints || m.buf == nil || m.tab == nil || m.lsp == nil || m.workspace != wsEditor || m.status == sigWaiting {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return nil
	}
	client := m.lsp.clients[spec.Name]
	if client == nil || client.Exited() || !m.lspSynced || !client.InlayHintProvider() {
		return nil
	}
	totalLines := m.buf.LineCount()
	visFrom := max(0, m.top)
	visTo := min(totalLines, m.top+max(1, m.editorHeight()))
	t := m.tab
	if t.inlayVersion == m.buf.Version && visFrom >= t.inlayFrom && visTo <= t.inlayTo && (t.inlayPending || t.inlayHints != nil) {
		return nil
	}
	fetchFrom := max(0, visFrom-5)
	fetchTo := min(totalLines, visTo+5)
	initial := t.inlayHints == nil
	t.inlaySeq++
	t.inlayPending = true
	t.inlayVersion = m.buf.Version
	t.inlayFrom = fetchFrom
	t.inlayTo = fetchTo
	seq := t.inlaySeq
	ver := m.buf.Version
	if initial {
		return m.fetchInlayHints(t, client, seq, ver, fetchFrom, fetchTo)
	}
	m.lsp.cancelReq("inlay:" + t.bufKey)
	return tea.Tick(inlayHintDebounce, func(time.Time) tea.Msg {
		return inlayHintsDebounceMsg{
			tab:     t,
			seq:     seq,
			version: ver,
			from:    fetchFrom,
			to:      fetchTo,
		}
	})
}

func (m *Model) runInlayHintsDebounce(msg inlayHintsDebounceMsg) tea.Cmd {
	if !m.cfg.InlayHints || msg.tab == nil || msg.tab.buf == nil || m.lsp == nil {
		return nil
	}
	t := msg.tab
	if msg.seq != t.inlaySeq || t.buf.Version != msg.version {
		return nil
	}
	spec, ok := lsp.ForFile(t.buf.Path)
	if !ok {
		t.inlayPending = false
		return nil
	}
	client := m.lsp.clients[spec.Name]
	if client == nil || client.Exited() || !t.lspSynced || !client.InlayHintProvider() {
		t.inlayPending = false
		return nil
	}
	return m.fetchInlayHints(t, client, msg.seq, msg.version, msg.from, msg.to)
}

func (m *Model) fetchInlayHints(t *tab, client *lsp.Client, seq, ver, fetchFrom, fetchTo int) tea.Cmd {
	path := t.buf.Path
	ctx, cancel := m.lsp.startReq("inlay:"+t.bufKey, inlayHintTimeout)
	return func() tea.Msg {
		defer cancel()
		hints, err := client.InlayHints(ctx, path, fetchFrom, fetchTo)
		return inlayHintsMsg{
			tab:     t,
			seq:     seq,
			version: ver,
			from:    fetchFrom,
			to:      fetchTo,
			hints:   hints,
			err:     err,
		}
	}
}

func (m *Model) applyInlayHints(msg inlayHintsMsg) {
	if msg.tab == nil || msg.tab.buf == nil {
		return
	}
	t := msg.tab
	if msg.seq != t.inlaySeq {
		return
	}
	t.inlayPending = false
	if !m.cfg.InlayHints || t.buf.Version != msg.version {
		return
	}
	if msg.err != nil {
		t.inlayHints = map[int][]lsp.InlayHint{}
		return
	}
	byLine := make(map[int][]lsp.InlayHint)
	for _, h := range msg.hints {
		if h.Line < 0 || h.Line >= t.buf.LineCount() {
			continue
		}
		if h.DisplayText() == "" {
			continue
		}
		byLine[h.Line] = append(byLine[h.Line], h)
	}
	for ln := range byLine {
		sort.SliceStable(byLine[ln], func(i, j int) bool {
			return byLine[ln][i].Character < byLine[ln][j].Character
		})
	}
	t.inlayHints = byLine
}

// applyInlayHintCells splices virtual inlay hint cells into a line's rendered
// cell slice without shifting real buffer positions.
func (m Model) applyInlayHintCells(cells []cell, line []rune, ln int) []cell {
	if !m.cfg.InlayHints || m.tab == nil || len(m.tab.inlayHints) == 0 {
		return cells
	}
	hints := m.tab.inlayHints[ln]
	if len(hints) == 0 {
		return cells
	}
	type insertAt struct {
		cellIdx int
		text    string
	}
	inserts := make([]insertAt, 0, len(hints))
	for _, h := range hints {
		txt := h.DisplayText()
		if txt == "" {
			continue
		}
		runeCol := lsp.UTF16ToRuneCol(line, h.Character)
		cellIdx := visualCol(line, runeCol)
		if cellIdx > len(cells) {
			cellIdx = len(cells)
		}
		inserts = append(inserts, insertAt{cellIdx: cellIdx, text: txt})
	}
	if len(inserts) == 0 {
		return cells
	}
	out := make([]cell, 0, len(cells)+len(inserts)*8)
	pos := 0
	for _, ins := range inserts {
		if ins.cellIdx > pos {
			out = append(out, cells[pos:ins.cellIdx]...)
			pos = ins.cellIdx
		}
		for _, r := range ins.text {
			if isInvisible(r) {
				continue
			}
			out = append(out, cell{r: r, span: -1, virtual: true})
			for j := 1; j < runeCells(r); j++ {
				out = append(out, cell{span: -1, cont: true, virtual: true})
			}
		}
	}
	if pos < len(cells) {
		out = append(out, cells[pos:]...)
	}
	return out
}

// inlayCellsBefore returns the number of virtual inlay hint cells positioned
// strictly before rune index col on line ln.
func (m Model) inlayCellsBefore(line []rune, ln, col int) int {
	if !m.cfg.InlayHints || m.tab == nil || len(m.tab.inlayHints) == 0 {
		return 0
	}
	hints := m.tab.inlayHints[ln]
	if len(hints) == 0 {
		return 0
	}
	extra := 0
	for _, h := range hints {
		runeCol := lsp.UTF16ToRuneCol(line, h.Character)
		if runeCol <= col {
			for _, r := range h.DisplayText() {
				if !isInvisible(r) {
					extra += runeCells(r)
				}
			}
		}
	}
	return extra
}
