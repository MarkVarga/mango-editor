package ui

import "github.com/MarkVarga/mango-editor/internal/config"

func (m *Model) toggleWordWrap() {
	m.cfg.WordWrap = !m.cfg.WordWrap
	if m.recordState {
		_ = config.Save(m.cfg)
	}
	if m.cfg.WordWrap {
		m.lft = 0
		m.status = "word wrap: on"
	} else {
		m.status = "word wrap: off"
	}
	m.scrollToCursor()
}

// wrapCellChunks splits a line's rendered cells into visual rows of at most tw
// screen columns without splitting wide-rune continuation pairs.
func wrapCellChunks(cells []cell, tw int) [][]cell {
	if tw < 1 {
		tw = 1
	}
	if len(cells) == 0 {
		return [][]cell{{}}
	}
	var chunks [][]cell
	start := 0
	for start < len(cells) {
		end := start + tw
		if end >= len(cells) {
			chunks = append(chunks, cells[start:])
			break
		}
		// Never orphan the right half (cont) of a wide rune at the start of the next row.
		if cells[end].cont && end > start+1 {
			end--
		}
		chunks = append(chunks, cells[start:end])
		start = end
	}
	return chunks
}

// lineWrappedCells builds the rendered cells (including inlay hints) for buffer
// line ln so scrolling and mouse hit-testing match renderEditorWithWidth exactly.
func (m Model) lineWrappedCells(ln int) []cell {
	line := m.buf.Line(ln)
	cursorCol := -1
	if ln == m.cur.Line {
		cursorCol = m.cur.Col
	}
	cells := lineCells(line, nil, cursorCol, 0, 0)
	cells = m.applyInlayHintCells(cells, line, ln)
	cells = m.applyMeowHintCells(cells, line, ln)
	return cells
}

// wrappedCursorRow returns the 0-based wrapped sub-row on line ln where the
// cursor (or visual column targetVis) sits, and the total wrapped rows of ln.
func (m Model) wrappedLineLayout(ln, tw int) (chunks [][]cell, curChunk int) {
	cells := m.lineWrappedCells(ln)
	chunks = wrapCellChunks(cells, tw)
	if ln != m.cur.Line {
		return chunks, 0
	}
	for ci, ch := range chunks {
		for _, c := range ch {
			if c.cursor {
				return chunks, ci
			}
		}
	}
	return chunks, len(chunks) - 1
}

// realVisualColAtChunkOffset counts how many non-virtual screen cells precede
// cell offset colInChunk inside chunks[chunkIdx].
func realVisualColAtChunkOffset(chunks [][]cell, chunkIdx, colInChunk int) int {
	realVis := 0
	for ci := 0; ci < chunkIdx && ci < len(chunks); ci++ {
		for _, c := range chunks[ci] {
			if !c.virtual {
				realVis++
			}
		}
	}
	if chunkIdx >= 0 && chunkIdx < len(chunks) {
		ch := chunks[chunkIdx]
		limit := min(colInChunk, len(ch))
		for i := 0; i < limit; i++ {
			if !ch[i].virtual {
				realVis++
			}
		}
	}
	return realVis
}
