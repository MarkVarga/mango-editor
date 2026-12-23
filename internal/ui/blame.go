package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/git"
)

type blameMsg struct {
	seq  int
	path string
	line int
	info git.BlameInfo
	err  error
}

type blameState struct {
	path string
	line int
	info git.BlameInfo
}

func (m *Model) toggleGitBlame() tea.Cmd {
	m.cfg.GitBlame = !m.cfg.GitBlame
	if m.recordState {
		_ = config.Save(m.cfg)
	}
	if !m.cfg.GitBlame {
		m.blame = blameState{}
		m.blameSeq++
		m.status = "inline git blame: off"
		return nil
	}
	m.status = "inline git blame: on"
	m.blame = blameState{}
	return m.syncBlame()
}

// syncBlame requests an async `git blame -L` whenever inline blame is enabled
// and the cursor moves to a new line or file inside a Git repository.
func (m *Model) syncBlame() tea.Cmd {
	if !m.cfg.GitBlame || m.gitRoot == "" || m.buf == nil || m.workspace != wsEditor {
		return nil
	}
	path := m.buf.Path
	line := m.cur.Line
	if m.blame.path == path && m.blame.line == line {
		return nil
	}
	m.blameSeq++
	seq := m.blameSeq
	root := m.gitRoot
	m.blame = blameState{path: path, line: line}
	return func() tea.Msg {
		info, err := git.BlameLine(context.Background(), root, path, line+1)
		return blameMsg{seq: seq, path: path, line: line, info: info, err: err}
	}
}

func (m *Model) applyBlame(msg blameMsg) {
	if msg.seq != m.blameSeq || !m.cfg.GitBlame || m.buf == nil {
		return
	}
	if m.buf.Path != msg.path || m.cur.Line != msg.line {
		return
	}
	if msg.err != nil {
		m.blame = blameState{path: msg.path, line: msg.line}
		return
	}
	m.blame = blameState{path: msg.path, line: msg.line, info: msg.info}
}

func (m Model) inlineBlameAnnotation(ln int) string {
	if !m.cfg.GitBlame || m.buf == nil || m.focus != focusEditor {
		return ""
	}
	if m.blame.path != m.buf.Path || m.blame.line != ln {
		return ""
	}
	return m.blame.info.Label()
}
