package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

type treeOpKind int

const (
	treeOpNewFile treeOpKind = iota
	treeOpNewDir
	treeOpRename
	treeOpMove
	treeOpDelete
)

// treeOpModal is the modal prompt for file tree create, rename, and delete.
type treeOpModal struct {
	kind       treeOpKind
	dir        string // destination dir for create, or parent dir for rename
	targetPath string // existing path for rename/delete
	targetName string // display name for rename/delete
	isDir      bool
	hasDirty   bool
	input      *renameBox
	errMsg     string
}

var treeOpWarnStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("203"))

func (m *Model) treeTargetDir() string {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return m.tree.Root.Path
	}
	idx := min(max(0, m.treeSel), len(nodes)-1)
	n := nodes[idx]
	if n.IsDir {
		return n.Path
	}
	return filepath.Dir(n.Path)
}

func (m *Model) openTreeNew(isDir bool) {
	m.awaitingPaste = false
	m.chordArmed = false
	m.hover = nil
	kind := treeOpNewFile
	if isDir {
		kind = treeOpNewDir
	}
	m.treeOp = &treeOpModal{
		kind:  kind,
		dir:   m.treeTargetDir(),
		isDir: isDir,
		input: newRenameBox(""),
	}
}

func (m *Model) openTreeRename() {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	idx := min(max(0, m.treeSel), len(nodes)-1)
	n := nodes[idx]
	m.awaitingPaste = false
	m.chordArmed = false
	m.hover = nil
	m.treeOp = &treeOpModal{
		kind:       treeOpRename,
		dir:        filepath.Dir(n.Path),
		targetPath: n.Path,
		targetName: n.Name,
		isDir:      n.IsDir,
		input:      newRenameBox(n.Name),
	}
}

func (m *Model) openTreeMove() {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	idx := min(max(0, m.treeSel), len(nodes)-1)
	n := nodes[idx]
	m.awaitingPaste = false
	m.chordArmed = false
	m.hover = nil
	m.treeOp = &treeOpModal{
		kind:       treeOpMove,
		dir:        filepath.Dir(n.Path),
		targetPath: n.Path,
		targetName: n.Name,
		isDir:      n.IsDir,
		input:      newRenameBox(filepath.ToSlash(m.relPath(n.Path))),
	}
}

func (m *Model) openTreeDelete() {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	idx := min(max(0, m.treeSel), len(nodes)-1)
	n := nodes[idx]
	m.awaitingPaste = false
	m.chordArmed = false
	m.hover = nil
	dirty := false
	for _, t := range m.tabs {
		if t.buf.Dirty && pathMatchesOrInside(n.Path, t.buf.Path, n.IsDir) {
			dirty = true
			break
		}
	}
	m.treeOp = &treeOpModal{
		kind:       treeOpDelete,
		dir:        filepath.Dir(n.Path),
		targetPath: n.Path,
		targetName: n.Name,
		isDir:      n.IsDir,
		hasDirty:   dirty,
	}
}

// pathMatchesOrInside reports whether p equals base or (when baseIsDir) is a
// descendant of base, using OS-appropriate case sensitivity.
func pathMatchesOrInside(base, p string, baseIsDir bool) bool {
	if lsp.SamePath(base, p) {
		return true
	}
	if !baseIsDir {
		return false
	}
	_, ok := relDescendant(base, p)
	return ok
}

// relDescendant returns the relative path from dir to p if p is strictly inside
// dir (respecting case-insensitivity on Windows and macOS).
func relDescendant(dir, p string) (string, bool) {
	dirAbs := filepath.Clean(dir)
	pAbs := filepath.Clean(p)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		dLow := strings.ToLower(dirAbs)
		pLow := strings.ToLower(pAbs)
		prefix := dLow + string(filepath.Separator)
		if !strings.HasPrefix(pLow, prefix) {
			return "", false
		}
		return pAbs[len(dirAbs)+1:], true
	}
	rel, err := filepath.Rel(dirAbs, pAbs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func (m *Model) handleTreeOpKey(stroke, text string) tea.Cmd {
	op := m.treeOp
	if op == nil {
		return nil
	}
	if op.kind == treeOpDelete {
		switch stroke {
		case "esc", "n", "N":
			m.treeOp = nil
		case "enter", "y", "Y":
			m.execTreeDelete()
		}
		return nil
	}
	op.errMsg = ""
	submit, cancel := op.input.key(stroke, text)
	if cancel {
		m.treeOp = nil
		return nil
	}
	if submit {
		switch op.kind {
		case treeOpNewFile, treeOpNewDir:
			m.execTreeCreate()
		case treeOpRename:
			m.execTreeRename()
		case treeOpMove:
			m.execTreeMove()
		}
	}
	return nil
}

// validateRelativeName validates a user-entered relative path for new file/dir
// and returns the cleaned destination path inside m.tree.Root.Path.
func (m Model) validateCreatePath(dir, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("name cannot be empty")
	}
	// Normalize forward slashes on all platforms.
	name = filepath.FromSlash(name)
	if filepath.IsAbs(name) {
		return "", fmt.Errorf("path must be relative")
	}
	cleaned := filepath.Clean(name)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid path")
	}
	dest := filepath.Join(dir, cleaned)
	if !pathMatchesOrInside(m.tree.Root.Path, dest, true) || lsp.SamePath(m.tree.Root.Path, dest) {
		return "", fmt.Errorf("path escapes workspace")
	}
	return dest, nil
}

func (m *Model) execTreeCreate() {
	op := m.treeOp
	dest, err := m.validateCreatePath(op.dir, string(op.input.text))
	if err != nil {
		op.errMsg = err.Error()
		return
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		op.errMsg = "already exists: " + filepath.Base(dest)
		return
	}
	if op.kind == treeOpNewDir {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			op.errMsg = err.Error()
			return
		}
		m.treeOp = nil
		_ = m.tree.Refresh()
		if sel, ok := m.tree.Reveal(dest); ok {
			m.treeSel = sel
			m.scrollTree()
		}
		m.status = "created folder " + m.relPath(dest)
		return
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		op.errMsg = err.Error()
		return
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		op.errMsg = err.Error()
		return
	}
	_ = f.Close()

	m.treeOp = nil
	_ = m.tree.Refresh()
	if sel, ok := m.tree.Reveal(dest); ok {
		m.treeSel = sel
		m.scrollTree()
	}
	if err := m.OpenFile(dest); err == nil {
		m.status = "created " + m.relPath(dest)
	}
}

func (m *Model) execTreeRename() {
	op := m.treeOp
	newName := strings.TrimSpace(string(op.input.text))
	if newName == "" {
		op.errMsg = "name cannot be empty"
		return
	}
	if newName == "." || newName == ".." || strings.ContainsAny(newName, `/\`) {
		op.errMsg = "invalid name"
		return
	}
	dest := filepath.Join(op.dir, newName)
	if dest == op.targetPath {
		m.treeOp = nil
		return
	}
	// Block overwriting another file, but allow case-only renames on case-insensitive FS.
	if !lsp.SamePath(op.targetPath, dest) {
		if _, err := os.Stat(dest); err == nil {
			op.errMsg = "already exists: " + newName
			return
		}
	}
	if err := os.Rename(op.targetPath, dest); err != nil {
		op.errMsg = err.Error()
		return
	}

	// Update any open tabs pointing to the renamed file or inside the renamed folder.
	for _, t := range m.tabs {
		if lsp.SamePath(t.buf.Path, op.targetPath) {
			m.closeLSP(t)
			t.buf.Path = dest
			t.bufKey = lsp.Canonical(dest)
			t.lspSynced = false
			t.auxSynced = nil
			t.rehighlight()
		} else if op.isDir {
			if rel, ok := relDescendant(op.targetPath, t.buf.Path); ok {
				m.closeLSP(t)
				updated := filepath.Join(dest, rel)
				t.buf.Path = updated
				t.bufKey = lsp.Canonical(updated)
				t.lspSynced = false
				t.auxSynced = nil
			}
		}
	}

	m.treeOp = nil
	_ = m.tree.Refresh()
	if sel, ok := m.tree.Reveal(dest); ok {
		m.treeSel = sel
		m.scrollTree()
	}
	if m.gitRoot != "" {
		m.gitDirty = true
	}
	m.status = "renamed to " + newName
}

// validateMoveDest resolves a workspace-relative destination path or directory
// for moving op.targetPath inside m.tree.Root.Path.
func (m Model) validateMoveDest(op *treeOpModal, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("destination cannot be empty")
	}
	intoDir := strings.HasSuffix(name, "/") || strings.HasSuffix(name, "\\")
	norm := filepath.FromSlash(name)
	if filepath.IsAbs(norm) {
		return "", fmt.Errorf("path must be relative")
	}
	cleaned := filepath.Clean(norm)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes workspace")
	}
	var dest string
	if cleaned == "." {
		dest = filepath.Join(m.tree.Root.Path, op.targetName)
	} else {
		dest = filepath.Join(m.tree.Root.Path, cleaned)
		if intoDir {
			dest = filepath.Join(dest, op.targetName)
		} else if st, err := os.Stat(dest); err == nil && st.IsDir() && !lsp.SamePath(dest, op.targetPath) {
			dest = filepath.Join(dest, op.targetName)
		}
	}
	if !pathMatchesOrInside(m.tree.Root.Path, dest, true) || lsp.SamePath(m.tree.Root.Path, dest) {
		return "", fmt.Errorf("path escapes workspace")
	}
	if op.isDir && pathMatchesOrInside(op.targetPath, dest, true) && !lsp.SamePath(op.targetPath, dest) {
		return "", fmt.Errorf("cannot move folder into itself")
	}
	return dest, nil
}

func (m *Model) execTreeMove() {
	op := m.treeOp
	dest, err := m.validateMoveDest(op, string(op.input.text))
	if err != nil {
		op.errMsg = err.Error()
		return
	}
	if dest == op.targetPath {
		m.treeOp = nil
		return
	}
	// Block overwriting another file, but allow case-only renames on case-insensitive FS.
	if !lsp.SamePath(op.targetPath, dest) {
		if _, err := os.Stat(dest); err == nil {
			op.errMsg = "already exists: " + m.relPath(dest)
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		op.errMsg = err.Error()
		return
	}
	if err := os.Rename(op.targetPath, dest); err != nil {
		op.errMsg = err.Error()
		return
	}

	// Update any open tabs pointing to the moved file or inside the moved folder.
	for _, t := range m.tabs {
		if lsp.SamePath(t.buf.Path, op.targetPath) {
			m.closeLSP(t)
			t.buf.Path = dest
			t.bufKey = lsp.Canonical(dest)
			t.lspSynced = false
			t.auxSynced = nil
			t.rehighlight()
		} else if op.isDir {
			if rel, ok := relDescendant(op.targetPath, t.buf.Path); ok {
				m.closeLSP(t)
				updated := filepath.Join(dest, rel)
				t.buf.Path = updated
				t.bufKey = lsp.Canonical(updated)
				t.lspSynced = false
				t.auxSynced = nil
				t.rehighlight()
			}
		}
	}

	m.treeOp = nil
	_ = m.tree.Refresh()
	if sel, ok := m.tree.Reveal(dest); ok {
		m.treeSel = sel
		m.scrollTree()
	}
	if m.gitRoot != "" {
		m.gitDirty = true
	}
	m.status = "moved to " + m.relPath(dest)
}

func (m *Model) execTreeDelete() {
	op := m.treeOp
	var err error
	if op.isDir {
		err = os.RemoveAll(op.targetPath)
	} else {
		err = os.Remove(op.targetPath)
	}
	if err != nil {
		op.errMsg = err.Error()
		return
	}

	// Close any open tabs whose file was deleted (iterate backwards for safe removal).
	for i := len(m.tabs) - 1; i >= 0; i-- {
		if pathMatchesOrInside(op.targetPath, m.tabs[i].buf.Path, op.isDir) {
			m.closeTab(i)
		}
	}

	deletedName := op.targetName
	m.treeOp = nil
	_ = m.tree.Refresh()
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		m.treeSel = 0
		m.treeTop = 0
	} else {
		m.treeSel = min(m.treeSel, len(nodes)-1)
		m.scrollTree()
	}
	m.focus = focusTree
	m.status = "deleted " + deletedName
}

// overlayTreeOp draws the centered modal for file tree create/rename/delete.
func (m Model) overlayTreeOp(lines []string, w int) []string {
	op := m.treeOp
	if op == nil || w < 14 || len(lines) < 4 {
		return lines
	}
	inner := max(12, min(58, w-2))

	var title, foot string
	var body []string

	switch op.kind {
	case treeOpNewFile:
		dirLabel := m.relPath(op.dir)
		if dirLabel == "." || dirLabel == "" {
			dirLabel = filepath.Base(m.tree.Root.Path) + "/"
		} else {
			dirLabel += "/"
		}
		title = " New File "
		foot = " Enter create · Esc cancel "
		body = append(body, " "+wkDimStyle.Render("in "+dirLabel))
		body = append(body, " "+renderInputField(op.input, max(1, inner-2)))
	case treeOpNewDir:
		dirLabel := m.relPath(op.dir)
		if dirLabel == "." || dirLabel == "" {
			dirLabel = filepath.Base(m.tree.Root.Path) + "/"
		} else {
			dirLabel += "/"
		}
		title = " New Folder "
		foot = " Enter create · Esc cancel "
		body = append(body, " "+wkDimStyle.Render("in "+dirLabel))
		body = append(body, " "+renderInputField(op.input, max(1, inner-2)))
	case treeOpRename:
		title = " Rename "
		foot = " Enter rename · Esc cancel "
		body = append(body, " "+wkDimStyle.Render(m.relPath(op.targetPath)))
		body = append(body, " "+renderInputField(op.input, max(1, inner-2)))
	case treeOpMove:
		title = " Move "
		foot = " Enter move · Esc cancel "
		body = append(body, " "+wkDimStyle.Render("from "+m.relPath(op.targetPath)))
		body = append(body, " "+renderInputField(op.input, max(1, inner-2)))
		body = append(body, " "+wkDimStyle.Render("Destination path or folder (e.g. dir/ or . for root)"))
	case treeOpDelete:
		title = " Delete "
		foot = " y / Enter delete · n / Esc cancel "
		if op.isDir {
			body = append(body, fmt.Sprintf(" Delete folder %q and all its contents?", op.targetName))
		} else {
			body = append(body, fmt.Sprintf(" Delete file %q?", op.targetName))
		}
		if op.hasDirty {
			body = append(body, " "+treeOpWarnStyle.Render("Warning: unsaved changes in open tab(s) will be lost!"))
		}
	}
	if op.errMsg != "" {
		body = append(body, " "+treeOpWarnStyle.Render(op.errMsg))
	}

	maxBody := max(1, len(lines)-2)
	if len(body) > maxBody {
		body = body[:maxBody]
	}
	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))

	bw := ansi.StringWidth(box[0])
	col := max(0, (w-bw)/2)
	startRow := max(0, (len(lines)-len(box))/2)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := startRow + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", col-ansi.StringWidth(left))
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(ansi.Truncate(left+b+right, w, ""), w)
	}
	return out
}

func renderInputField(r *renameBox, width int) string {
	if r == nil {
		return ""
	}
	if r.allSel && len(r.text) > 0 {
		return renameSelStyle.Render(ansi.Truncate(string(r.text), width, ""))
	}
	var sb strings.Builder
	for i, ch := range r.text {
		if i == r.cur {
			sb.WriteString(renameCurStyle.Render(string(ch)))
		} else {
			sb.WriteRune(ch)
		}
	}
	if r.cur >= len(r.text) {
		sb.WriteString(renameCurStyle.Render(" "))
	}
	return ansi.Truncate(sb.String(), width, "")
}
