package ui

import (
	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
)

// saveWorkspaceSession persists the open tabs and cursor positions for the
// current workspace into state.json when session restore is enabled.
func (m Model) saveWorkspaceSession() {
	if !m.recordState || !m.cfg.RestoreSession || m.root == "" || m.welcome != nil {
		return
	}
	tabs := make([]config.SessionTab, 0, len(m.tabs))
	for _, t := range m.tabs {
		if t.buf == nil || t.buf.Path == "" {
			continue
		}
		tabs = append(tabs, config.SessionTab{
			Path: t.buf.Path,
			Line: t.cur.Line,
			Col:  t.cur.Col,
		})
	}
	_ = config.SaveSession(m.root, config.ProjectSession{
		Tabs:   tabs,
		Active: m.active,
	})
}

// RestoreWorkspaceSession reopens previously saved tabs and cursor positions
// for m.root when RestoreSession is enabled and no file was opened explicitly.
func (m *Model) RestoreWorkspaceSession() {
	if !m.recordState || !m.cfg.RestoreSession || m.root == "" || len(m.tabs) > 0 {
		return
	}
	sess, ok := config.LoadSession(m.root)
	if !ok || len(sess.Tabs) == 0 {
		return
	}
	prevRecord := m.recordState
	m.recordState = false // avoid rewriting recentFiles for each restored tab
	defer func() { m.recordState = prevRecord }()

	for _, st := range sess.Tabs {
		if err := m.OpenFile(st.Path); err != nil {
			continue
		}
		if m.tab != nil && m.buf != nil {
			m.cur = m.buf.Clamp(buffer.Pos{Line: st.Line, Col: st.Col})
			m.scrollToCursor()
		}
	}
	if len(m.tabs) > 0 {
		idx := max(0, min(sess.Active, len(m.tabs)-1))
		m.activate(idx)
		m.focus = focusEditor
	}
}
