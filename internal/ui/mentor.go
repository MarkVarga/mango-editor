package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/mdlite"
	"github.com/MarkVarga/mango-editor/internal/mentor"
	"github.com/MarkVarga/mango-editor/internal/term"
)

const (
	mentorPopupMaxW          = 78
	mentorPopupMaxBody       = 16
	mentorPopupPinnedMaxBody = 8
	mentorPickerMaxRow       = 10
	mentorFreeformMarkID     = "__freeform__"
	mentorGenericMarkID      = "__generic__"
	mentorAgentPopupID       = "__agent__"
)

type mentorPopupMode int

const (
	mentorModeMark mentorPopupMode = iota
	mentorModeFreeform
	mentorModeGeneric
	mentorModeAgent
)

var (
	mentorTodoMark   = lipgloss.NewStyle().Foreground(lipgloss.Color("215")).Bold(true).Render("◆")
	mentorDoneMark   = lipgloss.NewStyle().Foreground(lipgloss.Color("114")).Bold(true).Render("✓")
	mentorTodoStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("215")).Bold(true)
	mentorDoneStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("114")).Bold(true)
	mentorBadgeStyle = lipgloss.NewStyle().Background(lipgloss.Color("238")).Foreground(lipgloss.Color("215")).Bold(true)
)

type mentorWorkspace struct {
	guides           []mentor.Guide
	activeIdx        int // -1 when none active
	state            mentor.GuideState
	marks            []*mentor.ResolvedMark
	byFile           map[string][]*mentor.ResolvedMark // normalized rel path -> marks
	modSig           string
	stateDirty       bool
	loaded           bool
	activeStream     *mentorChatStream
	streamSeq        int
	backendFactory   func(config.MentorConfig) (mentor.ChatBackend, error)
	backendLabel     string
	backendLabelCfg  config.MentorConfig
	backendLabelInit bool
	lastMarkID       string
	freeformMsgs     []mentor.Message
	genericMsgs      []mentor.Message
}

type mentorOrigin struct {
	path string
	cur  buffer.Pos
	top  int
	lft  int
}

type mentorPopupCacheKey struct {
	markID        string
	hintsRevealed int
	msgCount      int
	streaming     bool
	streamLen     int
	lastErr       string
	innerW        int
	style         string
}

type mentorPopup struct {
	markID         string
	mode           mentorPopupMode
	focused        bool
	scroll         int
	origin         *mentorOrigin
	typing         bool
	input          *renameBox
	histActive     bool
	histIdx        int
	histDraft      string
	autoFollow     bool
	lastErr        string
	cacheKey       mentorPopupCacheKey
	cacheLines     []string
	agentSessionID int
	agentScroll    int
	expanded       bool
	sel            popupSelection
	frozenLines    []string

	// Last rendered bounding rect in editor-area coordinates (0-based col/row)
	// for unfocused mouse wheel & click hit-testing.
	rectX, rectY, rectW, rectH int
}

func (mp *mentorPopup) contains(editorX, bodyY int) bool {
	if mp == nil || mp.rectW <= 0 || mp.rectH <= 0 {
		return false
	}
	return editorX >= mp.rectX && editorX < mp.rectX+mp.rectW &&
		bodyY >= mp.rectY && bodyY < mp.rectY+mp.rectH
}

func (mp *mentorPopup) isStandalone() bool {
	return mp != nil && mp.mode != mentorModeMark
}

type mentorPickerMode int

const (
	mentorPickMarks mentorPickerMode = iota
	mentorPickGuides
	mentorPickBackends
	mentorPickSessions
)

type mentorPicker struct {
	mode     mentorPickerMode
	input    *renameBox
	filtered []int // indices into marks, guides (-1 for "Clear active guide"), or backends
	backends []mentor.BackendOption
	sel      int
	top      int
	origin   *mentorOrigin
}

func (m *Model) ensureMentorWorkspace() *mentorWorkspace {
	if m.mentor == nil {
		m.mentor = &mentorWorkspace{
			activeIdx: -1,
			byFile:    map[string][]*mentor.ResolvedMark{},
		}
	}
	if !m.mentor.loaded {
		m.reloadMentorGuides(false)
	}
	return m.mentor
}

func (m Model) mentorRelPath(absPath string) string {
	if absPath == "" || m.root == "" {
		return ""
	}
	rel, err := filepath.Rel(m.root, absPath)
	if err != nil {
		return ""
	}
	return mentor.NormalizeRelFile(rel)
}

func (m *Model) reloadMentorGuides(announce bool) {
	if m.mentor == nil {
		m.mentor = &mentorWorkspace{
			activeIdx: -1,
			byFile:    map[string][]*mentor.ResolvedMark{},
		}
	}
	mw := m.mentor
	prevID := ""
	if mw.activeIdx >= 0 && mw.activeIdx < len(mw.guides) {
		prevID = mw.guides[mw.activeIdx].ID
		if mw.stateDirty {
			m.flushMentorState()
		}
	}
	mw.loaded = true
	mw.modSig = mentor.GuidesModSignature(m.root)
	guides, err := mentor.DiscoverGuides(m.root)
	if err != nil {
		return
	}
	mw.guides = guides
	if len(guides) == 0 {
		mw.activeIdx = -1
		mw.marks = nil
		mw.byFile = map[string][]*mentor.ResolvedMark{}
		m.mentorPop = nil
		return
	}
	chosen := -1
	if prevID != "" {
		for i, g := range guides {
			if g.ID == prevID {
				chosen = i
				break
			}
		}
	}
	if chosen < 0 {
		chosen = 0
	}
	m.selectMentorGuide(chosen)
	if announce && len(mw.marks) > 0 {
		g := mw.guides[chosen]
		m.status = fmt.Sprintf("Mentor loaded: %s (%d marks · Alt+M)", g.Title, len(mw.marks))
	}
}

func (m *Model) pollMentorGuides() {
	if m.root == "" {
		return
	}
	sig := mentor.GuidesModSignature(m.root)
	if m.mentor == nil {
		if sig == "" {
			return
		}
		m.reloadMentorGuides(true)
		return
	}
	if !m.mentor.loaded {
		if sig == "" {
			m.mentor.loaded = true
			return
		}
		m.reloadMentorGuides(true)
		return
	}
	if sig != m.mentor.modSig {
		hadActive := m.mentor.activeIdx >= 0
		m.reloadMentorGuides(!hadActive || sig != "")
	}
}

func (m *Model) selectMentorGuide(idx int) {
	if m.mentor == nil || idx < 0 || idx >= len(m.mentor.guides) {
		return
	}
	mw := m.mentor
	if mw.stateDirty && mw.activeIdx >= 0 {
		m.flushMentorState()
	}
	g := mw.guides[idx]
	st, _ := mentor.LoadState(m.root, g.ID)
	mw.activeIdx = idx
	mw.state = st
	mw.marks = mentor.Resolve(g, st)
	mw.byFile = make(map[string][]*mentor.ResolvedMark)
	for _, rm := range mw.marks {
		mw.byFile[rm.File] = append(mw.byFile[rm.File], rm)
	}
	mw.stateDirty = false

	// Align marks against any already-open buffers.
	for _, t := range m.tabs {
		m.reanchorMentorTab(t)
	}
}

func (m *Model) clearMentorGuide() {
	if m.mentor == nil {
		return
	}
	if m.mentor.stateDirty {
		m.flushMentorState()
	}
	m.mentor.activeIdx = -1
	m.mentor.marks = nil
	m.mentor.byFile = map[string][]*mentor.ResolvedMark{}
	m.mentorPop = nil
	m.mentorPick = nil
	m.status = "Mentor: cleared active guide"
}

// clearMentorChats clears chat history (Messages & SessionID) on either done
// marks only (doneOnly == true) or every mark in the active guide (doneOnly ==
// false), preserving mark completion statuses, and prunes orphaned state files.
func (m *Model) clearMentorChats(doneOnly bool) {
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || mw.activeIdx >= len(mw.guides) {
		pruned, _ := mentor.PruneOrphanedStates(m.root)
		if pruned > 0 {
			m.status = fmt.Sprintf("Mentor: pruned %d orphaned state file(s)", pruned)
		} else {
			m.status = "Mentor: no active guide to clean"
		}
		return
	}
	clearedMsgs := 0
	clearedMarks := 0
	for _, mk := range mw.marks {
		if doneOnly && mk.Status != mentor.StatusDone {
			continue
		}
		if mw.activeStream != nil && mw.activeStream.markID == mk.ID {
			m.cancelMentorStream()
		}
		if ms := m.mentorMarkState(mk.ID); ms != nil && (len(ms.Messages) > 0 || ms.SessionID != "") {
			clearedMsgs += len(ms.Messages)
			clearedMarks++
			ms.Messages = nil
			ms.SessionID = ""
		}
	}
	if clearedMarks > 0 {
		mw.stateDirty = true
		m.flushMentorState()
	}
	pruned, _ := mentor.PruneOrphanedStates(m.root)
	if m.mentorPop != nil {
		m.mentorPop.cacheLines = nil
		m.mentorPop.lastErr = ""
		if clearedMarks > 0 {
			m.mentorPop.scroll = 0
		}
	}
	scope := "all marks"
	if doneOnly {
		scope = "done marks"
	}
	if pruned > 0 {
		m.status = fmt.Sprintf("Mentor: cleared %d chat msg(s) across %s (+%d orphan)", clearedMsgs, scope, pruned)
	} else {
		m.status = fmt.Sprintf("Mentor: cleared %d chat msg(s) across %s", clearedMsgs, scope)
	}
}

// resetMentorDoneMarks resets every done mark in the active guide back to todo
// (and hides revealed hints) without deleting per-mark chat history.
func (m *Model) resetMentorDoneMarks() {
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || mw.activeIdx >= len(mw.guides) {
		m.status = "Mentor: no active guide"
		return
	}
	resetCount := 0
	for _, mk := range mw.marks {
		if mk.Status == mentor.StatusDone {
			resetCount++
		}
		mk.Status = mentor.StatusTodo
		mk.HintsRevealed = 0
	}
	mw.stateDirty = true
	m.flushMentorState()
	if m.mentorPop != nil {
		m.mentorPop.cacheLines = nil
	}
	m.status = fmt.Sprintf("Mentor: reset %d done mark(s) to todo", resetCount)
}

func (m *Model) flushMentorState() {
	if m.mentor == nil || m.mentor.activeIdx < 0 || m.mentor.activeIdx >= len(m.mentor.guides) {
		return
	}
	mw := m.mentor
	g := mw.guides[mw.activeIdx]
	mentor.SyncToState(g.ID, mw.marks, &mw.state)
	_ = mentor.SaveState(m.root, mw.state)
	mw.stateDirty = false
}

func bufferAllLines(b *buffer.Buffer) []string {
	if b == nil {
		return nil
	}
	n := b.LineCount()
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = string(b.Line(i))
	}
	return out
}

func (m *Model) reanchorMentorTab(t *tab) {
	if t == nil || t.buf == nil {
		return
	}
	t.mentorVersion = t.buf.Version
	if m.mentor == nil || m.mentor.activeIdx < 0 {
		return
	}
	rel := m.mentorRelPath(t.buf.Path)
	if rel == "" {
		return
	}
	fileMarks := m.mentor.byFile[rel]
	if len(fileMarks) == 0 {
		return
	}
	if mentor.ReanchorMarks(fileMarks, bufferAllLines(t.buf)) {
		m.mentor.stateDirty = true
	}
}

// syncMentor keeps mark line numbers aligned live as the active buffer is edited.
func (m *Model) syncMentor() {
	if m.mentor == nil || m.mentor.activeIdx < 0 || m.tab == nil || m.buf == nil {
		return
	}
	if m.tab.mentorVersion == m.buf.Version {
		return
	}
	rel := m.mentorRelPath(m.buf.Path)
	fileMarks := m.mentor.byFile[rel]
	if len(fileMarks) == 0 {
		m.tab.mentorVersion = m.buf.Version
		return
	}
	if changes, ok := m.buf.ChangesSince(m.tab.mentorVersion); ok {
		if mentor.ApplyChanges(fileMarks, changes) {
			m.mentor.stateDirty = true
		}
	} else {
		if mentor.ReanchorMarks(fileMarks, bufferAllLines(m.buf)) {
			m.mentor.stateDirty = true
		}
	}
	m.tab.mentorVersion = m.buf.Version
}

// mentorMarkAtLine returns the mark covering 0-based line0 in the active file,
// or nil if none.
func (m Model) mentorMarkAtLine(line0 int) *mentor.ResolvedMark {
	if m.mentor == nil || m.mentor.activeIdx < 0 || m.buf == nil {
		return nil
	}
	rel := m.mentorRelPath(m.buf.Path)
	if rel == "" {
		return nil
	}
	line1 := line0 + 1
	for _, mk := range m.mentor.byFile[rel] {
		if line1 >= mk.LiveLine && line1 <= mk.LiveEndLine {
			return mk
		}
	}
	return nil
}

// mentorGutterMarkAt returns the mark whose start line is 0-based line0 in the
// active file (so multi-line marks show one clean glyph on their starting line).
func (m Model) mentorGutterMarkAt(line0 int) *mentor.ResolvedMark {
	if m.mentor == nil || m.mentor.activeIdx < 0 || m.buf == nil {
		return nil
	}
	rel := m.mentorRelPath(m.buf.Path)
	if rel == "" {
		return nil
	}
	line1 := line0 + 1
	for _, mk := range m.mentor.byFile[rel] {
		if mk.LiveLine == line1 {
			return mk
		}
	}
	return nil
}

func (m Model) mentorMarkByID(id string) *mentor.ResolvedMark {
	if m.mentor == nil {
		return nil
	}
	for _, mk := range m.mentor.marks {
		if mk.ID == id {
			return mk
		}
	}
	return nil
}

func (m Model) mentorProgress() (done, total int) {
	if m.mentor == nil || m.mentor.activeIdx < 0 {
		return 0, 0
	}
	total = len(m.mentor.marks)
	for _, mk := range m.mentor.marks {
		if mk.Status == mentor.StatusDone {
			done++
		}
	}
	return done, total
}

func (m Model) mentorStatusBadge() string {
	done, total := m.mentorProgress()
	if m.mentorPop != nil && m.mentorPopupYielded() {
		streaming, _, _ := m.isMentorStreamingMark(m.mentorPop.markID)
		if total > 0 {
			if streaming {
				return mentorBadgeStyle.Render(fmt.Sprintf(" ◆ %d/%d ● ", done, total))
			}
			return mentorBadgeStyle.Render(fmt.Sprintf(" ◆ %d/%d ", done, total))
		}
		if streaming {
			return mentorBadgeStyle.Render(" ◆ AI ● ")
		}
		return mentorBadgeStyle.Render(" ◆ AI ")
	}
	if total == 0 {
		return ""
	}
	return mentorBadgeStyle.Render(fmt.Sprintf(" ◆ %d/%d ", done, total))
}

// mentorPopupYielded reports whether another popup or modal is currently open,
// in which case the AI Chat / Mentor popup temporarily hides (yielding screen
// space and input focus) and automatically reappears once that popup closes.
// Inline code completion and parameter hints are intentionally excluded so they
// can coexist near the cursor while a pinned popup sits elsewhere.
func (m Model) mentorPopupYielded() bool {
	if m.mentorPop == nil {
		return false
	}
	if m.pick != nil || m.hover != nil || m.diagPop != nil || m.diagMode ||
		m.hunkPop != nil || m.actions != nil || m.rename != nil || m.find != nil ||
		m.quick != nil || m.search != nil || m.diagList != nil || m.treeOp != nil ||
		m.themePick != nil || m.tabPick != nil || m.lspCfg != nil || m.fmtPick != nil ||
		m.lintPick != nil || m.projectPick != nil || m.symPick != nil || m.cmdPal != nil ||
		m.mentorPick != nil || m.treeHelp || m.chordArmed || m.lspPopOpen ||
		m.helpOpen || m.jump != nil || m.confirmPopupVisible() ||
		m.updateModal != nil || m.notesModal != nil {
		return true
	}
	if _, ok := m.pendingInstall(); ok {
		return true
	}
	return false
}

func (m *Model) closeMentorOverlays() {
	m.mentorPop = nil
	m.mentorPick = nil
}

func (m *Model) clearTransientPopupsForMentor() {
	m.hover = nil
	m.diagPop = nil
	m.diagMode = false
	m.hunkPop = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.cmdPal = nil
	m.endCompletion()
	m.endSignature()
}

func (m Model) captureMentorOrigin() *mentorOrigin {
	if m.buf == nil {
		return nil
	}
	return &mentorOrigin{
		path: m.buf.Path,
		cur:  m.cur,
		top:  m.top,
		lft:  m.lft,
	}
}

func (m Model) mentorCursorOnMark(mk *mentor.ResolvedMark) bool {
	if mk == nil || m.buf == nil {
		return false
	}
	if m.mentorRelPath(m.buf.Path) != mk.File {
		return false
	}
	line1 := m.cur.Line + 1
	return line1 >= mk.LiveLine && line1 <= mk.LiveEndLine
}

func (m Model) mentorOriginMoved(orig *mentorOrigin) bool {
	if orig == nil || m.buf == nil {
		return false
	}
	return m.buf.Path != orig.path || m.cur != orig.cur
}

func (m *Model) unfocusMentorPopup(restore bool) {
	mp := m.mentorPop
	if mp == nil {
		return
	}
	mp.focused = false
	mp.typing = false
	mp.expanded = false
	mp.cacheLines = nil
	mp.sel = popupSelection{}
	mp.frozenLines = nil
	orig := mp.origin
	mp.origin = nil
	if orig == nil {
		return
	}
	if !restore {
		if m.mentorOriginMoved(orig) {
			m.pushBack(place{path: orig.path, pos: orig.cur})
		}
		return
	}
	if !m.mentorOriginMoved(orig) {
		return
	}
	if m.buf == nil || m.buf.Path != orig.path {
		if err := m.OpenFile(orig.path); err != nil {
			return
		}
	}
	m.clearSelection()
	m.cur = m.buf.Clamp(orig.cur)
	m.top = max(0, min(orig.top, max(0, m.buf.LineCount()-1)))
	m.lft = max(0, orig.lft)
	m.scrollToCursor()
	m.focus = focusEditor
}

func (m *Model) closeMentorPopup(restore bool) {
	mp := m.mentorPop
	if mp == nil {
		return
	}
	wasGeneric := mp.mode == mentorModeGeneric
	wasAgent := mp.mode == mentorModeAgent
	m.unfocusMentorPopup(restore)
	m.mentorPop = nil
	if wasGeneric && m.mentor != nil {
		// AI Chat is ephemeral: closing discards its conversation history.
		if m.mentor.activeStream != nil && m.mentor.activeStream.markID == mentorGenericMarkID {
			m.cancelMentorStream()
		}
		m.mentor.genericMsgs = nil
	}
	if wasAgent {
		m.resizeAgentSessions()
	}
}

// toggleMentorAtCursor focuses an unfocused Mentor popup (switching to a mark
// under the cursor if applicable), unfocuses a focused popup back to the editor
// while keeping it visible, or opens the mark / marks list when none is open.
func (m *Model) toggleMentorAtCursor() {
	if m.mentorPop != nil {
		if m.mentorPop.focused {
			m.unfocusMentorPopup(true)
			return
		}
		// Unfocused/pinned popup: if cursor is on a different mark, switch to it; otherwise re-focus.
		if m.buf != nil {
			if mk := m.mentorMarkAtLine(m.cur.Line); mk != nil && (m.mentorPop.isStandalone() || m.mentorPop.markID != mk.ID) {
				m.openMentorPopup(mk.ID, m.captureMentorOrigin())
				return
			}
		}
		m.mentorPop.focused = true
		m.mentorPop.origin = m.captureMentorOrigin()
		return
	}
	m.pollMentorGuides()
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || len(mw.marks) == 0 {
		m.status = "Mentor: no guides found (Alt+C for chat · or run mango-mentor skill)"
		return
	}
	if m.buf != nil {
		if mk := m.mentorMarkAtLine(m.cur.Line); mk != nil {
			m.openMentorPopup(mk.ID, m.captureMentorOrigin())
			return
		}
	}
	m.openMentorPicker(mentorPickMarks)
}

func (m *Model) openMentorPopup(markID string, origin *mentorOrigin) {
	m.clearTransientPopupsForMentor()
	m.mentorPick = nil
	if m.mentor != nil {
		m.mentor.lastMarkID = markID
	}
	m.mentorPop = &mentorPopup{
		markID:  markID,
		focused: true,
		origin:  origin,
		input:   newRenameBox(""),
	}
}

// openMentorFreeformChat opens (or re-focuses) the code-aware Mentor chat
// window in the editor without requiring an active guide or mark.
func (m *Model) openMentorFreeformChat() {
	m.ensureMentorWorkspace()
	if m.mentorPop != nil && m.mentorPop.mode == mentorModeFreeform {
		if m.mentorPop.focused && !m.mentorPop.typing {
			m.mentorPop.typing = true
			return
		}
		if m.mentorPop.focused && m.mentorPop.typing {
			m.unfocusMentorPopup(false)
			return
		}
		m.mentorPop.focused = true
		m.mentorPop.typing = true
		return
	}
	m.clearTransientPopupsForMentor()
	m.mentorPick = nil
	m.mentorPop = &mentorPopup{
		markID:  mentorFreeformMarkID,
		mode:    mentorModeFreeform,
		focused: true,
		typing:  true,
		input:   newRenameBox(""),
	}
}

// openMentorGenericChat opens (or re-focuses) the ephemeral AI Chat window
// using the configured backend (e.g. agy/claude/Ollama) with no Mentor
// persona or auto-attached file context. If a live Agent session popup is
// currently pinned, Alt+G re-focuses it.
func (m *Model) openMentorGenericChat() {
	m.ensureMentorWorkspace()
	if m.mentorPop != nil && m.mentorPop.mode == mentorModeAgent {
		if m.mentorPop.focused {
			m.unfocusMentorPopup(false)
			return
		}
		m.mentorPop.focused = true
		return
	}
	if m.mentorPop != nil && m.mentorPop.mode == mentorModeGeneric {
		if m.mentorPop.focused && !m.mentorPop.typing {
			m.mentorPop.typing = true
			return
		}
		if m.mentorPop.focused && m.mentorPop.typing {
			m.unfocusMentorPopup(false)
			return
		}
		m.mentorPop.focused = true
		m.mentorPop.typing = true
		return
	}
	m.clearTransientPopupsForMentor()
	m.mentorPick = nil
	m.mentorPop = &mentorPopup{
		markID:  mentorGenericMarkID,
		mode:    mentorModeGeneric,
		focused: true,
		typing:  true,
		input:   newRenameBox(""),
	}
}

// reopenLastMentorMark opens (or re-focuses/unfocuses) the popup for the most
// recently opened mark in-place without moving the cursor.
func (m *Model) reopenLastMentorMark() {
	if m.mentorPop != nil {
		if m.mentorPop.focused {
			m.unfocusMentorPopup(true)
			return
		}
		m.mentorPop.focused = true
		m.mentorPop.origin = m.captureMentorOrigin()
		return
	}
	m.pollMentorGuides()
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || len(mw.marks) == 0 {
		m.status = "Mentor: no guides found (Alt+C for chat · or run mango-mentor skill)"
		return
	}
	if mw.lastMarkID != "" {
		if mk := m.mentorMarkByID(mw.lastMarkID); mk != nil {
			m.openMentorPopup(mk.ID, m.captureMentorOrigin())
			return
		}
	}
	target := mw.marks[0]
	for _, mk := range mw.marks {
		if mk.Status != mentor.StatusDone {
			target = mk
			break
		}
	}
	m.openMentorPopup(target.ID, m.captureMentorOrigin())
}

func (m *Model) openMentorPicker(mode mentorPickerMode) {
	m.pollMentorGuides()
	mw := m.ensureMentorWorkspace()
	if mode == mentorPickMarks && (mw.activeIdx < 0 || len(mw.marks) == 0) {
		m.status = "Mentor: no active guide (run mango-mentor skill or Ctrl+K m s)"
		return
	}
	if mode == mentorPickGuides && len(mw.guides) == 0 {
		m.status = "Mentor: no guides found for this project"
		return
	}
	origin := m.captureMentorOrigin()
	m.clearTransientPopupsForMentor()
	m.mentorPop = nil
	p := &mentorPicker{
		mode:   mode,
		input:  newRenameBox(""),
		origin: origin,
	}
	m.refilterMentorPicker(p)
	m.mentorPick = p
}

func (m *Model) jumpToMentorMark(idx int, openPopup bool) {
	var origin *mentorOrigin
	if openPopup {
		if m.mentorPop != nil && m.mentorPop.origin != nil {
			origin = m.mentorPop.origin
		} else {
			origin = m.captureMentorOrigin()
		}
	}
	m.jumpToMentorMarkWithOrigin(idx, openPopup, origin)
}

func (m *Model) jumpToMentorMarkWithOrigin(idx int, openPopup bool, origin *mentorOrigin) {
	m.pollMentorGuides()
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || len(mw.marks) == 0 {
		m.status = "Mentor: no active guide"
		return
	}
	idx = ((idx % len(mw.marks)) + len(mw.marks)) % len(mw.marks)
	mk := mw.marks[idx]
	if !openPopup && m.buf != nil {
		m.pushBack(place{path: m.buf.Path, pos: m.cur})
	}
	targetPath := filepath.Join(m.root, filepath.FromSlash(mk.File))
	if err := m.OpenFile(targetPath); err != nil {
		m.status = fmt.Sprintf("Mentor: cannot open %s (%v)", mk.File, err)
		return
	}
	m.clearSelection()
	line0 := max(0, min(mk.LiveLine-1, m.buf.LineCount()-1))
	m.cur = m.buf.Clamp(buffer.Pos{Line: line0, Col: 0})
	m.scrollToCursor()
	m.focus = focusEditor
	if openPopup {
		m.openMentorPopup(mk.ID, origin)
	} else {
		m.status = fmt.Sprintf("Mentor [%d/%d] %s", idx+1, len(mw.marks), mk.Title)
	}
}

func (m *Model) stepMentorMark(delta int, openPopup bool) {
	m.pollMentorGuides()
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || len(mw.marks) == 0 {
		m.status = "Mentor: no active guide"
		return
	}
	curIdx := -1
	if m.mentorPop != nil {
		if mk := m.mentorMarkByID(m.mentorPop.markID); mk != nil {
			curIdx = mk.Index
		}
	}
	if curIdx < 0 && m.buf != nil {
		if mk := m.mentorMarkAtLine(m.cur.Line); mk != nil {
			curIdx = mk.Index
		}
	}
	if curIdx < 0 {
		if delta >= 0 {
			// Jump to first unfinished mark, or first mark if all done.
			target := 0
			for i, mk := range mw.marks {
				if mk.Status != mentor.StatusDone {
					target = i
					break
				}
			}
			m.jumpToMentorMark(target, openPopup)
			return
		}
		m.jumpToMentorMark(len(mw.marks)-1, openPopup)
		return
	}
	m.jumpToMentorMark(curIdx+delta, openPopup)
}

func (m *Model) toggleCurrentMentorMarkDone() {
	mw := m.ensureMentorWorkspace()
	if mw.activeIdx < 0 || len(mw.marks) == 0 {
		m.status = "Mentor: no active guide"
		return
	}
	var mk *mentor.ResolvedMark
	if m.mentorPop != nil {
		mk = m.mentorMarkByID(m.mentorPop.markID)
	}
	if mk == nil && m.buf != nil {
		mk = m.mentorMarkAtLine(m.cur.Line)
	}
	if mk == nil {
		m.status = "Mentor: move cursor onto a marked line first"
		return
	}
	if mk.Status == mentor.StatusDone {
		mk.Status = mentor.StatusTodo
		m.status = fmt.Sprintf("Mentor: marked [%d/%d] todo", mk.Index+1, len(mw.marks))
	} else {
		mk.Status = mentor.StatusDone
		done, total := m.mentorProgress()
		m.status = fmt.Sprintf("Mentor: ✓ done (%d/%d complete)", done, total)
	}
	mw.stateDirty = true
	m.flushMentorState()
}

// --- Mark Popup Rendering & Input ---

func (m Model) mentorPopupMarkdown(mk *mentor.ResolvedMark) string {
	var sb strings.Builder
	sb.WriteString(strings.TrimSpace(mk.Instructions))
	if acc := strings.TrimSpace(mk.Acceptance); acc != "" {
		sb.WriteString("\n\n**Done when:** ")
		sb.WriteString(acc)
	}
	if mk.HintsRevealed > 0 {
		limit := min(mk.HintsRevealed, len(mk.Hints))
		for i := 0; i < limit; i++ {
			sb.WriteString(fmt.Sprintf("\n\n---\n\n**Hint %d/%d:** %s", i+1, len(mk.Hints), strings.TrimSpace(mk.Hints[i])))
		}
	}
	if rem := len(mk.Hints) - mk.HintsRevealed; rem > 0 {
		noun := "hints"
		if rem == 1 {
			noun = "hint"
		}
		sb.WriteString(fmt.Sprintf("\n\n*(%d more %s available — press `h` to reveal)*", rem, noun))
	}
	msgs := m.mentorMarkMessages(mk.ID)
	streaming, partial, backendName := m.isMentorStreamingMark(mk.ID)
	if len(msgs) > 0 || streaming {
		sb.WriteString("\n\n---\n\n### Mark Chat")
		for _, msg := range msgs {
			if msg.Role == "user" {
				c := strings.TrimSpace(msg.Content)
				if strings.Contains(c, "\n") {
					sb.WriteString("\n\n**You:**\n\n" + c)
				} else {
					sb.WriteString("\n\n**You:** " + c)
				}
			} else {
				sb.WriteString("\n\n**Mentor:**\n\n" + strings.TrimSpace(msg.Content))
			}
		}
		if streaming {
			if strings.TrimSpace(partial) == "" {
				sb.WriteString(fmt.Sprintf("\n\n**Mentor (%s):** *thinking…*", backendName))
			} else {
				sb.WriteString(fmt.Sprintf("\n\n**Mentor (%s):**\n\n%s▌", backendName, strings.TrimSpace(partial)))
			}
		}
	}
	if m.mentorPop != nil && m.mentorPop.markID == mk.ID && m.mentorPop.lastErr != "" {
		sb.WriteString("\n\n---\n\n**Error:** " + m.mentorPop.lastErr)
	}
	return sb.String()
}

func (m Model) mentorStandaloneMarkdown(mode mentorPopupMode) string {
	var sb strings.Builder
	targetID := mentorFreeformMarkID
	assistantLabel := "Mentor"
	if mode == mentorModeGeneric {
		targetID = mentorGenericMarkID
		assistantLabel = "AI"
	}
	msgs := m.mentorMarkMessages(targetID)
	streaming, partial, backendName := m.isMentorStreamingMark(targetID)
	if len(msgs) == 0 && !streaming {
		if mode == mentorModeGeneric {
			sb.WriteString("Ephemeral AI Chat — ask any general question directly. Press `t` to continue in a full Tab 3 agent session, or `s` to open a running agent here.")
		} else if m.buf != nil {
			sb.WriteString(fmt.Sprintf("Ask anything about `%s` (your live unsaved buffer, selection, and LSP errors around the cursor are attached automatically).", m.relPath(m.buf.Path)))
		} else {
			sb.WriteString("Ask Mentor anything about this workspace. Open a file to include live buffer context automatically.")
		}
	} else {
		for idx, msg := range msgs {
			if idx > 0 {
				sb.WriteString("\n\n")
			}
			if msg.Role == "user" {
				c := strings.TrimSpace(msg.Content)
				if strings.Contains(c, "\n") {
					sb.WriteString("**You:**\n\n" + c)
				} else {
					sb.WriteString("**You:** " + c)
				}
			} else {
				sb.WriteString("**" + assistantLabel + ":**\n\n" + strings.TrimSpace(msg.Content))
			}
		}
		if streaming {
			if len(msgs) > 0 {
				sb.WriteString("\n\n")
			}
			if strings.TrimSpace(partial) == "" {
				sb.WriteString(fmt.Sprintf("**%s (%s):** *thinking…*", assistantLabel, backendName))
			} else {
				sb.WriteString(fmt.Sprintf("**%s (%s):**\n\n%s▌", assistantLabel, backendName, strings.TrimSpace(partial)))
			}
		}
	}
	if m.mentorPop != nil && m.mentorPop.mode == mode && m.mentorPop.lastErr != "" {
		sb.WriteString("\n\n---\n\n**Error:** " + m.mentorPop.lastErr)
	}
	return sb.String()
}

func (m Model) mentorPopupRenderedLines(mk *mentor.ResolvedMark, innerW int) []string {
	mp := m.mentorPop
	if mp != nil && mp.isStandalone() {
		targetID := mp.markID
		streaming, partial, _ := m.isMentorStreamingMark(targetID)
		key := mentorPopupCacheKey{
			markID:    targetID,
			msgCount:  len(m.mentorMarkMessages(targetID)),
			streaming: streaming,
			streamLen: len(partial),
			lastErr:   mp.lastErr,
			innerW:    innerW,
			style:     highlight.StyleName(),
		}
		if mp.cacheLines != nil && mp.cacheKey == key {
			return mp.cacheLines
		}
		lines := mdlite.RenderDocument(m.mentorStandaloneMarkdown(mp.mode), max(10, innerW-2))
		mp.cacheKey = key
		mp.cacheLines = lines
		return lines
	}
	streaming, partial, _ := m.isMentorStreamingMark(mk.ID)
	lastErr := ""
	if mp != nil && mp.markID == mk.ID {
		lastErr = mp.lastErr
	}
	key := mentorPopupCacheKey{
		markID:        mk.ID,
		hintsRevealed: mk.HintsRevealed,
		msgCount:      len(m.mentorMarkMessages(mk.ID)),
		streaming:     streaming,
		streamLen:     len(partial),
		lastErr:       lastErr,
		innerW:        innerW,
		style:         highlight.StyleName(),
	}
	if mp != nil && mp.cacheLines != nil && mp.cacheKey == key {
		return mp.cacheLines
	}
	lines := mdlite.RenderDocument(m.mentorPopupMarkdown(mk), max(10, innerW-2))
	if mp != nil {
		mp.cacheKey = key
		mp.cacheLines = lines
	}
	return lines
}

type mentorAnchorKind int

const (
	mentorAnchorNone mentorAnchorKind = iota
	mentorAnchorVisible
	mentorAnchorAbove
	mentorAnchorBelow
)

func (m Model) mentorMarkScreenPos(mk *mentor.ResolvedMark, paneH int) (relRow int, kind mentorAnchorKind) {
	if mk == nil || m.buf == nil || m.tab == nil || m.tab.mdPreview || paneH <= 0 {
		return 0, mentorAnchorNone
	}
	if m.mentorRelPath(m.buf.Path) != mk.File {
		return 0, mentorAnchorNone
	}
	targetLn := mk.LiveLine - 1
	if targetLn < m.top {
		return 0, mentorAnchorAbove
	}
	if targetLn >= m.buf.LineCount() {
		return paneH - 1, mentorAnchorBelow
	}
	if !m.cfg.WordWrap {
		rel := targetLn - m.top
		if rel >= paneH {
			return paneH - 1, mentorAnchorBelow
		}
		return rel, mentorAnchorVisible
	}
	tw := m.textWidth()
	row := 0
	for ln := m.top; ln < targetLn && row < paneH; ln++ {
		chunks, _ := m.wrappedLineLayout(ln, tw)
		row += len(chunks)
	}
	if row >= paneH {
		return paneH - 1, mentorAnchorBelow
	}
	return row, mentorAnchorVisible
}

func (m Model) mentorCursorScreenRow(paneH int) (relRow int, visible bool) {
	if m.buf == nil || m.tab == nil || m.tab.mdPreview || paneH <= 0 {
		return 0, false
	}
	if m.cur.Line < m.top || m.cur.Line >= m.buf.LineCount() {
		return 0, false
	}
	if !m.cfg.WordWrap {
		rel := m.cur.Line - m.top
		if rel < 0 || rel >= paneH {
			return 0, false
		}
		return rel, true
	}
	tw := m.textWidth()
	row := 0
	for ln := m.top; ln < m.cur.Line && row < paneH; ln++ {
		chunks, _ := m.wrappedLineLayout(ln, tw)
		row += len(chunks)
	}
	if row >= paneH {
		return 0, false
	}
	return row, true
}

func (m Model) mentorPopupDimensions(editorW, editorH int) (boxW, innerW, maxBody int) {
	boxW = min(max(30, editorW-4), mentorPopupMaxW)
	capBody := mentorPopupMaxBody
	if m.mentorPop != nil {
		if m.mentorPop.expanded && m.mentorPop.focused {
			boxW = max(30, editorW-4)
			capBody = max(6, editorH-7)
		} else if !m.mentorPop.focused {
			capBody = mentorPopupPinnedMaxBody
		}
		if !m.mentorPop.isStandalone() && !(m.mentorPop.expanded && m.mentorPop.focused) {
			if mk := m.mentorMarkByID(m.mentorPop.markID); mk != nil {
				_, _, paneW, paneH := m.activePaneRect(editorW, editorH)
				if _, kind := m.mentorMarkScreenPos(mk, paneH); kind != mentorAnchorNone && paneW >= 42 {
					wireGap := max(m.gutterWidth(), 4)
					if avail := paneW - wireGap - 1; avail >= 28 {
						boxW = min(boxW, avail)
					}
				}
			}
		}
	}
	innerW = max(1, boxW-2)
	// Reserve 2 rows for border + 1 location header + 2 chat input divider/bar = 5 rows.
	maxBody = min(capBody, max(3, editorH-7))
	return boxW, innerW, maxBody
}

func (m Model) mentorLastAssistantReply(targetID string) string {
	msgs := m.mentorMarkMessages(targetID)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			if c := strings.TrimSpace(msgs[i].Content); c != "" {
				return c
			}
		}
	}
	return ""
}

// extractLastFencedCodeBlock returns the body of the last ```...``` fenced
// code block in markdown text, or "" if none is present.
func extractLastFencedCodeBlock(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	inFence := false
	var cur []string
	var last string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				inFence = true
				cur = cur[:0]
			} else {
				inFence = false
				if body := strings.TrimSpace(strings.Join(cur, "\n")); body != "" {
					last = body
				}
			}
			continue
		}
		if inFence {
			cur = append(cur, line)
		}
	}
	return last
}

// cleanMentorChatText normalizes line endings, expands tabs, and preserves
// newlines so multi-line pasted snippets stay intact in chat prompts.
func cleanMentorChatText(s string) []rune {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r == '\n':
			out = append(out, '\n')
		case r == '\t':
			out = append(out, ' ', ' ')
		case !unicode.IsControl(r) && !isInvisible(r):
			out = append(out, r)
		}
	}
	return out
}

func newMentorChatInput(initial string) *renameBox {
	rs := cleanMentorChatText(initial)
	return &renameBox{
		orig: string(rs),
		text: rs,
		cur:  len(rs),
	}
}

func insertMentorChatText(r *renameBox, s string) {
	if r == nil {
		return
	}
	rs := cleanMentorChatText(s)
	if len(rs) == 0 {
		return
	}
	if r.allSel {
		r.text = rs
		r.cur = len(rs)
		r.allSel = false
		return
	}
	head := append([]rune(nil), r.text[:r.cur]...)
	tail := r.text[r.cur:]
	r.text = append(append(head, rs...), tail...)
	r.cur += len(rs)
}

func renderMentorChatInput(r *renameBox, w int) string {
	if r == nil || w <= 0 {
		return ""
	}
	displayRune := func(ch rune) string {
		if ch == '\n' {
			return "↵"
		}
		return string(ch)
	}
	if r.allSel && len(r.text) > 0 {
		var raw strings.Builder
		for _, ch := range r.text {
			raw.WriteString(displayRune(ch))
		}
		return renameSelStyle.Render(ansi.Truncate(raw.String(), w, "…"))
	}
	start := 0
	cur := max(0, min(r.cur, len(r.text)))
	widthBefore := 0
	for i := 0; i < cur; i++ {
		widthBefore += ansi.StringWidth(displayRune(r.text[i]))
	}
	for start < cur && widthBefore >= w {
		widthBefore -= ansi.StringWidth(displayRune(r.text[start]))
		start++
	}
	var sb strings.Builder
	used := 0
	for i := start; i < len(r.text); i++ {
		s := displayRune(r.text[i])
		cw := ansi.StringWidth(s)
		if cw == 0 {
			cw = 1
		}
		if used+cw > w {
			break
		}
		if i == cur {
			sb.WriteString(renameCurStyle.Render(s))
		} else if r.text[i] == '\n' {
			sb.WriteString(wkDimStyle.Render(s))
		} else {
			sb.WriteString(s)
		}
		used += cw
	}
	if cur >= len(r.text) && used < w {
		sb.WriteString(renameCurStyle.Render(" "))
	}
	return sb.String()
}

func (m Model) mentorChatInputHistory(targetID string) []string {
	msgs := m.mentorMarkMessages(targetID)
	if len(msgs) == 0 {
		return nil
	}
	var hist []string
	for _, msg := range msgs {
		if msg.Role == "user" {
			if c := strings.TrimSpace(msg.Content); c != "" {
				hist = append(hist, c)
			}
		}
	}
	return hist
}

func (m *Model) pasteIntoMentorInput() tea.Cmd {
	mp := m.mentorPop
	if mp == nil || mp.mode == mentorModeAgent {
		return nil
	}
	if mp.input == nil {
		mp.input = newMentorChatInput("")
	}
	s, err := m.clip.Read()
	if err != nil {
		if m.localClip != "" {
			insertMentorChatText(mp.input, m.localClip)
			mp.histActive = false
			mp.histDraft = ""
			return nil
		}
		m.status = "clipboard: " + err.Error() + " (asking the terminal instead)"
		m.awaitingPaste = true
		return tea.ReadClipboard
	}
	insertMentorChatText(mp.input, s)
	mp.histActive = false
	mp.histDraft = ""
	return nil
}

func (m *Model) handleMentorPopupKey(k tea.KeyPressMsg) tea.Cmd {
	mp := m.mentorPop
	if mp == nil || !mp.focused {
		return nil
	}
	if mp.mode == mentorModeAgent {
		return m.handleAgentPopupKey(k)
	}
	stroke, text := k.Keystroke(), k.Text
	var mk *mentor.ResolvedMark
	targetID := mp.markID
	if !mp.isStandalone() {
		mk = m.mentorMarkByID(mp.markID)
		if mk == nil {
			m.mentorPop = nil
			return nil
		}
		targetID = mk.ID
	}
	if mp.input == nil {
		mp.input = newMentorChatInput("")
	}
	streaming, _, _ := m.isMentorStreamingMark(targetID)

	if mp.typing {
		switch stroke {
		case "esc":
			mp.typing = false
			mp.histActive = false
			return nil
		case "tab":
			mp.typing = false
			mp.histActive = false
			return nil
		case "ctrl+v", "ctrl+shift+v":
			return m.pasteIntoMentorInput()
		case "shift+enter", "alt+enter":
			insertMentorChatText(mp.input, "\n")
			mp.histActive = false
			mp.histDraft = ""
			return nil
		case "up":
			hist := m.mentorChatInputHistory(targetID)
			if len(hist) == 0 {
				return nil
			}
			if !mp.histActive {
				mp.histDraft = string(mp.input.text)
				mp.histActive = true
				mp.histIdx = len(hist) - 1
			} else if mp.histIdx > 0 {
				mp.histIdx--
			}
			mp.input = newMentorChatInput(hist[mp.histIdx])
			return nil
		case "down":
			if !mp.histActive {
				return nil
			}
			hist := m.mentorChatInputHistory(targetID)
			if mp.histIdx < len(hist)-1 {
				mp.histIdx++
				mp.input = newMentorChatInput(hist[mp.histIdx])
			} else {
				mp.histActive = false
				mp.histIdx = 0
				mp.input = newMentorChatInput(mp.histDraft)
				mp.histDraft = ""
			}
			return nil
		case "enter":
			q := strings.TrimSpace(string(mp.input.text))
			if q == "" {
				mp.typing = false
				mp.histActive = false
				return nil
			}
			mp.input = newMentorChatInput("")
			mp.histActive = false
			mp.histIdx = 0
			mp.histDraft = ""
			mp.typing = false
			switch mp.mode {
			case mentorModeGeneric:
				return m.sendMentorGenericChat(q)
			case mentorModeFreeform:
				return m.sendMentorFreeformChat(q)
			default:
				return m.sendMentorChat(mk.ID, q)
			}
		case "pgup":
			_, _, maxBody := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
			mp.autoFollow = false
			mp.scroll = max(0, mp.scroll-max(1, maxBody-2))
			return nil
		case "pgdown":
			_, innerW, maxBody := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
			content := m.mentorPopupRenderedLines(mk, innerW)
			maxScroll := max(0, len(content)-maxBody)
			mp.scroll = min(maxScroll, mp.scroll+max(1, maxBody-2))
			mp.autoFollow = mp.scroll >= maxScroll
			return nil
		}
		switch stroke {
		case "left", "right", "home", "end", "ctrl+a":
		default:
			if stroke == "backspace" || stroke == "delete" || stroke == "ctrl+u" || text != "" {
				mp.histActive = false
				mp.histDraft = ""
			}
		}
		mp.input.key(stroke, text)
		return nil
	}

	_, innerW, maxBody := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
	content := m.mentorPopupRenderedLines(mk, innerW)
	maxScroll := max(0, len(content)-maxBody)
	plain := stripPopupLines(content)

	// Output traverse & selection mode (arrow navigation + Meow visual/word/line selection).
	if mp.sel.active {
		mp.autoFollow = false
		if handled, copied := mp.sel.handleKey(stroke, text, plain, &mp.scroll, maxBody, m.meowEnabled()); handled {
			if copied != "" {
				return m.copyPopupText(copied)
			}
			return nil
		}
		switch {
		case stroke == "esc":
			mp.sel = popupSelection{}
		case stroke == "q" || text == "q":
			mp.sel = popupSelection{}
			m.closeMentorPopup(true)
		}
		return nil
	}

	switch {
	case stroke == "esc":
		m.unfocusMentorPopup(true)
	case stroke == "ctrl+c" && streaming:
		m.cancelMentorStream()
		if mp.mode == mentorModeGeneric {
			m.status = "AI Chat: cancelled response"
		} else {
			m.status = "Mentor: cancelled response"
		}
		return nil
	case stroke == "q" || text == "q":
		m.closeMentorPopup(true)
	case stroke == "alt+m" || stroke == "alt+M" || stroke == "alt+shift+m" || stroke == "alt+c" || stroke == "alt+g":
		m.unfocusMentorPopup(true)
	case stroke == "f" || text == "f" || stroke == "v" || text == "v":
		if len(plain) > 0 {
			mp.autoFollow = false
			top := max(0, min(mp.scroll, maxScroll))
			mp.scroll = top
			mp.sel.enterCursor(plain, top)
		}
	case stroke == "left" || stroke == "right":
		if len(plain) > 0 {
			mp.autoFollow = false
			top := max(0, min(mp.scroll, maxScroll))
			mp.scroll = top
			mp.sel.enterCursor(plain, top)
			mp.sel.handleKey(stroke, text, plain, &mp.scroll, maxBody, m.meowEnabled())
		}
	case stroke == "y" || text == "y" || (stroke == "ctrl+c" && !streaming):
		if reply := m.mentorLastAssistantReply(targetID); reply != "" {
			cmd := m.copyText(reply)
			if !strings.HasPrefix(m.status, "clipboard:") {
				m.status = fmt.Sprintf("copied last reply (%d chars)", len([]rune(reply)))
			}
			return cmd
		}
		if len(plain) > 0 {
			return m.copyPopupText(plainPopupAllText(plain))
		}
	case stroke == "Y" || stroke == "shift+y" || text == "Y":
		src := m.mentorLastAssistantReply(targetID)
		if src == "" && mk != nil {
			src = mk.Instructions
		}
		if code := extractLastFencedCodeBlock(src); code != "" {
			cmd := m.copyText(code)
			if !strings.HasPrefix(m.status, "clipboard:") {
				m.status = fmt.Sprintf("copied code block (%d chars)", len([]rune(code)))
			}
			return cmd
		}
		if src != "" {
			return m.copyPopupText(src)
		}
		if len(plain) > 0 {
			return m.copyPopupText(plainPopupAllText(plain))
		}
	case stroke == "z" || text == "z":
		mp.expanded = !mp.expanded
		mp.cacheLines = nil
	case stroke == "enter":
		if mp.isStandalone() {
			mp.typing = true
		} else if m.mentorOriginMoved(mp.origin) {
			m.unfocusMentorPopup(false)
		} else if !m.mentorCursorOnMark(mk) {
			m.jumpToMentorMark(mk.Index, false)
			if m.mentorPop != nil {
				m.unfocusMentorPopup(false)
			}
		} else {
			mp.typing = true
		}
	case stroke == "i" || text == "i" || stroke == "c" || text == "c" || stroke == "tab":
		mp.typing = true
	case stroke == "ctrl+v" || stroke == "ctrl+shift+v":
		mp.typing = true
		return m.pasteIntoMentorInput()
	case mp.mode == mentorModeGeneric && (stroke == "t" || text == "t"):
		return m.promoteAIChatToAgentSession()
	case mp.mode == mentorModeGeneric && (stroke == "s" || text == "s"):
		m.openAgentSessionsPicker()
	case mp.mode != mentorModeGeneric && (stroke == "r" || text == "r"):
		if mp.mode == mentorModeFreeform {
			return m.sendMentorFreeformChat(mentor.ReviewPromptText)
		}
		return m.sendMentorChat(mk.ID, mentor.ReviewPromptText)
	case stroke == "x" || text == "x":
		m.clearMentorMarkChat(targetID)
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		mp.scroll = min(maxScroll, mp.scroll+1)
		mp.autoFollow = mp.scroll >= maxScroll
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		mp.autoFollow = false
		mp.scroll = max(0, mp.scroll-1)
	case stroke == "pgdown" || stroke == "ctrl+d" || stroke == "space" || text == " ":
		mp.scroll = min(maxScroll, mp.scroll+max(1, maxBody-2))
		mp.autoFollow = mp.scroll >= maxScroll
	case stroke == "pgup" || stroke == "ctrl+u":
		mp.autoFollow = false
		mp.scroll = max(0, mp.scroll-max(1, maxBody-2))
	case stroke == "home" || stroke == "g" || text == "g":
		mp.autoFollow = false
		mp.scroll = 0
	case stroke == "end" || stroke == "G" || stroke == "shift+g" || text == "G":
		mp.scroll = maxScroll
		mp.autoFollow = true
	case !mp.isStandalone() && (stroke == "h" || text == "h"):
		if mk.HintsRevealed < len(mk.Hints) {
			mk.HintsRevealed++
			m.mentor.stateDirty = true
			m.flushMentorState()
			updated := m.mentorPopupRenderedLines(mk, innerW)
			mp.scroll = max(0, len(updated)-maxBody)
		} else {
			m.status = "Mentor: no more hints for this mark"
		}
	case !mp.isStandalone() && (stroke == "d" || text == "d"):
		m.toggleCurrentMentorMarkDone()
	case !mp.isStandalone() && (stroke == "n" || text == "n"):
		m.stepMentorMark(1, true)
	case !mp.isStandalone() && (stroke == "p" || text == "p" || stroke == "shift+tab"):
		m.stepMentorMark(-1, true)
	default:
		if _, ok := shiftMovement(stroke); ok && len(plain) > 0 {
			mp.autoFollow = false
			top := max(0, min(mp.scroll, maxScroll))
			mp.scroll = top
			mp.sel.handleKey(stroke, text, plain, &mp.scroll, maxBody, m.meowEnabled())
		}
	}
	return nil
}

func (m *Model) scrollMentorPopup(delta int) {
	mp := m.mentorPop
	if mp == nil {
		return
	}
	if mp.mode == mentorModeAgent {
		if s, _ := m.findAgentSessionByID(mp.agentSessionID); s != nil {
			maxScroll := s.ScrollbackLen()
			// Wheel up (delta < 0) scrolls further back into scrollback.
			mp.agentScroll = max(0, min(maxScroll, mp.agentScroll-delta))
		}
		return
	}
	var mk *mentor.ResolvedMark
	if !mp.isStandalone() {
		mk = m.mentorMarkByID(mp.markID)
		if mk == nil {
			return
		}
	}
	_, innerW, maxBody := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
	content := m.mentorPopupRenderedLines(mk, innerW)
	maxScroll := max(0, len(content)-maxBody)
	if delta < 0 {
		mp.autoFollow = false
	}
	mp.scroll = max(0, min(maxScroll, mp.scroll+delta))
	if mp.scroll >= maxScroll {
		mp.autoFollow = true
	}
}

func (m Model) overlayMentorPopup(lines []string, w int) []string {
	mp := m.mentorPop
	if mp == nil || w < 24 || len(lines) < 7 {
		return lines
	}
	if m.mentorPopupYielded() {
		mp.rectX, mp.rectY, mp.rectW, mp.rectH = 0, 0, 0, 0
		return lines
	}
	if mp.mode == mentorModeAgent {
		return m.overlayAgentSessionPopup(lines, w)
	}
	var mk *mentor.ResolvedMark
	targetID := mp.markID
	if !mp.isStandalone() {
		mk = m.mentorMarkByID(mp.markID)
		if mk == nil {
			return lines
		}
		targetID = mk.ID
	}

	boxW, innerW, maxBody := m.mentorPopupDimensions(w, len(lines))
	content := m.mentorPopupRenderedLines(mk, innerW)
	if len(content) == 0 {
		content = []string{"(no instructions)"}
	}
	rows := min(maxBody, len(content))
	maxScroll := max(0, len(content)-rows)
	top := max(0, min(mp.scroll, maxScroll))
	visible := content[top : top+rows]

	var title string
	switch mp.mode {
	case mentorModeGeneric:
		if mp.focused {
			title = " ◆ AI Chat "
		} else {
			title = " ◇ AI Chat (pinned) "
		}
	case mentorModeFreeform:
		if mp.focused {
			title = " ◆ Mentor Chat "
		} else {
			title = " ◇ Mentor Chat (pinned) "
		}
	default:
		badge := "◆"
		statusTag := "todo"
		if mk.Status == mentor.StatusDone {
			badge = "✓"
			statusTag = "done"
		}
		total := len(m.mentor.marks)
		if mp.focused {
			title = fmt.Sprintf(" %s Mentor [%d/%d] %s (%s) ", badge, mk.Index+1, total, mk.Title, statusTag)
		} else {
			title = fmt.Sprintf(" %s Mentor [%d/%d] %s (pinned) ", badge, mk.Index+1, total, mk.Title)
		}
	}

	if mp.sel.active {
		if mp.sel.selecting {
			title = strings.TrimRight(title, " ") + " (select) "
		} else {
			title = strings.TrimRight(title, " ") + " (browse) "
		}
	}

	streaming, _, _ := m.isMentorStreamingMark(targetID)
	hasChat := len(m.mentorMarkMessages(targetID)) > 0
	canGo := !mp.isStandalone() && (m.mentorOriginMoved(mp.origin) || !m.mentorCursorOnMark(mk))

	var foot string
	switch {
	case !mp.focused:
		switch mp.mode {
		case mentorModeGeneric:
			if streaming {
				foot = " ● responding… · Alt+J/K scroll · Alt+G focus "
			} else {
				foot = " pinned · Alt+J/K scroll · Alt+G focus · Ctrl+K m q close "
			}
		case mentorModeFreeform:
			if streaming {
				foot = " ● responding… · Alt+J/K scroll · Alt+C focus "
			} else {
				foot = " pinned · Alt+J/K scroll · Alt+C focus · Ctrl+K m q close "
			}
		default:
			if streaming {
				foot = " ● responding… · Alt+J/K scroll · Alt+M focus "
			} else {
				foot = " pinned · Alt+J/K scroll · Alt+M focus · Ctrl+K m q close "
			}
		}
	case mp.typing:
		foot = " Enter send · ↑/↓ history · Tab/Esc scroll "
	case mp.sel.active:
		if m.meowEnabled() {
			foot = " hjkl/arrows · w/e/b/x/v select · y copy · Esc exit "
		} else {
			foot = " ←↑↓→ move · Shift+arrows/v select · y/Ctrl+C copy · Esc exit "
		}
	case streaming:
		foot = " ● responding… · Esc edit · Ctrl+C stop · v select "
	case mp.mode == mentorModeGeneric:
		parts := []string{"i chat", "v select", "y copy", "z size", "t → Agents", "s sessions"}
		if hasChat {
			parts = append(parts, "x clear")
		}
		parts = append(parts, "Esc edit", "q close")
		foot = " " + strings.Join(parts, " · ") + " "
	case mp.mode == mentorModeFreeform:
		parts := []string{"i chat", "r review", "v select", "y copy", "z size"}
		if hasChat {
			parts = append(parts, "x clear")
		}
		parts = append(parts, "Esc edit", "q close")
		foot = " " + strings.Join(parts, " · ") + " "
	default:
		parts := []string{"i chat", "r review"}
		if len(mk.Hints) > 0 {
			if hasChat && canGo {
				parts = append(parts, fmt.Sprintf("h %d/%d", mk.HintsRevealed, len(mk.Hints)))
			} else {
				parts = append(parts, fmt.Sprintf("h hint %d/%d", mk.HintsRevealed, len(mk.Hints)))
			}
		}
		doneHint := "d done"
		if mk.Status == mentor.StatusDone {
			doneHint = "d undo"
		}
		parts = append(parts, doneHint, "n/p")
		if hasChat {
			parts = append(parts, "x clear")
		}
		if canGo {
			parts = append(parts, "Enter go")
		}
		parts = append(parts, "v/y/z")
		if m.mentorOriginMoved(mp.origin) {
			parts = append(parts, "Esc back")
		} else {
			parts = append(parts, "Esc edit")
		}
		parts = append(parts, "q close")
		foot = " " + strings.Join(parts, " · ") + " "
	}

	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	relMarkRow, anchorKind := 0, mentorAnchorNone
	if !mp.isStandalone() {
		relMarkRow, anchorKind = m.mentorMarkScreenPos(mk, paneH)
	}

	bodyRows := make([]string, 0, len(visible)+3)
	var locLeft string
	switch mp.mode {
	case mentorModeGeneric:
		locLeft = fmt.Sprintf(" ephemeral  ·  %s", m.mentorBackendLabel())
	case mentorModeFreeform:
		if m.buf != nil {
			locLeft = fmt.Sprintf(" %s:%d  ·  %s", m.relPath(m.buf.Path), m.cur.Line+1, m.mentorBackendLabel())
		} else {
			locLeft = fmt.Sprintf(" workspace  ·  %s", m.mentorBackendLabel())
		}
	default:
		locPrefix := " "
		if anchorKind == mentorAnchorNone {
			locPrefix = " ↗ "
		}
		locLeft = fmt.Sprintf("%s%s:%d  ·  %s", locPrefix, mk.File, mk.LiveLine, m.mentorBackendLabel())
	}
	scrollTag := ""
	if len(content) > rows {
		scrollTag = fmt.Sprintf("%d-%d/%d ", top+1, top+rows, len(content))
	}
	var locLine string
	if scrollTag != "" {
		availLeft := max(1, innerW-ansi.StringWidth(scrollTag)-1)
		leftTrunc := ansi.Truncate(locLeft, availLeft, "…")
		pad := max(1, innerW-ansi.StringWidth(leftTrunc)-ansi.StringWidth(scrollTag))
		locLine = hintStyle.Render(leftTrunc + strings.Repeat(" ", pad) + scrollTag)
	} else {
		locLine = hintStyle.Render(ansi.Truncate(locLeft, innerW, "…"))
	}
	bodyRows = append(bodyRows, boxFill(locLine, innerW))
	var plain [][]rune
	if mp.sel.active && len(content) > 0 {
		plain = stripPopupLines(content)
		mp.sel.cur = clampPopupPos(mp.sel.cur, plain)
		mp.sel.anchor = clampPopupPos(mp.sel.anchor, plain)
	}
	for idx, vl := range visible {
		if mp.sel.active && len(plain) > 0 {
			vl = mp.sel.renderLine(top+idx, vl, plain)
		}
		bodyRows = append(bodyRows, boxFill(" "+vl, innerW))
	}

	borderStyle := pickBoxStyle
	if !mp.focused {
		borderStyle = pickBoxStyle.Foreground(wkDimStyle.GetForeground())
	}
	bodyRows = append(bodyRows, borderStyle.Render(strings.Repeat("─", innerW)))

	var chatBar string
	switch {
	case mp.typing && mp.input != nil:
		chatBar = " " + wkKeyStyle.Render("Ask >") + " " + renderMentorChatInput(mp.input, max(4, innerW-8))
	case streaming:
		if mp.mode == mentorModeGeneric {
			chatBar = " " + mentorTodoStyle.Render("● Responding…")
		} else {
			chatBar = " " + mentorTodoStyle.Render("● Mentor is responding…")
		}
	case mp.mode == mentorModeGeneric:
		chatBar = " " + wkDimStyle.Render("Ask > Ask anything…")
	case mp.mode == mentorModeFreeform:
		chatBar = " " + wkDimStyle.Render("Ask > Ask Mentor anything…")
	default:
		chatBar = " " + wkDimStyle.Render("Ask > Ask Mentor about this mark…")
	}
	bodyRows = append(bodyRows, boxFill(ansi.Truncate(chatBar, innerW, "…"), innerW))

	// Build the rounded modal box (dimmed border when pinned/unfocused).
	tTrunc := ansi.Truncate(title, innerW, "")
	topBorder := borderStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, innerW-ansi.StringWidth(tTrunc))) + "╮")
	fTrunc := ansi.Truncate(foot, innerW, "")
	botBorder := borderStyle.Render("╰" + fTrunc + strings.Repeat("─", max(0, innerW-ansi.StringWidth(fTrunc))) + "╯")
	box := make([]string, 0, len(bodyRows)+2)
	box = append(box, topBorder)
	for _, r := range bodyRows {
		box = append(box, borderStyle.Render("│")+r+borderStyle.Render("│"))
	}
	box = append(box, botBorder)
	boxH := len(box)

	wireGap := max(m.gutterWidth(), 4)
	useAnchor := anchorKind != mentorAnchorNone && paneW >= 42 && paneX+wireGap+boxW <= paneX+paneW
	paneBot := paneY + paneH - 1
	minTop := paneY
	maxTop := max(paneY, paneY+paneH-boxH)

	// Choose box position (dodging active cursor when unfocused/pinned so you can code freely!).
	boxLeft := max(0, (w-boxW)/2)
	if useAnchor {
		boxLeft = paneX + wireGap
	}
	var boxTop int
	if !mp.focused {
		if relCur, curVis := m.mentorCursorScreenRow(paneH); curVis {
			curY := paneY + relCur
			roomAbove := curY - paneY
			roomBelow := paneBot - curY
			if roomBelow >= boxH && (roomBelow >= roomAbove || curY < paneY+paneH/2) {
				boxTop = max(minTop, min(maxTop, paneBot-boxH+1))
			} else if roomAbove >= boxH {
				boxTop = minTop
			} else if roomBelow >= roomAbove {
				boxTop = maxTop
			} else {
				boxTop = minTop
			}
		} else {
			boxTop = max(minTop, min(maxTop, paneY+(paneH-boxH)/2))
		}
	} else if useAnchor && anchorKind == mentorAnchorVisible {
		markY := paneY + relMarkRow
		switch {
		case markY+1+boxH <= paneY+paneH:
			boxTop = markY + 1
		case markY-boxH >= paneY:
			boxTop = markY - boxH
		default:
			boxTop = max(minTop, min(maxTop, paneY+(paneH-boxH)/2))
		}
	} else {
		boxTop = max(minTop, min(maxTop, paneY+(paneH-boxH)/2))
	}
	boxBot := boxTop + boxH - 1
	mp.rectX, mp.rectY, mp.rectW, mp.rectH = boxLeft, boxTop, boxW, boxH

	out := append([]string(nil), lines...)
	for i, b := range box {
		r := boxTop + i
		if r < 0 || r >= len(out) {
			continue
		}
		out[r] = spliceOverlay(out[r], boxLeft, b, boxW, w)
	}

	if !useAnchor {
		return out
	}

	markY := paneY + relMarkRow
	anchorX := paneX
	dashLen := boxLeft - anchorX - 1
	if dashLen >= 1 {
		baseStyle := mentorTodoStyle
		if mk.Status == mentor.StatusDone {
			baseStyle = mentorDoneStyle
		}
		if !mp.focused {
			baseStyle = wkDimStyle
		}
		wireStyle := baseStyle.Background(editorBgStyle.GetBackground())
		jointStyle := baseStyle.Background(pickBoxStyle.GetBackground())

		switch anchorKind {
		case mentorAnchorAbove:
			joinY := min(boxBot-1, boxTop+1)
			if paneY >= 0 && paneY < len(out) {
				out[paneY] = spliceOverlay(out[paneY], anchorX, wireStyle.Render("▲"), 1, w)
			}
			for r := paneY + 1; r < joinY; r++ {
				if r >= 0 && r < len(out) {
					out[r] = spliceOverlay(out[r], anchorX, wireStyle.Render("│"), 1, w)
				}
			}
			if joinY >= 0 && joinY < len(out) {
				wire := wireStyle.Render("╰"+strings.Repeat("─", dashLen)) + jointStyle.Render("┤")
				out[joinY] = spliceOverlay(out[joinY], anchorX, wire, dashLen+2, w)
			}
		case mentorAnchorBelow:
			joinY := max(boxTop+1, boxBot-1)
			if joinY >= 0 && joinY < len(out) {
				wire := wireStyle.Render("╭"+strings.Repeat("─", dashLen)) + jointStyle.Render("┤")
				out[joinY] = spliceOverlay(out[joinY], anchorX, wire, dashLen+2, w)
			}
			for r := joinY + 1; r < paneBot; r++ {
				if r >= 0 && r < len(out) {
					out[r] = spliceOverlay(out[r], anchorX, wireStyle.Render("│"), 1, w)
				}
			}
			if paneBot >= 0 && paneBot < len(out) {
				out[paneBot] = spliceOverlay(out[paneBot], anchorX, wireStyle.Render("▼"), 1, w)
			}
		case mentorAnchorVisible:
			joinY := max(boxTop+1, min(boxBot-1, markY))
			switch {
			case markY == joinY:
				wire := wireStyle.Render(strings.Repeat("─", dashLen)) + jointStyle.Render("┤")
				out[joinY] = spliceOverlay(out[joinY], anchorX+1, wire, dashLen+1, w)
			case markY < joinY:
				for r := markY + 1; r < joinY; r++ {
					if r >= 0 && r < len(out) {
						out[r] = spliceOverlay(out[r], anchorX, wireStyle.Render("│"), 1, w)
					}
				}
				wire := wireStyle.Render("╰"+strings.Repeat("─", dashLen)) + jointStyle.Render("┤")
				out[joinY] = spliceOverlay(out[joinY], anchorX, wire, dashLen+2, w)
			default:
				for r := joinY + 1; r < markY; r++ {
					if r >= 0 && r < len(out) {
						out[r] = spliceOverlay(out[r], anchorX, wireStyle.Render("│"), 1, w)
					}
				}
				wire := wireStyle.Render("╭"+strings.Repeat("─", dashLen)) + jointStyle.Render("┤")
				out[joinY] = spliceOverlay(out[joinY], anchorX, wire, dashLen+2, w)
			}
		}
	}
	return out
}

func spliceOverlay(line string, col int, insert string, insertW, totalW int) string {
	left := ansi.Truncate(line, col, "")
	if lw := ansi.StringWidth(left); lw < col {
		left += strings.Repeat(" ", col-lw)
	}
	right := ansi.TruncateLeft(line, col+insertW, "")
	return padRight(ansi.Truncate(left+insert+right, totalW, ""), totalW)
}

// --- Marks List & Guide Switcher Picker ---

func (m *Model) refilterMentorPicker(p *mentorPicker) {
	if p == nil || m.mentor == nil {
		return
	}
	q := strings.TrimSpace(string(p.input.text))
	p.filtered = p.filtered[:0]

	if p.mode == mentorPickMarks {
		type scored struct {
			idx   int
			score int
		}
		var matches []scored
		for i, mk := range m.mentor.marks {
			if q == "" {
				p.filtered = append(p.filtered, i)
				continue
			}
			hay := fmt.Sprintf("%d %s %s %s", mk.Index+1, mk.Title, mk.File, mk.Status)
			if sc, _, ok := fuzzy.Match(q, hay); ok {
				matches = append(matches, scored{i, sc})
			}
		}
		if q != "" {
			for i := 1; i < len(matches); i++ {
				for j := i; j > 0 && matches[j].score > matches[j-1].score; j-- {
					matches[j], matches[j-1] = matches[j-1], matches[j]
				}
			}
			for _, mc := range matches {
				p.filtered = append(p.filtered, mc.idx)
			}
		}
	} else if p.mode == mentorPickSessions {
		// Entry -1 represents "+ New AI Chat (ephemeral)"; 0..N-1 index m.agentView.sessions.
		if q == "" {
			p.filtered = append(p.filtered, -1)
		} else if _, _, ok := fuzzy.Match(q, "new ai chat ephemeral"); ok {
			p.filtered = append(p.filtered, -1)
		}
		if m.agentView != nil {
			for i, s := range m.agentView.sessions {
				if q == "" {
					p.filtered = append(p.filtered, i)
					continue
				}
				hay := fmt.Sprintf("%s #%d %s", s.Name(), s.ID, s.PresetID)
				if _, _, ok := fuzzy.Match(q, hay); ok {
					p.filtered = append(p.filtered, i)
				}
			}
		}
	} else if p.mode == mentorPickBackends {
		for i, opt := range p.backends {
			if q == "" {
				p.filtered = append(p.filtered, i)
				continue
			}
			hay := opt.ID + " " + opt.Label + " " + opt.Detail
			if _, _, ok := fuzzy.Match(q, hay); ok {
				p.filtered = append(p.filtered, i)
			}
		}
	} else {
		for i, g := range m.mentor.guides {
			if q == "" {
				p.filtered = append(p.filtered, i)
				continue
			}
			hay := g.Title + " " + g.ID + " " + g.Summary
			if _, _, ok := fuzzy.Match(q, hay); ok {
				p.filtered = append(p.filtered, i)
			}
		}
		if m.mentor.activeIdx >= 0 && q == "" {
			p.filtered = append(p.filtered, -1) // Clear active guide
		}
	}

	if p.sel >= len(p.filtered) {
		p.sel = max(0, len(p.filtered)-1)
	}
	if p.top > p.sel {
		p.top = p.sel
	}
	if p.mode == mentorPickMarks && q == "" && m.buf != nil {
		if mk := m.mentorMarkAtLine(m.cur.Line); mk != nil {
			p.sel = mk.Index
		} else {
			for i, mk := range m.mentor.marks {
				if mk.Status != mentor.StatusDone {
					p.sel = i
					break
				}
			}
		}
	}
	p.clampScroll()
}

func (p *mentorPicker) clampScroll() {
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+mentorPickerMaxRow {
		p.top = p.sel - mentorPickerMaxRow + 1
	}
}

func (m *Model) handleMentorPickerKey(stroke, text string) tea.Cmd {
	p := m.mentorPick
	if p == nil {
		return nil
	}
	switch stroke {
	case "esc":
		m.mentorPick = nil
		return nil
	case "up", "ctrl+p":
		if p.sel > 0 {
			p.sel--
			p.clampScroll()
		}
		return nil
	case "down", "ctrl+n":
		if p.sel+1 < len(p.filtered) {
			p.sel++
			p.clampScroll()
		}
		return nil
	case "pgup":
		p.sel = max(0, p.sel-mentorPickerMaxRow)
		p.clampScroll()
		return nil
	case "pgdown":
		if len(p.filtered) > 0 {
			p.sel = min(len(p.filtered)-1, p.sel+mentorPickerMaxRow)
			p.clampScroll()
		}
		return nil
	case "enter":
		if len(p.filtered) == 0 {
			m.mentorPick = nil
			return nil
		}
		chosen := p.filtered[p.sel]
		mode := p.mode
		origin := p.origin
		m.mentorPick = nil
		if mode == mentorPickMarks {
			m.jumpToMentorMarkWithOrigin(chosen, true, origin)
		} else if mode == mentorPickSessions {
			if chosen < 0 {
				m.openMentorGenericChat()
			} else if m.agentView != nil && chosen < len(m.agentView.sessions) {
				m.openAgentSessionPopup(m.agentView.sessions[chosen].ID)
			}
		} else if mode == mentorPickBackends {
			if chosen >= 0 && chosen < len(p.backends) {
				m.applyMentorBackendOption(p.backends[chosen])
			}
		} else if chosen < 0 {
			m.clearMentorGuide()
		} else {
			m.selectMentorGuide(chosen)
			g := m.mentor.guides[chosen]
			m.status = fmt.Sprintf("Mentor: %s (%d marks)", g.Title, len(m.mentor.marks))
			m.stepMentorMark(1, false)
		}
		return nil
	}

	// Quick toggle done with 'd' when filter query is empty in Marks mode.
	if p.mode == mentorPickMarks && len(p.input.text) == 0 && (stroke == "d" || text == "d") && len(p.filtered) > 0 {
		idx := p.filtered[p.sel]
		if idx >= 0 && idx < len(m.mentor.marks) {
			mk := m.mentor.marks[idx]
			if mk.Status == mentor.StatusDone {
				mk.Status = mentor.StatusTodo
			} else {
				mk.Status = mentor.StatusDone
			}
			m.mentor.stateDirty = true
			m.flushMentorState()
		}
		return nil
	}

	p.input.key(stroke, text)
	m.refilterMentorPicker(p)
	return nil
}

func (m Model) overlayMentorPicker(lines []string, w int) []string {
	p := m.mentorPick
	if p == nil || m.mentor == nil || w < 24 || len(lines) < 6 {
		return lines
	}
	boxW := min(max(30, w-4), 76)
	inner := max(1, boxW-2)

	var title, foot string
	if p.mode == mentorPickMarks {
		done, total := m.mentorProgress()
		gTitle := "Mentor"
		if m.mentor.activeIdx >= 0 && m.mentor.activeIdx < len(m.mentor.guides) {
			gTitle = m.mentor.guides[m.mentor.activeIdx].Title
		}
		title = fmt.Sprintf(" Mentor Marks: %s (%d/%d) ", gTitle, done, total)
		foot = " Enter jump & open · d toggle done · Esc close "
	} else if p.mode == mentorPickSessions {
		title = " AI Chat & Running Agents "
		foot = " Enter open in Editor popup · Esc close "
	} else if p.mode == mentorPickBackends {
		title = " Mentor Chat Backend "
		foot = " Enter select · Esc close "
	} else {
		title = " Switch Mentor Guide "
		foot = " Enter select · Esc close "
	}

	rows := make([]string, 0, mentorPickerMaxRow+2)
	prompt := " > " + renderGitInput(p.input, max(4, inner-4))
	rows = append(rows, boxFill(prompt, inner))
	rows = append(rows, pickBoxStyle.Render(strings.Repeat("─", inner)))

	if len(p.filtered) == 0 {
		rows = append(rows, boxFill(" "+wkDimStyle.Render("(no matches)"), inner))
	} else {
		end := min(len(p.filtered), p.top+mentorPickerMaxRow)
		for i := p.top; i < end; i++ {
			idx := p.filtered[i]
			selected := i == p.sel
			var rowText string
			if p.mode == mentorPickMarks {
				mk := m.mentor.marks[idx]
				icon := "◆"
				if mk.Status == mentor.StatusDone {
					icon = "✓"
				}
				loc := fmt.Sprintf("%s:%d", mk.File, mk.LiveLine)
				raw := fmt.Sprintf(" %s %d. %s  %s", icon, mk.Index+1, mk.Title, loc)
				rowText = ansi.Truncate(raw, inner, "…")
			} else if p.mode == mentorPickSessions {
				if idx < 0 {
					rowText = " + New AI Chat (ephemeral)"
				} else if m.agentView != nil && idx < len(m.agentView.sessions) {
					s := m.agentView.sessions[idx]
					stIcon, stName := "●", "running"
					switch s.Status(time.Now()) {
					case term.StatusWaiting:
						stIcon, stName = "◉", "waiting"
					case term.StatusExited:
						stIcon, stName = "○", "exited"
					case term.StatusFailed:
						stIcon, stName = "✗", "failed"
					}
					raw := fmt.Sprintf(" %s %s  #%d [%s]", stIcon, s.Name(), s.ID, stName)
					rowText = ansi.Truncate(raw, inner, "…")
				}
			} else if p.mode == mentorPickBackends {
				opt := p.backends[idx]
				activeID := m.cfg.Mentor.Backend
				if activeID == "" {
					activeID = "auto"
				}
				activeMark := " "
				if opt.ID == activeID {
					activeMark = "●"
				}
				raw := fmt.Sprintf(" %s %s  —  %s", activeMark, opt.Label, opt.Detail)
				rowText = ansi.Truncate(raw, inner, "…")
			} else if idx < 0 {
				rowText = " × Clear active Mentor guide"
			} else {
				g := m.mentor.guides[idx]
				srcTag := "local"
				if g.Shared {
					srcTag = "repo"
				}
				activeMark := " "
				if idx == m.mentor.activeIdx {
					activeMark = "●"
				}
				raw := fmt.Sprintf(" %s %s [%s · %d marks]", activeMark, g.Title, srcTag, len(g.Marks))
				rowText = ansi.Truncate(raw, inner, "…")
			}
			if selected {
				pad := max(0, inner-ansi.StringWidth(rowText))
				rows = append(rows, pickSelStyle.Render(rowText+strings.Repeat(" ", pad)))
			} else {
				rows = append(rows, boxFill(rowText, inner))
			}
		}
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}
