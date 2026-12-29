package ui

import (
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/git"
)

const (
	diskCheckInterval   = 750 * time.Millisecond
	reloadFlashDuration = 3 * time.Second
	overwritePrompt     = "changed on disk: Ctrl+S overwrite · Ctrl+R reload · Esc cancel"
)

// diskCheckMsg triggers a lightweight check of open tabs against disk.
type diskCheckMsg struct{}

func scheduleDiskCheck() tea.Cmd {
	return tea.Tick(diskCheckInterval, func(time.Time) tea.Msg { return diskCheckMsg{} })
}

func computeReloadFlashLines(oldLines, newLines []string) map[int]bool {
	hunks := git.ComputeLineHunks(oldLines, newLines)
	if len(hunks) == 0 {
		return nil
	}
	flash := make(map[int]bool)
	for _, h := range hunks {
		if len(h.NewLines) > 0 {
			for ln := h.NewStart; ln < h.NewStart+len(h.NewLines); ln++ {
				flash[ln] = true
			}
		} else {
			flash[h.AnchorLine(len(newLines))] = true
		}
	}
	return flash
}

func (t *tab) isReloadFlashed(ln int, now time.Time) bool {
	if t == nil || t.buf == nil || len(t.reloadFlashLines) == 0 {
		return false
	}
	if t.buf.Version != t.reloadFlashVersion || now.After(t.reloadFlashUntil) {
		return false
	}
	return t.reloadFlashLines[ln]
}

func formatReloadStatus(name string, changedCount int, wasDirty bool) string {
	detail := "changed on disk"
	if changedCount == 1 {
		detail = "1 line changed"
	} else if changedCount > 1 {
		detail = fmt.Sprintf("%d lines changed", changedCount)
	}
	if wasDirty {
		return fmt.Sprintf("reloaded %s (%s · Ctrl+Z to undo)", name, detail)
	}
	return fmt.Sprintf("reloaded %s (%s)", name, detail)
}

// reloadTab reloads tab t from disk as a single undoable edit so Ctrl+Z can
// recover prior contents (including unsaved edits), and briefly highlights
// lines that changed.
func (m *Model) reloadTab(t *tab) (reloaded, wasDirty bool) {
	if t == nil || t.buf == nil {
		return false, false
	}
	isActive := t == m.tab
	cur := t.cur
	if isActive {
		cur = m.cur
	}
	wasDirty = t.buf.Dirty
	oldLines := bufferAllLines(t.buf)
	changed, err := t.buf.ReloadUndoable(cur)
	if err != nil {
		if isActive {
			m.status = "reload failed: " + err.Error()
		}
		return false, wasDirty
	}
	t.diskWarned = false
	var flash map[int]bool
	if changed {
		flash = computeReloadFlashLines(oldLines, bufferAllLines(t.buf))
		if len(flash) > 0 {
			t.reloadFlashLines = flash
			t.reloadFlashUntil = time.Now().Add(reloadFlashDuration)
			t.reloadFlashVersion = t.buf.Version
		}
	}
	if isActive {
		m.overwriteArmed = false
		m.clearSelection()
		m.clearExtraCursors()
		m.snip = nil
		m.endCompletion()
		m.endSignature()
		m.cur = t.buf.Clamp(m.cur)
		t.rehighlight()
		t.recomputeGitGutter()
		m.reanchorMentorTab(t)
		m.scrollToCursor()
		if changed {
			m.status = formatReloadStatus(filepath.Base(t.buf.Path), len(flash), wasDirty)
		}
	} else {
		t.selecting = false
		t.cur = t.buf.Clamp(t.cur)
		t.rehighlight()
		t.recomputeGitGutter()
		m.reanchorMentorTab(t)
	}
	return changed, wasDirty
}

// reloadActive reloads the active buffer from disk, clamping the cursor,
// preserving Ctrl+Z undo, and refreshing syntax highlights.
func (m *Model) reloadActive() bool {
	if m.tab == nil || m.buf == nil {
		return false
	}
	wasDirty := m.buf.Dirty
	oldLines := bufferAllLines(m.buf)
	changed, err := m.buf.ReloadUndoable(m.cur)
	if err != nil {
		m.status = "reload failed: " + err.Error()
		return false
	}
	m.overwriteArmed = false
	m.tab.diskWarned = false
	m.clearSelection()
	m.clearExtraCursors()
	m.snip = nil
	m.endCompletion()
	m.endSignature()
	m.cur = m.buf.Clamp(m.cur)
	var flash map[int]bool
	if changed {
		flash = computeReloadFlashLines(oldLines, bufferAllLines(m.buf))
		if len(flash) > 0 {
			m.tab.reloadFlashLines = flash
			m.tab.reloadFlashUntil = time.Now().Add(reloadFlashDuration)
			m.tab.reloadFlashVersion = m.buf.Version
		}
	}
	m.tab.rehighlight()
	m.tab.recomputeGitGutter()
	m.reanchorMentorTab(m.tab)
	m.scrollToCursor()
	m.status = formatReloadStatus(filepath.Base(m.buf.Path), len(flash), wasDirty && changed)
	return true
}

// checkActiveDisk checks all open tabs for external changes or deletions on
// disk. Modified files auto-reload as a single undoable edit so external edits
// (e.g. from AI chat, agents, git, or formatters) appear immediately while
// Ctrl+Z can still recover any unsaved edits.
func (m *Model) checkActiveDisk() {
	checkedActive := false
	activeReloaded := false
	var bgReloaded []string
	bgWasDirty := false

	checkTab := func(t *tab) {
		if t == nil || t.buf == nil {
			return
		}
		if len(t.reloadFlashLines) > 0 && (t.buf.Version != t.reloadFlashVersion || time.Now().After(t.reloadFlashUntil)) {
			t.reloadFlashLines = nil
		}
		isActive := t == m.tab
		if isActive {
			checkedActive = true
		}
		st, err := t.buf.CheckDisk()
		if err != nil {
			return
		}
		switch st {
		case buffer.DiskUnchanged:
			t.diskWarned = false
		case buffer.DiskModified:
			reloaded, wasDirty := m.reloadTab(t)
			if reloaded {
				if isActive {
					activeReloaded = true
				} else {
					bgReloaded = append(bgReloaded, filepath.Base(t.buf.Path))
					if wasDirty {
						bgWasDirty = true
					}
				}
			}
		case buffer.DiskDeleted:
			if !t.diskWarned {
				t.diskWarned = true
				if isActive {
					m.status = "file deleted on disk (Ctrl+S to recreate)"
				}
			}
		}
	}

	for _, t := range m.tabs {
		checkTab(t)
	}
	if !checkedActive && m.tab != nil {
		checkTab(m.tab)
	}
	if !activeReloaded && len(bgReloaded) > 0 {
		suffix := " (changed on disk)"
		if bgWasDirty {
			suffix = " (changed on disk · Ctrl+Z to undo)"
		}
		if len(bgReloaded) == 1 {
			m.status = "reloaded " + bgReloaded[0] + suffix
		} else {
			m.status = fmt.Sprintf("reloaded %d files%s", len(bgReloaded), suffix)
		}
	}
}
