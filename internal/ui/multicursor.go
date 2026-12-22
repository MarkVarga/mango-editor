package ui

import "github.com/MarkVarga/mango-editor/internal/buffer"

// cursorState stores one secondary cursor and its independent selection/sticky column.
type cursorState struct {
	cur           buffer.Pos
	anchor        buffer.Pos
	selecting     bool
	desiredCol    int
	hasDesiredCol bool
}

func (m *Model) clearExtraCursors() {
	if m.tab != nil {
		m.tab.extraCursors = nil
	}
}

func (m Model) hasMultiCursor() bool {
	return m.tab != nil && len(m.tab.extraCursors) > 0
}

func (m *Model) addNextOccurrence()    {}
func (m *Model) selectAllOccurrences() {}
func (m *Model) addCursorVertical(int) {}
