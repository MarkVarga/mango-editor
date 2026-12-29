package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/filetree"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/git"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

type projectPicker struct {
	all         []string // all recent project paths
	filtered    []string // matching paths
	input       *renameBox
	sel         int
	top         int
	confirmPath string // non-empty when guarding unsaved tabs before switching
	errMsg      string
}

const projectPickerMaxRows = 9

func (m *Model) openProjectPicker() {
	st, _ := config.LoadState()
	m.openProjectPickerWith(st.RecentProjects)
}

func (m *Model) openProjectPickerWith(projects []string) {
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.quick = nil
	m.search = nil
	m.diagMode = false
	m.diagPop = nil
	m.diagList = nil
	m.themePick = nil
	m.tabPick = nil
	m.jump = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	p := &projectPicker{
		all:   append([]string(nil), projects...),
		input: newRenameBox(""),
	}
	p.refilter(m.root)
	m.projectPick = p
}

func (p *projectPicker) refilter(currentRoot string) {
	q := strings.TrimSpace(string(p.input.text))
	p.filtered = p.filtered[:0]
	for _, dir := range p.all {
		if q == "" {
			p.filtered = append(p.filtered, dir)
			continue
		}
		if _, _, ok := fuzzy.Match(q, filepath.Base(dir)); ok {
			p.filtered = append(p.filtered, dir)
		} else if _, _, ok := fuzzy.Match(q, dir); ok {
			p.filtered = append(p.filtered, dir)
		}
	}
	p.sel = 0
	p.top = 0
	// If the first item is the already-open project, preselect the second for fast switching.
	if q == "" && len(p.filtered) > 1 && lsp.SamePath(p.filtered[0], currentRoot) {
		p.sel = 1
	}
}

func (m *Model) handleProjectPickerKey(stroke, text string) tea.Cmd {
	pp := m.projectPick
	if pp == nil {
		return nil
	}

	// Dirty-tabs confirmation prompt inside the modal.
	if pp.confirmPath != "" {
		if stroke == "y" || text == "y" {
			target := pp.confirmPath
			m.projectPick = nil
			return m.switchProject(target)
		}
		if stroke == "esc" || stroke == "n" || text == "n" {
			pp.confirmPath = ""
		}
		return nil
	}

	switch stroke {
	case "esc":
		m.projectPick = nil
		return nil
	case "down", "ctrl+n":
		if len(pp.filtered) > 0 {
			pp.sel = (pp.sel + 1) % len(pp.filtered)
			pp.scroll()
		}
		return nil
	case "up", "ctrl+p":
		if len(pp.filtered) > 0 {
			pp.sel = (pp.sel - 1 + len(pp.filtered)) % len(pp.filtered)
			pp.scroll()
		}
		return nil
	case "enter":
		target := ""
		if pp.sel >= 0 && pp.sel < len(pp.filtered) {
			target = pp.filtered[pp.sel]
		} else if raw := strings.TrimSpace(string(pp.input.text)); raw != "" {
			if strings.HasPrefix(raw, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					raw = filepath.Join(home, raw[2:])
				}
			}
			if info, err := os.Stat(raw); err == nil && info.IsDir() {
				target = raw
			} else {
				pp.errMsg = "folder not found: " + raw
				return nil
			}
		}
		if target == "" {
			return nil
		}
		return m.requestSwitchProject(target)
	}

	// Quick 1-9 hotkeys when the filter input is empty.
	if len(pp.input.text) == 0 && len(text) == 1 && text[0] >= '1' && text[0] <= '9' {
		idx := int(text[0] - '1')
		if idx < len(pp.filtered) {
			return m.requestSwitchProject(pp.filtered[idx])
		}
	}

	pp.errMsg = ""
	pp.input.key(stroke, text)
	pp.refilter(m.root)
	return nil
}

func (p *projectPicker) scroll() {
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+projectPickerMaxRows {
		p.top = p.sel - projectPickerMaxRows + 1
	}
}

func (m *Model) requestSwitchProject(target string) tea.Cmd {
	if lsp.SamePath(target, m.root) {
		m.projectPick = nil
		m.status = "already in " + filepath.Base(target)
		return nil
	}
	if m.dirtyCount() > 0 && m.projectPick != nil {
		m.projectPick.confirmPath = target
		return nil
	}
	m.projectPick = nil
	return m.switchProject(target)
}

// switchProject shuts down current LSPs, closes tabs, reloads the file tree and
// resets Git state for targetDir.
func (m *Model) switchProject(targetDir string) tea.Cmd {
	m.saveWorkspaceSession()
	m.cancelMentorStream()
	m.flushMentorState()
	tree, err := filetree.New(targetDir)
	if err != nil {
		m.status = "switch project failed: " + err.Error()
		return nil
	}
	if m.lsp != nil {
		m.lsp.shutdownAll()
	}
	m.tabs = nil
	m.activate(-1)
	m.split = splitNone
	m.activePane = 0
	m.otherPane = splitPane{tabIdx: -1}
	m.back = nil
	m.fwd = nil
	m.quitArmed = false
	m.closeArmed = false
	m.overwriteArmed = false
	m.meowNormal = m.cfg.ModalMode == "meow"
	m.meowPending = ""
	m.meowSelKind = ""
	m.meowHints = nil

	m.root = tree.Root.Path
	m.tree = tree
	m.treeRootCanon = git.CanonicalPath(tree.Root.Path)
	m.treeSel = 0
	m.treeTop = 0
	m.mentor = nil
	m.mentorPop = nil
	m.mentorPick = nil
	m.ensureMentorWorkspace()
	if m.treeVisible {
		m.focus = focusTree
	} else {
		m.focus = focusEditor
	}
	m.lsp = newLSPManager(m.root)
	if mi, err := newMasonInstaller(); err == nil {
		m.lsp.installer = mi
	}
	m.gitRoot = ""
	m.gitRootCanon = ""
	m.gitStatus = git.RepoStatus{}
	m.gitView = nil
	m.gitDirty = true
	m.searchGlobCache = nil
	m.workspace = wsEditor
	if m.recordState {
		_ = config.RecordProject(m.root)
		m.RestoreWorkspaceSession()
	}
	m.status = "switched to " + filepath.Base(m.root)
	return m.refreshGitStatusCmd()
}

func (m Model) overlayProjectPicker(lines []string, w int) []string {
	pp := m.projectPick
	if pp == nil || len(lines) == 0 || w <= 0 {
		return lines
	}
	boxW := min(max(44, w-8), 74)
	innerW := max(12, boxW-4)

	if pp.confirmPath != "" {
		body := []string{
			treeOpWarnStyle.Render("Unsaved Changes"),
			"",
			fmt.Sprintf("Switch to %q and discard %d unsaved file(s)?", filepath.Base(pp.confirmPath), m.dirtyCount()),
			"",
			wkKeyStyle.Render("y") + " Switch & Discard   " + wkKeyStyle.Render("n") + "/" + wkKeyStyle.Render("Esc") + " Cancel",
		}
		return placeCenteredModal(lines, renderModalBox(body, boxW), w)
	}

	body := []string{
		wkGroupStyle.Render("Switch Project") + "  " + gitContextStyle.Render("(Ctrl+K P)"),
		"",
		"Filter: " + renderGitInput(pp.input, max(8, innerW-8)),
		"",
	}
	if len(pp.filtered) == 0 {
		body = append(body, gitContextStyle.Render("  No matching recent projects (type a directory path + Enter)"))
	} else {
		end := min(len(pp.filtered), pp.top+projectPickerMaxRows)
		for i := pp.top; i < end; i++ {
			dir := pp.filtered[i]
			name := filepath.Base(dir)
			short := shortenHome(dir)
			tag := ""
			if lsp.SamePath(dir, m.root) {
				tag = " (current)"
			}
			hk := "   "
			if len(pp.input.text) == 0 && i < 9 {
				hk = fmt.Sprintf("[%d] ", i+1)
			}
			row := fmt.Sprintf("%s%s%s  %s", hk, name, tag, short)
			row = ansi.Truncate(row, innerW, "…")
			if i == pp.sel {
				body = append(body, pickSelStyle.Render(truncate(row, innerW)))
			} else {
				body = append(body, pickBoxStyle.Render(truncate(row, innerW)))
			}
		}
	}
	if pp.errMsg != "" {
		body = append(body, "", treeOpWarnStyle.Render(pp.errMsg))
	}
	body = append(body, "", wkKeyStyle.Render("Enter")+" "+gitContextStyle.Render("open")+"   "+wkKeyStyle.Render("1-9")+" "+gitContextStyle.Render("quick open")+"   "+wkKeyStyle.Render("↑/↓")+" "+gitContextStyle.Render("navigate")+"   "+wkKeyStyle.Render("Esc")+" "+gitContextStyle.Render("cancel"))
	return placeCenteredModal(lines, renderModalBox(body, boxW), w)
}
