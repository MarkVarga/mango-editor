package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/git"
)

const (
	gitStatusPollInterval    = 10 * time.Second
	gitGutterSyncLineCeiling = 400
)

var (
	statusGitStyle    = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("215")).Bold(true)
	gitAddedStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("108"))
	gitModifiedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("215"))
	gitDeletedStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	gitUntrackedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("111"))
	gitIgnoredStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	gitContextStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
)

// gitStatusMsg delivers an async git repository status snapshot.
type gitStatusMsg struct {
	seq    int
	root   string
	status git.RepoStatus
	ok     bool
}

// gitHeadMsg delivers the committed HEAD lines for a single open buffer.
type gitHeadMsg struct {
	buf       *buffer.Buffer
	tracked   bool
	headLines []string
}

// initGitStatusCmd queries git status for m.root using the current m.gitSeq
// without mutating m (safe to call from Bubble Tea's value-receiver Init()).
func (m Model) initGitStatusCmd() tea.Cmd {
	return runGitStatusCmd(m.gitSeq, m.root, m.gitRoot)
}

// refreshGitStatusCmd starts an asynchronous git status query for m.root.
func (m *Model) refreshGitStatusCmd() tea.Cmd {
	if m.root == "" {
		return nil
	}
	m.gitSeq++
	m.gitStatusPending = true
	m.gitStatusLast = time.Now()
	return runGitStatusCmd(m.gitSeq, m.root, m.gitRoot)
}

// maybePollGitStatus runs a background git status refresh during periodic disk
// checks at most once per gitStatusPollInterval and never overlaps an in-flight
// git status subprocess.
func (m *Model) maybePollGitStatus() tea.Cmd {
	if m.root == "" || m.gitStatusPending {
		return nil
	}
	if !m.gitStatusLast.IsZero() && time.Since(m.gitStatusLast) < gitStatusPollInterval {
		return nil
	}
	return m.refreshGitStatusCmd()
}

func runGitStatusCmd(seq int, dir, knownRoot string) tea.Cmd {
	if dir == "" {
		return nil
	}
	return func() tea.Msg {
		ctx := context.Background()
		root := knownRoot
		if root == "" {
			r, err := git.DetectRoot(ctx, dir)
			if err != nil {
				return gitStatusMsg{seq: seq, ok: false}
			}
			root = r
		}
		st, err := git.Status(ctx, root)
		if err != nil {
			return gitStatusMsg{seq: seq, root: root, ok: false}
		}
		return gitStatusMsg{seq: seq, root: root, status: st, ok: true}
	}
}

// applyGitStatus applies an incoming status snapshot, invalidating cached HEAD
// contents on open tabs if the repository's HEAD commit changed.
func (m *Model) applyGitStatus(msg gitStatusMsg) {
	if msg.seq < m.gitSeq {
		return
	}
	m.gitSeq = msg.seq
	m.gitStatusPending = false
	m.gitStatusLast = time.Now()
	if !msg.ok {
		if msg.root == "" {
			m.gitRoot = ""
			m.gitRootCanon = ""
			m.gitStatus = git.RepoStatus{}
		}
		return
	}
	headChanged := m.gitStatus.OID != "" && msg.status.OID != "" && m.gitStatus.OID != msg.status.OID
	branchChanged := m.gitStatus.Branch != "" && msg.status.Branch != "" && m.gitStatus.Branch != msg.status.Branch
	if m.gitRoot != msg.root || m.gitRootCanon == "" {
		m.gitRootCanon = git.CanonicalPath(msg.root)
	}
	m.gitRoot = msg.root
	m.gitStatus = msg.status
	if headChanged || branchChanged {
		for _, t := range m.tabs {
			t.gitHeadLoaded = false
			t.gitHeadPending = false
		}
	}
}

// gitRelPath converts path to a slash-separated path relative to m.gitRoot
// without calling filepath.EvalSymlinks on every frame when path lies under
// the already-canonicalized workspace tree root.
func (m Model) gitRelPath(path string) (string, bool) {
	if m.gitRoot == "" || path == "" {
		return "", false
	}
	if m.gitRootCanon != "" && m.tree != nil && m.tree.Root != nil && m.treeRootCanon != "" {
		treeRoot := m.tree.Root.Path
		if mapped, ok := remapPrefix(path, treeRoot, m.treeRootCanon); ok {
			if rel, ok := relFromCanon(m.gitRootCanon, mapped); ok {
				return rel, true
			}
		}
	}
	return git.RelPath(m.gitRoot, path)
}

func remapPrefix(path, oldRoot, newRoot string) (string, bool) {
	if path == oldRoot {
		return newRoot, true
	}
	sep := string(filepath.Separator)
	prefix := oldRoot
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		if len(path) >= len(prefix) && strings.EqualFold(path[:len(prefix)], prefix) {
			return filepath.Join(newRoot, path[len(prefix):]), true
		}
		return "", false
	}
	if strings.HasPrefix(path, prefix) {
		return filepath.Join(newRoot, path[len(prefix):]), true
	}
	return "", false
}

func relFromCanon(canonRoot, canonPath string) (string, bool) {
	rel, err := filepath.Rel(canonRoot, canonPath)
	if err != nil && runtime.GOOS == "windows" {
		if r2, ok := remapPrefix(canonPath, canonRoot, ""); ok {
			rel, err = r2, nil
		}
	}
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

// syncGit dispatches any pending git status refresh or per-tab HEAD fetch.
func (m *Model) syncGit() tea.Cmd {
	var cmds []tea.Cmd
	if m.gitDirty {
		m.gitDirty = false
		if cmd := m.refreshGitStatusCmd(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if m.gitRoot != "" && m.buf != nil && !m.tab.gitHeadLoaded && !m.tab.gitHeadPending {
		if rel, ok := m.gitRelPath(m.buf.Path); ok {
			m.tab.gitHeadPending = true
			root := m.gitRoot
			b := m.buf
			cmds = append(cmds, func() tea.Msg {
				headText, tracked, _ := git.HeadFile(context.Background(), root, rel)
				var lines []string
				if tracked {
					lines = git.SplitLines(headText)
				}
				return gitHeadMsg{buf: b, tracked: tracked, headLines: lines}
			})
		} else {
			m.tab.gitHeadLoaded = true
		}
	}
	if m.buf != nil && m.tab.gitTracked && m.tab.gitGutterVersion != m.buf.Version {
		// Small files update gutter synchronously on every edit; larger files
		// defer to the 150ms highlightMsg pause so typing stays stutter-free.
		if m.buf.LineCount() <= gitGutterSyncLineCeiling || m.tab.gitGutterVersion == 0 {
			m.tab.recomputeGitGutter()
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// applyGitHead stores HEAD lines on the matching tab and updates its gutter diff.
func (m *Model) applyGitHead(msg gitHeadMsg) {
	for _, t := range m.tabs {
		if t.buf == msg.buf {
			t.gitHeadPending = false
			t.gitHeadLoaded = true
			t.gitTracked = msg.tracked
			t.gitHeadLines = msg.headLines
			t.recomputeGitGutter()
			return
		}
	}
}

// recomputeGitGutter recalculates per-line gutter diff markers against cached HEAD lines.
func (t *tab) recomputeGitGutter() {
	if !t.gitTracked || t.buf == nil {
		t.gitGutter = nil
		return
	}
	n := t.buf.LineCount()
	cur := make([]string, n)
	for i := 0; i < n; i++ {
		cur[i] = string(t.buf.Line(i))
	}
	t.gitGutter = git.ComputeGutter(t.gitHeadLines, cur)
	t.gitGutterVersion = t.buf.Version
}

// gitBranchLabel formats the status bar branch indicator (e.g. "⎇ main ↑1").
func (m Model) gitBranchLabel() string {
	if m.gitRoot == "" || m.gitStatus.Branch == "" {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(" ⎇ ")
	sb.WriteString(m.gitStatus.Branch)
	if m.gitStatus.Ahead > 0 {
		sb.WriteString(fmt.Sprintf(" ↑%d", m.gitStatus.Ahead))
	}
	if m.gitStatus.Behind > 0 {
		sb.WriteString(fmt.Sprintf(" ↓%d", m.gitStatus.Behind))
	}
	sb.WriteByte(' ')
	return sb.String()
}

// gitStateStyle returns the themed foreground style for a Git FileState.
func gitStateStyle(st git.FileState, bg lipgloss.Style) lipgloss.Style {
	b := bg.GetBackground()
	switch st {
	case git.StateAdded:
		return gitAddedStyle.Background(b)
	case git.StateModified, git.StateRenamed:
		return gitModifiedStyle.Background(b)
	case git.StateDeleted, git.StateConflict:
		return gitDeletedStyle.Background(b)
	case git.StateUntracked:
		return gitUntrackedStyle.Background(b)
	case git.StateIgnored:
		return gitIgnoredStyle.Background(b)
	default:
		return bg
	}
}

// gitGutterMark renders the 1-cell Git diff sign between the line number and code.
func (m Model) gitGutterMark(line int, isCurLine bool) string {
	bg := editorBgStyle
	if isCurLine {
		bg = activeLineStyle
	}
	if m.tab == nil || len(m.tab.gitGutter) == 0 {
		return bg.Render(" ")
	}
	ch, ok := m.tab.gitGutter[line]
	if !ok {
		return bg.Render(" ")
	}
	b := bg.GetBackground()
	switch ch {
	case git.LineAdded:
		return gitAddedStyle.Background(b).Render("│")
	case git.LineModified:
		return gitModifiedStyle.Background(b).Render("│")
	case git.LineDeleted:
		return gitDeletedStyle.Background(b).Render("▾")
	default:
		return bg.Render(" ")
	}
}
