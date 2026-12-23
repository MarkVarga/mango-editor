package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/git"
)

// gitRowKind identifies what a row in the Magit-lite status view represents.
type gitRowKind int

const (
	gitRowSection gitRowKind = iota
	gitRowFile
	gitRowHunk
	gitRowDiffLine
	gitRowCommit
)

type gitSectionID string

const (
	secUntracked gitSectionID = "untracked"
	secUnstaged  gitSectionID = "unstaged"
	secStaged    gitSectionID = "staged"
	secCommits   gitSectionID = "commits"
)

type gitRow struct {
	kind        gitRowKind
	section     gitSectionID
	label       string
	path        string // repo-relative path for file/hunk/diffLine rows
	staged      bool
	untracked   bool
	statusChar  byte
	hunkIdx     int
	hunkStart   int // 1-based new start line for jumping to editor
	diffLineIdx int // 0-based index within Hunk.Lines for gitRowDiffLine
	diffLine    string
	commitHash  string
	commitMeta  string
}

type gitDiscardTarget struct {
	path          string
	untracked     bool
	isHunk        bool
	hunkIdx       int
	selectedLines map[int]bool // non-nil when discarding specific lines within a hunk
	fd            git.FileDiff
}

type gitCommitModal struct {
	amend bool
	input *renameBox
	err   string
}

type gitBranchModal struct {
	branches []git.BranchInfo
	sel      int
	creating bool
	createIn *renameBox
	err      string
}

type gitStashModal struct {
	entries []git.StashEntry
	sel     int
	pushing bool
	pushIn  *renameBox
	err     string
}

type gitStashesMsg struct {
	entries []git.StashEntry
	err     error
}

type gitCommitViewer struct {
	hash  string
	lines []string
	top   int
}

// gitWorkspace holds all interactive state for the dedicated Git workspace tab.
type gitWorkspace struct {
	sel       int
	top       int
	selActive bool // visual line-selection mode inside a hunk (v / Space)
	selAnchor int  // starting row index of visual line selection

	collapsed     map[gitSectionID]bool
	expandedFiles map[string]bool         // key: "u:<path>" or "s:<path>"
	collapsedHunk map[string]bool         // key: "u:<path>#<idx>" or "s:<path>#<idx>"
	diffs         map[string]git.FileDiff // cached FileDiff per expanded file key
	commits       []git.CommitInfo

	discard *gitDiscardTarget
	commit  *gitCommitModal
	branch  *gitBranchModal
	stash   *gitStashModal
	viewer  *gitCommitViewer
	busyMsg string
}

func newGitWorkspace() *gitWorkspace {
	return &gitWorkspace{
		collapsed:     make(map[gitSectionID]bool),
		expandedFiles: make(map[string]bool),
		collapsedHunk: make(map[string]bool),
		diffs:         make(map[string]git.FileDiff),
	}
}

func diffKey(staged bool, relPath string) string {
	if staged {
		return "s:" + relPath
	}
	return "u:" + relPath
}

func hunkKey(staged bool, relPath string, idx int) string {
	return fmt.Sprintf("%s#%d", diffKey(staged, relPath), idx)
}

// Async messages for the Git workspace ------------------------------------

type gitCommitsMsg struct {
	commits []git.CommitInfo
}

type gitFileDiffMsg struct {
	key  string
	diff git.FileDiff
	err  error
}

type gitOpDoneMsg struct {
	status string
	err    error
}

type gitBranchesMsg struct {
	branches []git.BranchInfo
	err      error
}

type gitCommitShowMsg struct {
	hash string
	text string
	err  error
}

// Commands ----------------------------------------------------------------

func (m *Model) refreshGitWorkspace() tea.Cmd {
	if m.gitView == nil {
		m.gitView = newGitWorkspace()
	}
	var cmds []tea.Cmd
	if cmd := m.refreshGitStatusCmd(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if m.gitRoot != "" {
		root := m.gitRoot
		cmds = append(cmds, func() tea.Msg {
			commits, _ := git.RecentCommits(context.Background(), root, 15)
			return gitCommitsMsg{commits: commits}
		})
		for key, expanded := range m.gitView.expandedFiles {
			if !expanded {
				continue
			}
			staged := strings.HasPrefix(key, "s:")
			rel := strings.TrimPrefix(strings.TrimPrefix(key, "s:"), "u:")
			cmds = append(cmds, fetchFileDiffCmd(root, rel, staged))
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

func fetchFileDiffCmd(repoRoot, relPath string, staged bool) tea.Cmd {
	key := diffKey(staged, relPath)
	return func() tea.Msg {
		fd, err := git.DiffFile(context.Background(), repoRoot, relPath, staged)
		return gitFileDiffMsg{key: key, diff: fd, err: err}
	}
}

func (m *Model) applyGitCommits(msg gitCommitsMsg) {
	if m.gitView == nil {
		m.gitView = newGitWorkspace()
	}
	m.gitView.commits = msg.commits
}

func (m *Model) applyGitFileDiff(msg gitFileDiffMsg) {
	if m.gitView == nil {
		return
	}
	if msg.err == nil {
		m.gitView.diffs[msg.key] = msg.diff
	}
}

func (m *Model) applyGitOpDone(msg gitOpDoneMsg) tea.Cmd {
	if m.gitView != nil {
		m.gitView.busyMsg = ""
	}
	if msg.err != nil {
		m.status = "git: " + msg.err.Error()
	} else if msg.status != "" {
		m.status = msg.status
	}
	return m.refreshGitWorkspace()
}

func (m *Model) applyGitBranches(msg gitBranchesMsg) {
	if m.gitView == nil {
		m.gitView = newGitWorkspace()
	}
	if msg.err != nil {
		m.status = "git branch: " + msg.err.Error()
		return
	}
	sel := 0
	for i, b := range msg.branches {
		if b.Current {
			sel = i
			break
		}
	}
	m.gitView.branch = &gitBranchModal{branches: msg.branches, sel: sel}
}

func (m *Model) applyGitCommitShow(msg gitCommitShowMsg) {
	if m.gitView == nil {
		return
	}
	if msg.err != nil {
		m.status = "git show: " + msg.err.Error()
		return
	}
	lines := strings.Split(strings.ReplaceAll(msg.text, "\r\n", "\n"), "\n")
	m.gitView.viewer = &gitCommitViewer{hash: msg.hash, lines: lines}
}

// Row construction --------------------------------------------------------

func (m Model) gitRows() []gitRow {
	if m.gitView == nil || m.gitRoot == "" {
		return nil
	}
	gv := m.gitView

	var untracked, unstaged, staged []git.FileStatus
	for _, fs := range m.gitStatus.Files {
		if fs.Index == '?' && fs.Worktree == '?' {
			untracked = append(untracked, fs)
			continue
		}
		if fs.Index != '.' && fs.Index != ' ' && fs.Index != '!' {
			staged = append(staged, fs)
		}
		if fs.Worktree != '.' && fs.Worktree != ' ' && fs.Worktree != '!' {
			unstaged = append(unstaged, fs)
		}
	}
	sortFiles := func(s []git.FileStatus) {
		sort.Slice(s, func(i, j int) bool { return s[i].Path < s[j].Path })
	}
	sortFiles(untracked)
	sortFiles(unstaged)
	sortFiles(staged)

	var rows []gitRow

	appendDiffRows := func(sec gitSectionID, fs git.FileStatus, isStaged bool) {
		key := diffKey(isStaged, fs.Path)
		if !gv.expandedFiles[key] {
			return
		}
		fd, ok := gv.diffs[key]
		if !ok {
			rows = append(rows, gitRow{kind: gitRowDiffLine, section: sec, path: fs.Path, staged: isStaged, diffLine: "  (loading diff...)"})
			return
		}
		if fd.Binary {
			rows = append(rows, gitRow{kind: gitRowDiffLine, section: sec, path: fs.Path, staged: isStaged, diffLine: "  (binary file changed)"})
			return
		}
		if len(fd.Hunks) == 0 {
			rows = append(rows, gitRow{kind: gitRowDiffLine, section: sec, path: fs.Path, staged: isStaged, diffLine: "  (no text diff)"})
			return
		}
		for hi, hk := range fd.Hunks {
			rows = append(rows, gitRow{
				kind:      gitRowHunk,
				section:   sec,
				label:     hk.Header,
				path:      fs.Path,
				staged:    isStaged,
				hunkIdx:   hi,
				hunkStart: hk.NewStart,
			})
			if !gv.collapsedHunk[hunkKey(isStaged, fs.Path, hi)] {
				for li, dl := range hk.Lines {
					rows = append(rows, gitRow{
						kind:        gitRowDiffLine,
						section:     sec,
						path:        fs.Path,
						staged:      isStaged,
						hunkIdx:     hi,
						hunkStart:   hk.NewStart,
						diffLineIdx: li,
						diffLine:    dl,
					})
				}
			}
		}
	}

	if len(untracked) > 0 {
		rows = append(rows, gitRow{kind: gitRowSection, section: secUntracked, label: fmt.Sprintf("Untracked files (%d)", len(untracked))})
		if !gv.collapsed[secUntracked] {
			for _, fs := range untracked {
				rows = append(rows, gitRow{
					kind:       gitRowFile,
					section:    secUntracked,
					path:       fs.Path,
					untracked:  true,
					statusChar: '?',
				})
			}
		}
	}

	if len(unstaged) > 0 {
		rows = append(rows, gitRow{kind: gitRowSection, section: secUnstaged, label: fmt.Sprintf("Unstaged changes (%d)", len(unstaged))})
		if !gv.collapsed[secUnstaged] {
			for _, fs := range unstaged {
				rows = append(rows, gitRow{
					kind:       gitRowFile,
					section:    secUnstaged,
					path:       fs.Path,
					staged:     false,
					statusChar: fs.Worktree,
				})
				appendDiffRows(secUnstaged, fs, false)
			}
		}
	}

	if len(staged) > 0 {
		rows = append(rows, gitRow{kind: gitRowSection, section: secStaged, label: fmt.Sprintf("Staged changes (%d)", len(staged))})
		if !gv.collapsed[secStaged] {
			for _, fs := range staged {
				rows = append(rows, gitRow{
					kind:       gitRowFile,
					section:    secStaged,
					path:       fs.Path,
					staged:     true,
					statusChar: fs.Index,
				})
				appendDiffRows(secStaged, fs, true)
			}
		}
	}

	if len(gv.commits) > 0 {
		rows = append(rows, gitRow{kind: gitRowSection, section: secCommits, label: fmt.Sprintf("Recent commits (%d)", len(gv.commits))})
		if !gv.collapsed[secCommits] {
			for _, c := range gv.commits {
				rows = append(rows, gitRow{
					kind:       gitRowCommit,
					section:    secCommits,
					commitHash: c.Hash,
					label:      c.Subject,
					commitMeta: c.RelDate + " · " + c.Author,
				})
			}
		}
	}

	return rows
}

func (m *Model) clampGitSelection(rows []gitRow, listH int) {
	if m.gitView == nil {
		return
	}
	if len(rows) == 0 {
		m.gitView.sel, m.gitView.top = 0, 0
		return
	}
	if m.gitView.sel >= len(rows) {
		m.gitView.sel = len(rows) - 1
	}
	if m.gitView.sel < 0 {
		m.gitView.sel = 0
	}
	if m.gitView.sel < m.gitView.top {
		m.gitView.top = m.gitView.sel
	}
	if listH > 0 && m.gitView.sel >= m.gitView.top+listH {
		m.gitView.top = m.gitView.sel - listH + 1
	}
	if m.gitView.top < 0 {
		m.gitView.top = 0
	}
}

// Key handling ------------------------------------------------------------

func (m *Model) handleGitKey(stroke, text string) tea.Cmd {
	if m.gitView == nil {
		m.gitView = newGitWorkspace()
	}
	gv := m.gitView

	// 1. Commit modal captures all input.
	if gv.commit != nil {
		return m.handleGitCommitKey(stroke, text)
	}
	// 2. Branch picker modal captures all input.
	if gv.branch != nil {
		return m.handleGitBranchKey(stroke, text)
	}
	// 2b. Stash modal captures all input.
	if gv.stash != nil {
		return m.handleGitStashKey(stroke, text)
	}
	// 3. Commit diff inspector captures navigation.
	if gv.viewer != nil {
		return m.handleGitViewerKey(stroke, text)
	}
	// 4. Discard confirmation prompt.
	if gv.discard != nil {
		if stroke == "y" || text == "y" {
			target := gv.discard
			gv.discard = nil
			m.status = ""
			root := m.gitRoot
			return func() tea.Msg {
				var err error
				switch {
				case len(target.selectedLines) > 0:
					err = git.DiscardLines(context.Background(), root, target.fd, target.hunkIdx, target.selectedLines)
				case target.isHunk:
					err = git.DiscardHunk(context.Background(), root, target.fd, target.hunkIdx)
				default:
					err = git.DiscardFile(context.Background(), root, target.path, target.untracked)
				}
				return gitOpDoneMsg{status: "discarded " + target.path, err: err}
			}
		}
		gv.discard = nil
		m.status = "discard cancelled"
		return nil
	}

	if stroke == "esc" {
		if gv.selActive {
			gv.selActive = false
			m.status = ""
			return nil
		}
		return m.switchWorkspace(wsEditor)
	}
	if stroke == "q" || text == "q" {
		gv.selActive = false
		return m.switchWorkspace(wsEditor)
	}
	if m.gitRoot == "" {
		return nil
	}

	rows := m.gitRows()
	listH := m.gitListHeight()
	m.clampGitSelection(rows, listH)

	var cur *gitRow
	if len(rows) > 0 && gv.sel < len(rows) {
		cur = &rows[gv.sel]
	}

	switch {
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		if gv.sel > 0 {
			gv.sel--
			m.clampGitSelection(rows, listH)
		}
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		if gv.sel+1 < len(rows) {
			gv.sel++
			m.clampGitSelection(rows, listH)
		}
	case stroke == "pgup" || stroke == "ctrl+u":
		gv.sel = max(0, gv.sel-max(1, listH/2))
		m.clampGitSelection(rows, listH)
	case stroke == "pgdown" || stroke == "ctrl+d":
		gv.sel = min(max(0, len(rows)-1), gv.sel+max(1, listH/2))
		m.clampGitSelection(rows, listH)
	case stroke == "g" || text == "g" || stroke == "r" || text == "r":
		m.status = "refreshing git status..."
		return m.refreshGitWorkspace()
	case stroke == "tab":
		gv.selActive = false
		return m.toggleGitRowExpand(cur)
	case stroke == "enter":
		gv.selActive = false
		return m.activateGitRow(cur)
	case stroke == "v" || text == "v" || stroke == "space" || text == " ":
		if cur != nil && cur.kind == gitRowDiffLine {
			if gv.selActive {
				gv.selActive = false
				m.status = ""
			} else {
				gv.selActive = true
				gv.selAnchor = gv.sel
				m.status = "line select: ↑/↓ extend · s stage · u unstage · x discard · Esc cancel"
			}
		}
	case stroke == "s" || text == "s":
		return m.stageGitRow(rows, cur)
	case stroke == "u" || text == "u":
		return m.unstageGitRow(rows, cur)
	case stroke == "S" || text == "S":
		gv.selActive = false
		root := m.gitRoot
		return func() tea.Msg {
			err := git.StageAll(context.Background(), root)
			return gitOpDoneMsg{status: "staged all changes", err: err}
		}
	case stroke == "U" || text == "U":
		gv.selActive = false
		root := m.gitRoot
		return func() tea.Msg {
			err := git.UnstageAll(context.Background(), root)
			return gitOpDoneMsg{status: "unstaged all changes", err: err}
		}
	case stroke == "x" || text == "x":
		m.armDiscardGitRow(rows, cur)
	case stroke == "c" || text == "c":
		gv.commit = &gitCommitModal{amend: false, input: newRenameBox("")}
	case stroke == "C" || text == "C":
		initial := ""
		if len(gv.commits) > 0 {
			initial = gv.commits[0].Subject
		}
		gv.commit = &gitCommitModal{amend: true, input: newRenameBox(initial)}
	case stroke == "b" || text == "b":
		root := m.gitRoot
		return func() tea.Msg {
			branches, err := git.Branches(context.Background(), root)
			return gitBranchesMsg{branches: branches, err: err}
		}
	case stroke == "z" || text == "z":
		root := m.gitRoot
		return func() tea.Msg {
			entries, err := git.StashList(context.Background(), root)
			return gitStashesMsg{entries: entries, err: err}
		}
	case stroke == "P" || text == "P":
		gv.busyMsg = "pushing..."
		m.status = "git push..."
		root := m.gitRoot
		return func() tea.Msg {
			out, err := git.Push(context.Background(), root)
			return gitOpDoneMsg{status: "push: " + out, err: err}
		}
	case stroke == "F" || text == "F":
		gv.busyMsg = "pulling..."
		m.status = "git pull..."
		root := m.gitRoot
		return func() tea.Msg {
			out, err := git.Pull(context.Background(), root)
			return gitOpDoneMsg{status: "pull: " + out, err: err}
		}
	}
	return nil
}

func (m *Model) toggleGitRowExpand(cur *gitRow) tea.Cmd {
	if cur == nil || m.gitView == nil {
		return nil
	}
	gv := m.gitView
	switch cur.kind {
	case gitRowSection:
		gv.collapsed[cur.section] = !gv.collapsed[cur.section]
	case gitRowFile:
		if cur.untracked {
			return nil
		}
		key := diffKey(cur.staged, cur.path)
		if gv.expandedFiles[key] {
			delete(gv.expandedFiles, key)
			return nil
		}
		gv.expandedFiles[key] = true
		return fetchFileDiffCmd(m.gitRoot, cur.path, cur.staged)
	case gitRowHunk:
		hk := hunkKey(cur.staged, cur.path, cur.hunkIdx)
		gv.collapsedHunk[hk] = !gv.collapsedHunk[hk]
	case gitRowCommit:
		return m.openCommitViewer(cur.commitHash)
	}
	return nil
}

func (m *Model) activateGitRow(cur *gitRow) tea.Cmd {
	if cur == nil {
		return nil
	}
	switch cur.kind {
	case gitRowSection:
		m.gitView.collapsed[cur.section] = !m.gitView.collapsed[cur.section]
	case gitRowFile, gitRowHunk, gitRowDiffLine:
		full := filepath.Join(m.gitRoot, filepath.FromSlash(cur.path))
		line := cur.hunkStart
		if line <= 0 {
			line = 1
		}
		if err := m.OpenFileAtLine(full, line); err != nil {
			m.status = "open failed: " + err.Error()
			return nil
		}
		return m.switchWorkspace(wsEditor)
	case gitRowCommit:
		return m.openCommitViewer(cur.commitHash)
	}
	return nil
}

func (m *Model) openCommitViewer(hash string) tea.Cmd {
	root := m.gitRoot
	return func() tea.Msg {
		text, err := git.CommitDiff(context.Background(), root, hash)
		return gitCommitShowMsg{hash: hash, text: text, err: err}
	}
}

func (m Model) selectedDiffLines(rows []gitRow, cur *gitRow) map[int]bool {
	if cur == nil || cur.kind != gitRowDiffLine {
		return nil
	}
	sel := make(map[int]bool)
	isChangeLine := func(s string) bool {
		return strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-")
	}
	if m.gitView != nil && m.gitView.selActive {
		lo := min(m.gitView.selAnchor, m.gitView.sel)
		hi := max(m.gitView.selAnchor, m.gitView.sel)
		for i := max(0, lo); i <= min(len(rows)-1, hi); i++ {
			r := rows[i]
			if r.kind == gitRowDiffLine && r.path == cur.path && r.staged == cur.staged && r.hunkIdx == cur.hunkIdx && isChangeLine(r.diffLine) {
				sel[r.diffLineIdx] = true
			}
		}
		return sel
	}
	if isChangeLine(cur.diffLine) {
		sel[cur.diffLineIdx] = true
	}
	return sel
}

func (m *Model) stageGitRow(rows []gitRow, cur *gitRow) tea.Cmd {
	if cur == nil || cur.staged {
		return nil
	}
	root := m.gitRoot
	switch cur.kind {
	case gitRowFile:
		m.gitView.selActive = false
		p := cur.path
		return func() tea.Msg {
			err := git.StageFile(context.Background(), root, p)
			return gitOpDoneMsg{status: "staged " + p, err: err}
		}
	case gitRowHunk:
		m.gitView.selActive = false
		fd, ok := m.gitView.diffs[diffKey(false, cur.path)]
		if !ok {
			return nil
		}
		hIdx := cur.hunkIdx
		p := cur.path
		return func() tea.Msg {
			err := git.StageHunk(context.Background(), root, fd, hIdx)
			return gitOpDoneMsg{status: fmt.Sprintf("staged hunk #%d of %s", hIdx+1, p), err: err}
		}
	case gitRowDiffLine:
		fd, ok := m.gitView.diffs[diffKey(false, cur.path)]
		if !ok {
			return nil
		}
		picked := m.selectedDiffLines(rows, cur)
		m.gitView.selActive = false
		if len(picked) == 0 {
			m.status = "move cursor to a + or - line to stage"
			return nil
		}
		hIdx := cur.hunkIdx
		p := cur.path
		n := len(picked)
		return func() tea.Msg {
			err := git.StageLines(context.Background(), root, fd, hIdx, picked)
			return gitOpDoneMsg{status: fmt.Sprintf("staged %d line(s) of %s", n, p), err: err}
		}
	}
	return nil
}

func (m *Model) unstageGitRow(rows []gitRow, cur *gitRow) tea.Cmd {
	if cur == nil || !cur.staged {
		return nil
	}
	root := m.gitRoot
	switch cur.kind {
	case gitRowFile:
		m.gitView.selActive = false
		p := cur.path
		return func() tea.Msg {
			err := git.UnstageFile(context.Background(), root, p)
			return gitOpDoneMsg{status: "unstaged " + p, err: err}
		}
	case gitRowHunk:
		m.gitView.selActive = false
		fd, ok := m.gitView.diffs[diffKey(true, cur.path)]
		if !ok {
			return nil
		}
		hIdx := cur.hunkIdx
		p := cur.path
		return func() tea.Msg {
			err := git.UnstageHunk(context.Background(), root, fd, hIdx)
			return gitOpDoneMsg{status: fmt.Sprintf("unstaged hunk #%d of %s", hIdx+1, p), err: err}
		}
	case gitRowDiffLine:
		fd, ok := m.gitView.diffs[diffKey(true, cur.path)]
		if !ok {
			return nil
		}
		picked := m.selectedDiffLines(rows, cur)
		m.gitView.selActive = false
		if len(picked) == 0 {
			m.status = "move cursor to a + or - line to unstage"
			return nil
		}
		hIdx := cur.hunkIdx
		p := cur.path
		n := len(picked)
		return func() tea.Msg {
			err := git.UnstageLines(context.Background(), root, fd, hIdx, picked)
			return gitOpDoneMsg{status: fmt.Sprintf("unstaged %d line(s) of %s", n, p), err: err}
		}
	}
	return nil
}

func (m *Model) armDiscardGitRow(rows []gitRow, cur *gitRow) {
	if cur == nil || cur.staged {
		return
	}
	switch cur.kind {
	case gitRowFile:
		m.gitView.selActive = false
		m.gitView.discard = &gitDiscardTarget{path: cur.path, untracked: cur.untracked}
	case gitRowHunk:
		m.gitView.selActive = false
		fd, ok := m.gitView.diffs[diffKey(false, cur.path)]
		if !ok {
			return
		}
		m.gitView.discard = &gitDiscardTarget{path: cur.path, isHunk: true, hunkIdx: cur.hunkIdx, fd: fd}
	case gitRowDiffLine:
		fd, ok := m.gitView.diffs[diffKey(false, cur.path)]
		if !ok {
			return
		}
		picked := m.selectedDiffLines(rows, cur)
		m.gitView.selActive = false
		if len(picked) == 0 {
			m.status = "move cursor to a + or - line to discard"
			return
		}
		m.gitView.discard = &gitDiscardTarget{path: cur.path, isHunk: true, hunkIdx: cur.hunkIdx, selectedLines: picked, fd: fd}
	}
}

func (m *Model) handleGitCommitKey(stroke, text string) tea.Cmd {
	cm := m.gitView.commit
	submit, cancel := cm.input.key(stroke, text)
	if cancel {
		m.gitView.commit = nil
		return nil
	}
	if submit {
		msg := strings.TrimSpace(string(cm.input.text))
		if msg == "" {
			cm.err = "commit message cannot be empty"
			return nil
		}
		amend := cm.amend
		root := m.gitRoot
		m.gitView.commit = nil
		return func() tea.Msg {
			out, err := git.Commit(context.Background(), root, msg, amend)
			if err != nil {
				return gitOpDoneMsg{err: err}
			}
			label := "committed"
			if amend {
				label = "amended commit"
			}
			if out != "" {
				label = out
			}
			return gitOpDoneMsg{status: label}
		}
	}
	cm.err = ""
	return nil
}

func (m *Model) handleGitBranchKey(stroke, text string) tea.Cmd {
	bm := m.gitView.branch
	if bm.creating {
		submit, cancel := bm.createIn.key(stroke, text)
		if cancel {
			bm.creating = false
			bm.err = ""
			return nil
		}
		if submit {
			name := strings.TrimSpace(string(bm.createIn.text))
			if name == "" {
				bm.err = "branch name cannot be empty"
				return nil
			}
			root := m.gitRoot
			m.gitView.branch = nil
			return func() tea.Msg {
				out, err := git.CreateBranch(context.Background(), root, name)
				return gitOpDoneMsg{status: out, err: err}
			}
		}
		bm.err = ""
		return nil
	}

	switch {
	case stroke == "esc" || stroke == "q" || text == "q":
		m.gitView.branch = nil
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		if bm.sel > 0 {
			bm.sel--
		}
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		if bm.sel+1 < len(bm.branches) {
			bm.sel++
		}
	case stroke == "n" || text == "n":
		bm.creating = true
		bm.createIn = newRenameBox("")
		bm.err = ""
	case stroke == "enter":
		if bm.sel >= 0 && bm.sel < len(bm.branches) {
			target := bm.branches[bm.sel].Name
			root := m.gitRoot
			m.gitView.branch = nil
			return func() tea.Msg {
				out, err := git.CheckoutBranch(context.Background(), root, target)
				return gitOpDoneMsg{status: out, err: err}
			}
		}
	}
	return nil
}

func (m *Model) handleGitViewerKey(stroke, text string) tea.Cmd {
	v := m.gitView.viewer
	maxTop := max(0, len(v.lines)-max(1, m.bodyHeight()-2))
	switch {
	case stroke == "esc" || stroke == "q" || text == "q":
		m.gitView.viewer = nil
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		v.top = max(0, v.top-1)
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		v.top = min(maxTop, v.top+1)
	case stroke == "pgup" || stroke == "ctrl+u":
		v.top = max(0, v.top-max(1, m.bodyHeight()/2))
	case stroke == "pgdown" || stroke == "ctrl+d":
		v.top = min(maxTop, v.top+max(1, m.bodyHeight()/2))
	}
	return nil
}

// Rendering ---------------------------------------------------------------

func (m Model) gitHeaderLines() []string {
	if m.gitRoot == "" {
		return nil
	}
	var lines []string
	head := m.gitStatus.Branch
	if m.gitStatus.OID != "" {
		head += " (" + m.gitStatus.OID + ")"
	}
	if m.gitView != nil && len(m.gitView.commits) > 0 {
		head += "  " + m.gitView.commits[0].Subject
	}
	lines = append(lines, " "+wkGroupStyle.Render("Head:")+"     "+head)
	if m.gitStatus.Upstream != "" {
		up := m.gitStatus.Upstream
		if m.gitStatus.Ahead > 0 || m.gitStatus.Behind > 0 {
			up += fmt.Sprintf("  ↑%d ↓%d", m.gitStatus.Ahead, m.gitStatus.Behind)
		}
		lines = append(lines, " "+wkGroupStyle.Render("Upstream:")+" "+up)
	}
	lines = append(lines, "")
	return lines
}

func (m Model) gitListHeight() int {
	h := m.bodyHeight()
	headerH := len(m.gitHeaderLines())
	footerH := 2
	return max(1, h-headerH-footerH)
}

func (m Model) renderGitWorkspace(h, w int) []string {
	out := make([]string, h)
	blank := editorBgStyle.Render(strings.Repeat(" ", w))
	for i := range out {
		out[i] = blank
	}
	if h <= 0 || w <= 0 {
		return out
	}

	if m.gitRoot == "" {
		msg := hintStyle.Render(" Not inside a Git repository. Press Alt+1 or Esc to return to Editor.")
		out[0] = padRightBg(msg, w, editorBgStyle)
		return out
	}

	if m.gitView != nil && m.gitView.viewer != nil {
		return m.renderGitCommitViewer(h, w)
	}

	header := m.gitHeaderLines()
	rowIdx := 0
	for _, hl := range header {
		if rowIdx < h {
			out[rowIdx] = padRightBg(hl, w, editorBgStyle)
			rowIdx++
		}
	}

	footerH := 2
	if h-rowIdx < footerH+1 {
		footerH = 0
	}
	listH := max(0, h-rowIdx-footerH)
	rows := m.gitRows()
	gv := m.gitView
	if gv == nil {
		gv = newGitWorkspace()
	}

	if len(rows) == 0 && listH > 0 {
		out[rowIdx] = padRightBg(hintStyle.Render(" Working tree clean."), w, editorBgStyle)
	} else {
		for i := 0; i < listH; i++ {
			idx := gv.top + i
			if idx >= len(rows) {
				break
			}
			inRange := false
			if gv.selActive {
				lo := min(gv.selAnchor, gv.sel)
				hi := max(gv.selAnchor, gv.sel)
				inRange = idx >= lo && idx <= hi && rows[idx].kind == gitRowDiffLine
			}
			out[rowIdx+i] = m.renderGitRow(rows[idx], idx == gv.sel, inRange, w)
		}
	}

	if footerH == 2 && h >= 2 {
		out[h-2] = separatorStyle.Render(strings.Repeat("─", w))
		footer := " " +
			wkKeyStyle.Render("Tab") + " " + gitContextStyle.Render("expand") + "  " +
			wkKeyStyle.Render("v") + " " + gitContextStyle.Render("select lines") + "  " +
			wkKeyStyle.Render("s/u") + " " + gitContextStyle.Render("stage/unstage") + "  " +
			wkKeyStyle.Render("S/U") + " " + gitContextStyle.Render("all") + "  " +
			wkKeyStyle.Render("x") + " " + gitContextStyle.Render("discard") + "  " +
			wkKeyStyle.Render("c/C") + " " + gitContextStyle.Render("commit/amend") + "  " +
			wkKeyStyle.Render("b") + " " + gitContextStyle.Render("branch") + "  " +
			wkKeyStyle.Render("z") + " " + gitContextStyle.Render("stash") + "  " +
			wkKeyStyle.Render("P/F") + " " + gitContextStyle.Render("push/pull") + "  " +
			wkKeyStyle.Render("Enter") + " " + gitContextStyle.Render("open") + "  " +
			wkKeyStyle.Render("q") + " " + gitContextStyle.Render("editor")
		out[h-1] = padRightBg(footer, w, editorBgStyle)
	}

	if gv.commit != nil {
		out = m.overlayGitCommitModal(out, w)
	} else if gv.branch != nil {
		out = m.overlayGitBranchModal(out, w)
	} else if gv.stash != nil {
		out = m.overlayGitStashModal(out, w)
	} else if gv.discard != nil {
		out = m.overlayGitDiscardModal(out, w)
	}
	return out
}

func (m Model) renderGitRow(r gitRow, selected, inRange bool, w int) string {
	bg := editorBgStyle
	if inRange {
		bg = editorBgStyle.Background(selectionBg)
	} else if selected {
		bg = activeLineStyle
	}
	bgColor := bg.GetBackground()

	switch r.kind {
	case gitRowSection:
		arrow := "▾ "
		if m.gitView != nil && m.gitView.collapsed[r.section] {
			arrow = "▸ "
		}
		st := wkGroupStyle.Background(bgColor)
		if selected {
			st = st.Underline(true)
		}
		return padRightBg(" "+st.Render(arrow+r.label), w, bg)

	case gitRowFile:
		expand := "  "
		if !r.untracked {
			if m.gitView != nil && m.gitView.expandedFiles[diffKey(r.staged, r.path)] {
				expand = "▾ "
			} else {
				expand = "▸ "
			}
		}
		badge := string(r.statusChar)
		var state git.FileState
		switch r.statusChar {
		case 'A':
			state = git.StateAdded
		case 'D':
			state = git.StateDeleted
		case '?':
			state = git.StateUntracked
		default:
			state = git.StateModified
		}
		bStr := gitStateStyle(state, bg).Bold(true).Render(badge)
		line := bg.Render("   "+expand) + bStr + bg.Render(" "+r.path)
		return padRightBg(line, w, bg)

	case gitRowHunk:
		arrow := "▾ "
		if m.gitView != nil && m.gitView.collapsedHunk[hunkKey(r.staged, r.path, r.hunkIdx)] {
			arrow = "▸ "
		}
		st := gitUntrackedStyle.Background(bgColor)
		return padRightBg(bg.Render("     ")+st.Render(arrow+r.label), w, bg)

	case gitRowDiffLine:
		st := gitContextStyle.Background(bgColor)
		switch {
		case strings.HasPrefix(r.diffLine, "+"):
			st = gitAddedStyle.Background(bgColor)
		case strings.HasPrefix(r.diffLine, "-"):
			st = gitDeletedStyle.Background(bgColor)
		}
		marker := "       "
		if inRange {
			marker = "     ▌ "
		}
		return padRightBg(bg.Render(marker)+st.Render(truncate(r.diffLine, max(1, w-7))), w, bg)

	case gitRowCommit:
		hashSt := wkKeyStyle.Background(bgColor)
		metaSt := gitContextStyle.Background(bgColor)
		line := bg.Render("   ") + hashSt.Render(r.commitHash) + bg.Render(" "+r.label)
		if r.commitMeta != "" {
			line += metaSt.Render("  " + r.commitMeta)
		}
		return padRightBg(line, w, bg)
	}
	return padRightBg("", w, bg)
}

func (m Model) renderGitCommitViewer(h, w int) []string {
	v := m.gitView.viewer
	out := make([]string, h)
	blank := editorBgStyle.Render(strings.Repeat(" ", w))
	for i := range out {
		out[i] = blank
	}
	title := " " + wkGroupStyle.Render("Commit "+v.hash) + "  " + gitContextStyle.Render("↑/↓ scroll · Esc/q back")
	out[0] = padRightBg(title, w, editorBgStyle)
	if h >= 2 {
		out[1] = separatorStyle.Render(strings.Repeat("─", w))
	}
	for i := 2; i < h; i++ {
		idx := v.top + (i - 2)
		if idx >= len(v.lines) {
			break
		}
		l := v.lines[idx]
		st := gitContextStyle.Background(editorBgStyle.GetBackground())
		switch {
		case strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++"):
			st = gitAddedStyle.Background(editorBgStyle.GetBackground())
		case strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---"):
			st = gitDeletedStyle.Background(editorBgStyle.GetBackground())
		case strings.HasPrefix(l, "@@ "):
			st = gitUntrackedStyle.Background(editorBgStyle.GetBackground())
		}
		out[i] = padRightBg(" "+st.Render(truncate(l, max(1, w-1))), w, editorBgStyle)
	}
	return out
}

func (m Model) overlayGitCommitModal(lines []string, w int) []string {
	cm := m.gitView.commit
	boxW := min(max(40, w-8), 72)
	title := "Git Commit"
	if cm.amend {
		title = "Git Commit (Amend)"
	}
	stagedCount := 0
	for _, fs := range m.gitStatus.Files {
		if fs.Index != '.' && fs.Index != ' ' && fs.Index != '?' && fs.Index != '!' {
			stagedCount++
		}
	}
	innerW := max(10, boxW-4)
	body := []string{
		wkGroupStyle.Render(title) + "  " + gitContextStyle.Render(fmt.Sprintf("(%d staged)", stagedCount)),
		"",
		"Message: " + renderGitInput(cm.input, max(8, innerW-9)),
	}
	if cm.err != "" {
		body = append(body, "", treeOpWarnStyle.Render(cm.err))
	}
	body = append(body, "", wkKeyStyle.Render("Enter")+" "+gitContextStyle.Render("commit")+"   "+wkKeyStyle.Render("Esc")+" "+gitContextStyle.Render("cancel"))
	box := renderModalBox(body, boxW)
	return placeCenteredModal(lines, box, w)
}

func (m Model) overlayGitBranchModal(lines []string, w int) []string {
	bm := m.gitView.branch
	boxW := min(max(38, w-10), 64)
	innerW := max(10, boxW-4)

	var body []string
	if bm.creating {
		body = append(body,
			wkGroupStyle.Render("New Branch"),
			"",
			"Name: "+renderGitInput(bm.createIn, max(8, innerW-6)),
		)
		if bm.err != "" {
			body = append(body, "", treeOpWarnStyle.Render(bm.err))
		}
		body = append(body, "", wkKeyStyle.Render("Enter")+" "+gitContextStyle.Render("create")+"   "+wkKeyStyle.Render("Esc")+" "+gitContextStyle.Render("back"))
	} else {
		body = append(body, wkGroupStyle.Render("Switch Branch"), "")
		maxShow := min(len(bm.branches), 12)
		for i := 0; i < maxShow; i++ {
			b := bm.branches[i]
			mark := "  "
			if b.Current {
				mark = "* "
			}
			row := mark + b.Name
			if b.Upstream != "" {
				row += "  → " + b.Upstream
			}
			row = truncate(row, innerW)
			if i == bm.sel {
				body = append(body, pickSelStyle.Render(row))
			} else {
				body = append(body, pickBoxStyle.Render(row))
			}
		}
		body = append(body, "", wkKeyStyle.Render("Enter")+" "+gitContextStyle.Render("switch")+"   "+wkKeyStyle.Render("n")+" "+gitContextStyle.Render("new branch")+"   "+wkKeyStyle.Render("Esc")+" "+gitContextStyle.Render("cancel"))
	}
	box := renderModalBox(body, boxW)
	return placeCenteredModal(lines, box, w)
}

func (m Model) overlayGitDiscardModal(lines []string, w int) []string {
	d := m.gitView.discard
	boxW := min(max(44, w-8), 72)
	innerW := max(10, boxW-4)

	title := "Confirm Discard"
	var question string
	switch {
	case d.untracked:
		title = "Confirm Delete Untracked File"
		question = fmt.Sprintf("Permanently delete untracked file %q?", d.path)
	case len(d.selectedLines) > 0:
		question = fmt.Sprintf("Discard %d selected line(s) in %q?", len(d.selectedLines), d.path)
	case d.isHunk:
		question = fmt.Sprintf("Discard hunk #%d in %q?", d.hunkIdx+1, d.path)
	default:
		question = fmt.Sprintf("Discard all unstaged changes in %q?", d.path)
	}

	var body []string
	body = append(body, treeOpWarnStyle.Render(title), "")
	// Wrap long question text cleanly inside innerW so it never clips.
	for _, wl := range wrapWords(question, innerW) {
		body = append(body, wl)
	}
	body = append(body,
		"",
		gitContextStyle.Render("This action cannot be undone."),
		"",
		wkKeyStyle.Render("y")+" Confirm   "+wkKeyStyle.Render("n")+"/"+wkKeyStyle.Render("Esc")+" Cancel",
	)
	box := renderModalBox(body, boxW)
	return placeCenteredModal(lines, box, w)
}

func wrapWords(s string, maxW int) []string {
	if maxW <= 0 || len(s) <= maxW {
		return []string{s}
	}
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
		} else if len(cur)+1+len(w) <= maxW {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func renderModalBox(body []string, boxW int) []string {
	innerW := max(4, boxW-4)
	filled := make([]string, len(body))
	for i, line := range body {
		filled[i] = boxFill(line, innerW)
	}
	border := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(activeTheme.Accent)).
		Background(pickBoxStyle.GetBackground()).
		Foreground(pickBoxStyle.GetForeground()).
		Padding(0, 1).
		Width(innerW + 2)
	rendered := border.Render(strings.Join(filled, "\n"))
	return strings.Split(rendered, "\n")
}

func renderGitInput(r *renameBox, w int) string {
	if r == nil {
		return ""
	}
	var sb strings.Builder
	if r.allSel && len(r.text) > 0 {
		sb.WriteString(renameSelStyle.Render(truncate(string(r.text), w)))
		return sb.String()
	}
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
	return ansi.Truncate(sb.String(), w, "")
}

func placeCenteredModal(lines, box []string, w int) []string {
	if len(lines) == 0 || len(box) == 0 || w <= 0 {
		return lines
	}
	bw := 0
	for _, b := range box {
		bw = max(bw, ansi.StringWidth(b))
	}
	top := max(0, (len(lines)-len(box))/2)
	col := max(0, (w-bw)/2)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := top + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += editorBgStyle.Render(strings.Repeat(" ", max(0, col-ansi.StringWidth(left))))
		right := ansi.TruncateLeft(out[r], col+bw, "")
		row := ansi.Truncate(left+b+right, w, "")
		if rw := ansi.StringWidth(row); rw < w {
			row += editorBgStyle.Render(strings.Repeat(" ", w-rw))
		}
		out[r] = row
	}
	return out
}
