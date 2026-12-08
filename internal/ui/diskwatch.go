package ui

import (
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

const (
	diskCheckInterval = 2 * time.Second
	overwritePrompt   = "changed on disk: Ctrl+S overwrite · Ctrl+R reload · Esc cancel"
)

// diskCheckMsg triggers a lightweight check of the active tab's file on disk.
type diskCheckMsg struct{}

func scheduleDiskCheck() tea.Cmd {
	return tea.Tick(diskCheckInterval, func(time.Time) tea.Msg { return diskCheckMsg{} })
}

// reloadActive reloads the active buffer from disk, clamping the cursor and
// refreshing syntax highlights.
func (m *Model) reloadActive() bool {
	if m.buf == nil {
		return false
	}
	if err := m.buf.Reload(); err != nil {
		m.status = "reload failed: " + err.Error()
		return false
	}
	m.overwriteArmed = false
	m.tab.diskWarned = false
	m.clearSelection()
	m.snip = nil
	m.endCompletion()
	m.endSignature()
	m.cur = m.buf.Clamp(m.cur)
	m.tab.rehighlight()
	m.tab.recomputeGitGutter()
	m.scrollToCursor()
	m.status = "reloaded " + filepath.Base(m.buf.Path) + " (changed on disk)"
	return true
}

// checkActiveDisk checks whether the active tab's file changed or was deleted
// outside the editor. Clean buffers reload automatically; dirty buffers warn
// once without clobbering unsaved edits.
func (m *Model) checkActiveDisk() {
	if m.buf == nil {
		return
	}
	st, err := m.buf.CheckDisk()
	if err != nil {
		return
	}
	switch st {
	case buffer.DiskUnchanged:
		m.tab.diskWarned = false
	case buffer.DiskModified:
		if !m.buf.Dirty {
			m.reloadActive()
		} else if !m.tab.diskWarned {
			m.tab.diskWarned = true
			m.status = overwritePrompt
		}
	case buffer.DiskDeleted:
		if !m.tab.diskWarned {
			m.tab.diskWarned = true
			m.status = "file deleted on disk (Ctrl+S to recreate)"
		}
	}
}
