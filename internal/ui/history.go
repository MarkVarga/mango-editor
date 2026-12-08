package ui

import (
	"path/filepath"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

const historyCap = 50

// place is a position in a file, for navigation history.
type place struct {
	path string
	pos  buffer.Pos
}

// pushBack records a place to come back to; a new jump forgets the
// forward history, like a browser.
func (m *Model) pushBack(p place) {
	m.back = pushCapped(m.back, p)
	m.fwd = nil
}

func pushCapped(s []place, p place) []place {
	s = append(s, p)
	if len(s) > historyCap {
		s = append([]place(nil), s[len(s)-historyCap:]...)
	}
	return s
}

// goBack moves to the previous place (Alt+Left), goForward to the next one
// (Alt+Right). Places whose file cannot be opened any more are skipped.
func (m *Model) goBack()    { m.travel(&m.back, &m.fwd) }
func (m *Model) goForward() { m.travel(&m.fwd, &m.back) }

func (m *Model) travel(from, to *[]place) {
	m.defSeq++ // a pending F12 answer must not jump after a history move
	m.hoverSeq++
	m.refSeq++
	var here *place
	if m.buf != nil {
		here = &place{path: m.buf.Path, pos: m.cur}
	}
	skipped := ""
	for len(*from) > 0 {
		p := (*from)[len(*from)-1]
		*from = (*from)[:len(*from)-1]
		if m.openAt(p.path, func(*buffer.Buffer) buffer.Pos { return p.pos }, false) {
			if here != nil {
				*to = pushCapped(*to, *here)
			}
			if skipped != "" {
				m.status = skipped // opening the next place cleared it
			}
			return
		}
		if skipped == "" {
			skipped = "skipped " + filepath.Base(p.path) + ": " + m.status
		}
		m.status = skipped
	}
}
