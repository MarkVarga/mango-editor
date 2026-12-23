package ui

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/config"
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

type moveItem struct {
	path  string
	name  string
	isDir bool
}

// treeOpModal is the modal prompt for file tree create, rename, move, and delete.
type treeOpModal struct {
	kind          treeOpKind
	dir           string // destination dir for create, or parent dir for rename
	targetPath    string // existing path for rename/move/delete
	targetName    string // display name for rename/move/delete
	isDir         bool
	hasDirty      bool
	markedTargets []moveItem // non-empty when moving multiple marked items
	dirs          []string   // workspace directory suggestions for Move Tab completion
	tabMatches    []string   // locked suggestion list while cycling with Tab/Shift+Tab
	suggIdx       int        // highlighted suggestion index in Move modal
	input         *renameBox
	errMsg        string
}

const (
	moveSuggestMaxRows = 5
	moveDirWalkLimit   = 2000
)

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

func (m Model) isTreeMarked(path string) bool {
	if len(m.treeMarked) == 0 {
		return false
	}
	_, ok := m.treeMarked[lsp.Canonical(path)]
	return ok
}

func (m *Model) clearTreeMarks() {
	m.treeMarked = nil
	m.status = "cleared marked items"
}

func (m *Model) toggleTreeMark(advance bool) {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	idx := min(max(0, m.treeSel), len(nodes)-1)
	n := nodes[idx]
	key := lsp.Canonical(n.Path)
	if m.treeMarked == nil {
		m.treeMarked = map[string]string{}
	}
	if _, exists := m.treeMarked[key]; exists {
		delete(m.treeMarked, key)
	} else {
		m.treeMarked[key] = n.Path
	}
	if advance && m.treeSel < len(nodes)-1 {
		m.treeSel++
		m.scrollTree()
	}
	if count := len(m.treeMarked); count == 0 {
		m.status = ""
	} else {
		noun := "item"
		if count != 1 {
			noun = "items"
		}
		m.status = fmt.Sprintf("%d %s marked · p place here · P root · m move · Esc clear", count, noun)
	}
}

// markedMoveItems returns existing marked files/folders sorted cleanly with
// descendants of any marked parent directory deduplicated.
func (m *Model) markedMoveItems() []moveItem {
	if len(m.treeMarked) == 0 {
		return nil
	}
	var raw []moveItem
	for k, p := range m.treeMarked {
		st, err := os.Stat(p)
		if err != nil {
			delete(m.treeMarked, k)
			continue
		}
		raw = append(raw, moveItem{
			path:  p,
			name:  filepath.Base(p),
			isDir: st.IsDir(),
		})
	}
	slices.SortFunc(raw, func(a, b moveItem) int {
		if len(a.path) != len(b.path) {
			if len(a.path) < len(b.path) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.path, b.path)
	})
	var out []moveItem
	for _, it := range raw {
		covered := false
		for _, prev := range out {
			if prev.isDir && pathMatchesOrInside(prev.path, it.path, true) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, it)
		}
	}
	return out
}

func skipMoveSuggestionDir(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", "node_modules":
		return true
	}
	return false
}

// collectMoveDirs scans workspace directories for Tab path suggestions in the
// Move modal, always including "." (workspace root) and excluding any source
// folders being moved (and their descendants).
func (m Model) collectMoveDirs(exclude []moveItem) []string {
	dirs := []string{"."}
	if m.tree == nil || m.tree.Root == nil {
		return dirs
	}
	root := m.tree.Root.Path
	count := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if lsp.SamePath(p, root) {
			return nil
		}
		if skipMoveSuggestionDir(d.Name()) {
			return filepath.SkipDir
		}
		for _, ex := range exclude {
			if ex.isDir && pathMatchesOrInside(ex.path, p, true) {
				return filepath.SkipDir
			}
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return nil
		}
		dirs = append(dirs, filepath.ToSlash(rel)+"/")
		count++
		if count >= moveDirWalkLimit {
			return fs.SkipAll
		}
		return nil
	})
	if len(dirs) > 1 {
		slices.Sort(dirs[1:])
	}
	return dirs
}

func (op *treeOpModal) moveSuggestions() []string {
	if op == nil || op.kind != treeOpMove || len(op.dirs) == 0 {
		return nil
	}
	if len(op.tabMatches) > 0 {
		return op.tabMatches
	}
	raw := ""
	if op.input != nil {
		raw = strings.TrimSpace(filepath.ToSlash(string(op.input.text)))
	}
	if op.input != nil && op.input.allSel || raw == "" {
		return op.dirs
	}
	q := strings.ToLower(raw)
	var exact, prefix, substr []string
	for _, d := range op.dirs {
		dl := strings.ToLower(d)
		switch {
		case dl == q || strings.TrimSuffix(dl, "/") == strings.TrimSuffix(q, "/"):
			exact = append(exact, d)
		case strings.HasPrefix(dl, q):
			prefix = append(prefix, d)
		case strings.Contains(dl, q):
			substr = append(substr, d)
		}
	}
	out := make([]string, 0, len(exact)+len(prefix)+len(substr))
	out = append(out, exact...)
	out = append(out, prefix...)
	out = append(out, substr...)
	return out
}

func (m *Model) openTreeMove() {
	marked := m.markedMoveItems()
	if len(marked) > 0 {
		m.awaitingPaste = false
		m.chordArmed = false
		m.hover = nil
		m.treeOp = &treeOpModal{
			kind:          treeOpMove,
			markedTargets: marked,
			dirs:          m.collectMoveDirs(marked),
			input:         newRenameBox(""),
		}
		return
	}
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	idx := min(max(0, m.treeSel), len(nodes)-1)
	n := nodes[idx]
	m.awaitingPaste = false
	m.chordArmed = false
	m.hover = nil
	single := []moveItem{{path: n.Path, name: n.Name, isDir: n.IsDir}}
	m.treeOp = &treeOpModal{
		kind:       treeOpMove,
		dir:        filepath.Dir(n.Path),
		targetPath: n.Path,
		targetName: n.Name,
		isDir:      n.IsDir,
		dirs:       m.collectMoveDirs(single),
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
	if op.kind == treeOpMove {
		sugg := op.moveSuggestions()
		switch stroke {
		case "down", "ctrl+n":
			if len(sugg) > 0 {
				op.suggIdx = (op.suggIdx + 1) % len(sugg)
				if len(op.tabMatches) > 0 {
					chosen := sugg[op.suggIdx]
					op.input.text = []rune(chosen)
					op.input.cur = len(op.input.text)
					op.input.allSel = false
				}
			}
			return nil
		case "up", "ctrl+p":
			if len(sugg) > 0 {
				op.suggIdx = (op.suggIdx - 1 + len(sugg)) % len(sugg)
				if len(op.tabMatches) > 0 {
					chosen := sugg[op.suggIdx]
					op.input.text = []rune(chosen)
					op.input.cur = len(op.input.text)
					op.input.allSel = false
				}
			}
			return nil
		case "tab", "shift+tab":
			if len(sugg) > 0 {
				if len(op.tabMatches) == 0 {
					op.tabMatches = append([]string(nil), sugg...)
				}
				if op.suggIdx < 0 || op.suggIdx >= len(sugg) {
					op.suggIdx = 0
				}
				cur := strings.TrimSpace(filepath.ToSlash(string(op.input.text)))
				if !op.input.allSel && cur == sugg[op.suggIdx] && len(sugg) > 1 {
					if stroke == "shift+tab" {
						op.suggIdx = (op.suggIdx - 1 + len(sugg)) % len(sugg)
					} else {
						op.suggIdx = (op.suggIdx + 1) % len(sugg)
					}
				}
				chosen := sugg[op.suggIdx]
				op.input.text = []rune(chosen)
				op.input.cur = len(op.input.text)
				op.input.allSel = false
			}
			return nil
		}
	}
	prevText := string(op.input.text)
	submit, cancel := op.input.key(stroke, text)
	if string(op.input.text) != prevText {
		op.tabMatches = nil
		op.suggIdx = 0
	}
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
	m.updateTabsForMove(op.targetPath, dest, op.isDir)
	delete(m.treeMarked, lsp.Canonical(op.targetPath))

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

func (m *Model) updateTabsForMove(srcPath, destPath string, isDir bool) {
	for _, t := range m.tabs {
		if lsp.SamePath(t.buf.Path, srcPath) {
			m.closeLSP(t)
			t.buf.Path = destPath
			t.ec = config.ResolveEditorConfig(destPath)
			t.bufKey = lsp.Canonical(destPath)
			t.lspSynced = false
			t.auxSynced = nil
			t.rehighlight()
		} else if isDir {
			if rel, ok := relDescendant(srcPath, t.buf.Path); ok {
				m.closeLSP(t)
				updated := filepath.Join(destPath, rel)
				t.buf.Path = updated
				t.ec = config.ResolveEditorConfig(updated)
				t.bufKey = lsp.Canonical(updated)
				t.lspSynced = false
				t.auxSynced = nil
				t.rehighlight()
			}
		}
	}
}

func (m Model) validateMoveTargetDir(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("destination folder cannot be empty")
	}
	norm := filepath.FromSlash(name)
	if filepath.IsAbs(norm) {
		return "", fmt.Errorf("path must be relative")
	}
	cleaned := filepath.Clean(norm)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes workspace")
	}
	if cleaned == "." {
		return m.tree.Root.Path, nil
	}
	destDir := filepath.Join(m.tree.Root.Path, cleaned)
	if !pathMatchesOrInside(m.tree.Root.Path, destDir, true) {
		return "", fmt.Errorf("path escapes workspace")
	}
	if st, err := os.Stat(destDir); err == nil && !st.IsDir() {
		return "", fmt.Errorf("destination is not a folder: %s", m.relPath(destDir))
	}
	return destDir, nil
}

func (m *Model) moveItemsToDir(items []moveItem, destDir string) error {
	if len(items) == 0 {
		return nil
	}
	type plannedMove struct {
		item moveItem
		dest string
	}
	var plan []plannedMove
	seenDest := map[string]bool{}
	for _, it := range items {
		dest := filepath.Join(destDir, it.name)
		if !pathMatchesOrInside(m.tree.Root.Path, dest, true) || lsp.SamePath(m.tree.Root.Path, dest) {
			return fmt.Errorf("path escapes workspace")
		}
		if it.isDir && pathMatchesOrInside(it.path, dest, true) && !lsp.SamePath(it.path, dest) {
			return fmt.Errorf("cannot move folder %q into itself", it.name)
		}
		if dest == it.path || lsp.SamePath(it.path, dest) {
			continue
		}
		dk := lsp.Canonical(dest)
		if seenDest[dk] {
			return fmt.Errorf("duplicate destination name: %s", it.name)
		}
		seenDest[dk] = true
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("already exists: %s", m.relPath(dest))
		}
		plan = append(plan, plannedMove{item: it, dest: dest})
	}
	if len(plan) == 0 {
		m.treeMarked = nil
		m.status = "already in destination folder"
		return nil
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	var lastDest string
	for _, p := range plan {
		if err := os.Rename(p.item.path, p.dest); err != nil {
			return err
		}
		m.updateTabsForMove(p.item.path, p.dest, p.item.isDir)
		lastDest = p.dest
	}
	m.treeMarked = nil
	_ = m.tree.Refresh()
	if lastDest != "" {
		if sel, ok := m.tree.Reveal(lastDest); ok {
			m.treeSel = sel
			m.scrollTree()
		}
	}
	if m.gitRoot != "" {
		m.gitDirty = true
	}
	dirLabel := filepath.ToSlash(m.relPath(destDir))
	if dirLabel == "." || dirLabel == "" {
		dirLabel = "root"
	} else {
		dirLabel += "/"
	}
	if len(plan) == 1 {
		m.status = fmt.Sprintf("moved %s to %s", plan[0].item.name, dirLabel)
	} else {
		m.status = fmt.Sprintf("moved %d items to %s", len(plan), dirLabel)
	}
	return nil
}

func (m *Model) placeMarkedInTree(destDir string) {
	items := m.markedMoveItems()
	if len(items) == 0 {
		m.status = "no items marked (press Space to mark)"
		return
	}
	if err := m.moveItemsToDir(items, destDir); err != nil {
		m.status = "move failed: " + err.Error()
	}
}

func (m *Model) execTreeMove() {
	op := m.treeOp
	if len(op.markedTargets) > 0 {
		destDir, err := m.validateMoveTargetDir(string(op.input.text))
		if err != nil {
			op.errMsg = err.Error()
			return
		}
		if err := m.moveItemsToDir(op.markedTargets, destDir); err != nil {
			op.errMsg = err.Error()
			return
		}
		m.treeOp = nil
		return
	}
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

	m.updateTabsForMove(op.targetPath, dest, op.isDir)
	delete(m.treeMarked, lsp.Canonical(op.targetPath))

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
	for k, p := range m.treeMarked {
		if pathMatchesOrInside(op.targetPath, p, op.isDir) {
			delete(m.treeMarked, k)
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
		if len(op.markedTargets) > 0 {
			title = fmt.Sprintf(" Move %d Marked Items ", len(op.markedTargets))
			names := make([]string, 0, min(3, len(op.markedTargets)))
			for i := 0; i < len(op.markedTargets) && i < 3; i++ {
				names = append(names, op.markedTargets[i].name)
			}
			summary := strings.Join(names, ", ")
			if len(op.markedTargets) > 3 {
				summary += fmt.Sprintf(" (+%d more)", len(op.markedTargets)-3)
			}
			body = append(body, " "+wkDimStyle.Render(summary))
		} else {
			title = " Move "
			body = append(body, " "+wkDimStyle.Render("from "+m.relPath(op.targetPath)))
		}
		foot = " Tab complete · ↑/↓ pick · Enter move · Esc cancel "
		body = append(body, " "+renderInputField(op.input, max(1, inner-2)))
		sugg := op.moveSuggestions()
		if len(sugg) > 0 {
			sel := max(0, min(op.suggIdx, len(sugg)-1))
			vis := min(moveSuggestMaxRows, len(sugg))
			start := 0
			if sel >= vis {
				start = sel - vis + 1
			}
			for i := start; i < start+vis; i++ {
				label := sugg[i]
				if label == "." {
					label = ".  (workspace root)"
				}
				if i == sel {
					row := " ▸ " + ansi.Truncate(label, max(1, inner-4), "…")
					body = append(body, pickSelStyle.Render(padRight(row, inner)))
				} else {
					row := "   " + ansi.Truncate(label, max(1, inner-4), "…")
					body = append(body, wkDimStyle.Render(row))
				}
			}
		} else {
			body = append(body, " "+wkDimStyle.Render("New path or folder (e.g. dir/ or . for root)"))
		}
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
