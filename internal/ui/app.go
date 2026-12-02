// Package ui is the Bubble Tea front end: file tree, editor and status bar.
package ui

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"vsgo/internal/buffer"
	"vsgo/internal/filetree"
	"vsgo/internal/highlight"
	"vsgo/internal/lsp"
)

type focus int

const (
	focusTree focus = iota
	focusEditor
)

var errDirty = errors.New("current file has unsaved changes")

// Model is the root Bubble Tea model. Pointer fields (tree, buf) are shared
// between copies, which is fine: Bubble Tea only keeps the latest copy.
type Model struct {
	root string
	tree *filetree.Tree

	treeSel, treeTop int

	buf      *buffer.Buffer
	cur      buffer.Pos
	top, lft int // editor scroll: first visible line, first visible column
	spans    [][]highlight.Span

	spansVersion int // buffer version the spans were computed for

	anchor        buffer.Pos // selection anchor; the cursor is the other end
	selecting     bool
	awaitingPaste bool // Ctrl+V asked the terminal for its clipboard
	clip          clipboard

	lsp        *lspManager
	bufKey     string // lsp.Canonical(buf.Path)
	lspSynced  bool   // didOpen sent for buf
	lspVersion int    // last buffer version the server has

	focus     focus
	status    string
	quitArmed bool

	width, height int
}

// NewModel opens root in the file tree.
func NewModel(root string) (Model, error) {
	tree, err := filetree.New(root)
	if err != nil {
		return Model{}, err
	}
	m := Model{root: tree.Root.Path, tree: tree, lsp: newLSPManager(tree.Root.Path), clip: systemClipboard{}, width: 80, height: 24}
	if mi, err := newMasonInstaller(); err == nil {
		m.lsp.installer = mi
	}
	return m, nil
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// Update implements tea.Model. After every message the open buffer is
// synced to its language server.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	m = next.(Model)
	if sync := m.syncLSP(); sync != nil {
		cmd = tea.Batch(cmd, sync)
	}
	return m, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, ok := m.lsp.handle(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scrollToCursor()
		return m, nil
	case highlightMsg:
		if m.buf != nil && msg.version == m.buf.Version {
			m.rehighlight()
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.PasteMsg:
		return m, m.paste(msg.Content)
	case tea.ClipboardMsg: // the terminal's answer to our OSC 52 read
		if !m.awaitingPaste {
			return m, nil // never insert clipboard content nobody asked for
		}
		m.awaitingPaste = false
		return m, m.paste(msg.Content)
	}
	return m, nil
}

// paste inserts text as one undo step that replaces any selection.
func (m *Model) paste(text string) tea.Cmd {
	if m.focus != focusEditor || m.buf == nil {
		return nil
	}
	edited := false
	m.buf.Atomic(func() {
		m.deleteSelection()
		edited = m.insertText(text)
	})
	m.scrollToCursor()
	if edited {
		return scheduleHighlight(m.buf.Version)
	}
	return nil
}

// OpenFile loads path into the editor and focuses it. It refuses while the
// current buffer has unsaved changes; the reason is put in the status bar.
func (m *Model) OpenFile(path string) error {
	if m.buf != nil && lsp.SamePath(m.buf.Path, path) {
		m.focus = focusEditor
		return nil
	}
	if m.buf != nil && m.buf.Dirty {
		m.status = "save first (Ctrl+S)"
		return errDirty
	}
	b, err := buffer.Load(path)
	if err != nil {
		if errors.Is(err, buffer.ErrBinary) {
			m.status = "binary file: " + filepath.Base(path)
		} else if errors.Is(err, buffer.ErrNotUTF8) {
			m.status = filepath.Base(path) + ": " + err.Error()
		} else {
			m.status = err.Error()
		}
		return err
	}
	m.buf = b
	m.bufKey = lsp.Canonical(path)
	m.lspSynced, m.lspVersion = false, 0
	m.cur = buffer.Pos{}
	m.clearSelection()
	m.top, m.lft = 0, 0
	m.rehighlight()
	m.focus = focusEditor
	m.status = ""
	return nil
}

func (m *Model) rehighlight() {
	m.spans = highlight.Highlight(m.buf.Path, m.buf.Text())
	m.spansVersion = m.buf.Version
}

// highlightDelay is how long typing must pause before the whole file is
// re-tokenized; meanwhile the previous spans stay on screen.
const highlightDelay = 150 * time.Millisecond

type highlightMsg struct{ version int }

func scheduleHighlight(version int) tea.Cmd {
	return tea.Tick(highlightDelay, func(time.Time) tea.Msg { return highlightMsg{version: version} })
}

func (m *Model) save() {
	if m.buf == nil {
		return
	}
	if err := m.buf.Save(); err != nil {
		m.status = "save failed: " + err.Error()
		return
	}
	m.status = "saved " + m.relPath(m.buf.Path)
	m.notifySaved()
}

func (m Model) relPath(p string) string {
	if r, err := filepath.Rel(m.root, p); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return p
}

// Layout ------------------------------------------------------------------

const maxTreeWidth = 30

func (m Model) treeWidth() int {
	if m.width >= 4*maxTreeWidth {
		return maxTreeWidth
	}
	return max(15, m.width/4)
}

func (m Model) editorWidth() int { return max(1, m.width-m.treeWidth()-1) } // 1 = separator
func (m Model) bodyHeight() int  { return max(1, m.height-1) }              // 1 = status bar

var separatorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))

// View implements tea.Model: the full-screen (alternate screen) layout.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	h := m.bodyHeight()
	treeLines := m.renderTree(h)
	editorLines := m.renderEditor(h)
	sep := separatorStyle.Render("│")
	var sb strings.Builder
	for i := 0; i < h; i++ {
		sb.WriteString(treeLines[i])
		sb.WriteString(sep)
		sb.WriteString(editorLines[i])
		sb.WriteByte('\n')
	}
	sb.WriteString(m.renderStatus())
	return sb.String()
}

// padRight pads or truncates s (which may contain ANSI codes) to w cells.
func padRight(s string, w int) string {
	n := lipgloss.Width(s)
	if n > w {
		return truncate(s, w)
	}
	return s + strings.Repeat(" ", w-n)
}

func truncate(s string, w int) string {
	var sb strings.Builder
	n := 0
	for _, r := range s {
		if isInvisible(r) {
			r = ' '
		}
		rw := runeCells(r)
		if n+rw > w {
			break
		}
		sb.WriteRune(r)
		n += rw
	}
	return sb.String() + strings.Repeat(" ", w-n)
}
