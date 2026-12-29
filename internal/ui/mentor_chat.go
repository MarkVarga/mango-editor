package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/mentor"
)

// mentorChatEventMsg wakes Bubble Tea when the active Mentor chat stream emits
// new tokens or finishes.
type mentorChatEventMsg struct {
	seq int
}

type mentorChatStream struct {
	seq         int
	markID      string
	backendName string
	cancel      context.CancelFunc
	notifyCh    chan struct{}

	mu        sync.Mutex
	text      strings.Builder
	sessionID string
	done      bool
	err       error
}

func (s *mentorChatStream) appendDelta(delta string) {
	s.mu.Lock()
	s.text.WriteString(delta)
	s.mu.Unlock()
	select {
	case s.notifyCh <- struct{}{}:
	default:
	}
}

func (s *mentorChatStream) finish(sessionID string, err error) {
	s.mu.Lock()
	s.sessionID = sessionID
	s.err = err
	s.done = true
	s.mu.Unlock()
	select {
	case s.notifyCh <- struct{}{}:
	default:
	}
}

func (s *mentorChatStream) snapshot() (text, sessionID string, done bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String(), s.sessionID, s.done, s.err
}

func waitMentorChatEvent(seq int, ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		<-ch
		// Coalesce rapid token deltas to ~30fps so the TUI stays silky smooth.
		time.Sleep(33 * time.Millisecond)
		select {
		case <-ch:
		default:
		}
		return mentorChatEventMsg{seq: seq}
	}
}

func (m *Model) resolveMentorBackend() (mentor.ChatBackend, error) {
	if m.mentor != nil && m.mentor.backendFactory != nil {
		return m.mentor.backendFactory(m.cfg.Mentor)
	}
	return mentor.ResolveBackend(m.cfg.Mentor)
}

func (m Model) mentorBackendLabel() string {
	if mw := m.mentor; mw != nil {
		if mw.backendLabelInit && mw.backendLabelCfg == m.cfg.Mentor {
			return mw.backendLabel
		}
		b, err := m.resolveMentorBackend()
		label := "unconfigured (Ctrl+K m b)"
		if err == nil {
			label = b.Name()
		}
		mw.backendLabel = label
		mw.backendLabelCfg = m.cfg.Mentor
		mw.backendLabelInit = true
		return label
	}
	b, err := m.resolveMentorBackend()
	if err != nil {
		return "unconfigured (Ctrl+K m b)"
	}
	return b.Name()
}

func (m *Model) cancelMentorStream() {
	if m.mentor == nil || m.mentor.activeStream == nil {
		return
	}
	if m.mentor.activeStream.cancel != nil {
		m.mentor.activeStream.cancel()
	}
	m.mentor.activeStream = nil
}

func (m Model) mentorMarkState(markID string) *mentor.MarkState {
	if m.mentor == nil || m.mentor.state.Marks == nil {
		return nil
	}
	return m.mentor.state.Marks[markID]
}

func (m *Model) ensureMentorMarkState(markID string) *mentor.MarkState {
	mw := m.ensureMentorWorkspace()
	if mw.state.Marks == nil {
		mw.state.Marks = map[string]*mentor.MarkState{}
	}
	ms := mw.state.Marks[markID]
	if ms == nil {
		ms = &mentor.MarkState{Status: mentor.StatusTodo}
		mw.state.Marks[markID] = ms
	}
	return ms
}

func (m Model) mentorMarkMessages(markID string) []mentor.Message {
	if markID == mentorFreeformMarkID {
		if m.mentor == nil {
			return nil
		}
		return m.mentor.freeformMsgs
	}
	if markID == mentorGenericMarkID {
		if m.mentor == nil {
			return nil
		}
		return m.mentor.genericMsgs
	}
	ms := m.mentorMarkState(markID)
	if ms == nil {
		return nil
	}
	return ms.Messages
}

func (m *Model) clearMentorMarkChat(markID string) {
	if m.mentor == nil {
		return
	}
	if m.mentor.activeStream != nil && m.mentor.activeStream.markID == markID {
		m.cancelMentorStream()
	}
	if markID == mentorFreeformMarkID {
		m.mentor.freeformMsgs = nil
		if m.mentorPop != nil && m.mentorPop.mode == mentorModeFreeform {
			m.mentorPop.lastErr = ""
			m.mentorPop.scroll = 0
			m.mentorPop.cacheLines = nil
		}
		m.status = "Mentor: cleared chat history"
		return
	}
	if markID == mentorGenericMarkID {
		m.mentor.genericMsgs = nil
		if m.mentorPop != nil && m.mentorPop.mode == mentorModeGeneric {
			m.mentorPop.lastErr = ""
			m.mentorPop.scroll = 0
			m.mentorPop.cacheLines = nil
		}
		m.status = "Quick Chat: cleared history"
		return
	}
	if ms := m.mentorMarkState(markID); ms != nil {
		ms.Messages = nil
		ms.SessionID = ""
		m.mentor.stateDirty = true
		m.flushMentorState()
	}
	if m.mentorPop != nil && m.mentorPop.markID == markID {
		m.mentorPop.lastErr = ""
		m.mentorPop.scroll = 0
		m.mentorPop.cacheLines = nil
	}
	m.status = "Mentor: cleared chat history for this mark"
}

// buildMentorChatRequest constructs a strictly mark-scoped ChatRequest with
// live unsaved buffer context and overlapping LSP diagnostics.
func (m Model) buildMentorChatRequest(mk *mentor.ResolvedMark, prompt string) mentor.ChatRequest {
	mw := m.mentor
	var g mentor.Guide
	if mw != nil && mw.activeIdx >= 0 && mw.activeIdx < len(mw.guides) {
		g = mw.guides[mw.activeIdx]
	}

	persona := strings.TrimSpace(m.cfg.Mentor.Persona)
	if persona == "" {
		persona = strings.TrimSpace(g.Tone)
	}

	// Read live unsaved buffer if open in any tab; otherwise fall back to disk.
	var lines []string
	var diagKey string
	targetAbs := filepath.Join(m.root, filepath.FromSlash(mk.File))
	for _, t := range m.tabs {
		if t.buf != nil && lsp.SamePath(t.buf.Path, targetAbs) {
			lines = bufferAllLines(t.buf)
			diagKey = t.bufKey
			break
		}
	}
	if len(lines) == 0 {
		if data, err := os.ReadFile(targetAbs); err == nil {
			lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		}
	}

	snippet := mentor.FormatCodeSnippet(lines, mk.LiveLine, mk.LiveEndLine, 25)

	// Collect LSP diagnostics overlapping the snippet window.
	var diags []string
	if m.lsp != nil && diagKey != "" {
		lo := max(0, mk.LiveLine-1-25)
		hi := mk.LiveEndLine - 1 + 25
		for _, d := range m.lsp.diags[diagKey] {
			if d.Range.Start.Line < lo || d.Range.Start.Line > hi {
				continue
			}
			sev := severityName(d.Severity)
			msg := strings.TrimSpace(strings.ReplaceAll(d.Message, "\n", " "))
			if msg != "" {
				diags = append(diags, fmt.Sprintf("Line %d [%s]: %s", d.Range.Start.Line+1, sev, msg))
			}
		}
	}

	var history []mentor.Message
	var sessionID string
	if ms := m.mentorMarkState(mk.ID); ms != nil {
		history = append([]mentor.Message(nil), ms.Messages...)
		sessionID = ms.SessionID
	}

	return mentor.ChatRequest{
		ProjectRoot:  m.root,
		GuideTitle:   g.Title,
		GuideSummary: g.Summary,
		Strictness:   g.Strictness,
		Persona:      persona,
		Mark:         *mk,
		CodeSnippet:  snippet,
		Diagnostics:  diags,
		History:      history,
		UserPrompt:   prompt,
		SessionID:    sessionID,
	}
}

// sendMentorChat launches an asynchronous streaming Mentor reply for markID.
func (m *Model) sendMentorChat(markID, prompt string) tea.Cmd {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil
	}
	mk := m.mentorMarkByID(markID)
	if mk == nil {
		return nil
	}
	backend, err := m.resolveMentorBackend()
	if err != nil {
		if m.mentorPop != nil {
			m.mentorPop.lastErr = err.Error()
		}
		m.status = "Mentor: " + err.Error()
		return nil
	}

	// Cancel any previous in-flight stream before starting a new turn.
	m.cancelMentorStream()

	req := m.buildMentorChatRequest(mk, prompt)

	// Append user message to THIS mark's isolated history immediately.
	ms := m.ensureMentorMarkState(mk.ID)
	ms.Messages = append(ms.Messages, mentor.Message{Role: "user", Content: prompt})
	m.mentor.stateDirty = true
	m.flushMentorState()

	ctx, cancel := context.WithCancel(context.Background())
	m.mentor.streamSeq++
	st := &mentorChatStream{
		seq:         m.mentor.streamSeq,
		markID:      mk.ID,
		backendName: backend.Name(),
		cancel:      cancel,
		notifyCh:    make(chan struct{}, 1),
	}
	m.mentor.activeStream = st
	if m.mentorPop != nil && m.mentorPop.markID == mk.ID {
		m.mentorPop.lastErr = ""
		m.mentorPop.autoFollow = true
		m.mentorPop.typing = false
	}

	go func() {
		sid, streamErr := backend.Stream(ctx, req, func(delta string) {
			st.appendDelta(delta)
		})
		st.finish(sid, streamErr)
	}()

	return waitMentorChatEvent(st.seq, st.notifyCh)
}

// buildMentorFreeformRequest builds a ChatRequest scoped to the active editor
// buffer around the cursor (or selection) plus live LSP diagnostics.
func (m Model) buildMentorFreeformRequest(prompt string) mentor.ChatRequest {
	persona := strings.TrimSpace(m.cfg.Mentor.Persona)
	var snippet string
	var diags []string
	fileRel := ""
	start1, end1 := 1, 1

	if m.buf != nil {
		fileRel = m.mentorRelPath(m.buf.Path)
		if fileRel == "" {
			fileRel = filepath.Base(m.buf.Path)
		}
		lines := bufferAllLines(m.buf)
		start1 = m.cur.Line + 1
		end1 = start1
		if s, e, ok := m.selection(); ok {
			start1 = s.Line + 1
			end1 = e.Line + 1
		}
		snippet = mentor.FormatCodeSnippet(lines, start1, end1, 25)
		if m.lsp != nil && m.tab != nil && m.tab.bufKey != "" {
			lo := max(0, start1-1-25)
			hi := end1 - 1 + 25
			for _, d := range m.lsp.diags[m.tab.bufKey] {
				if d.Range.Start.Line < lo || d.Range.Start.Line > hi {
					continue
				}
				sev := severityName(d.Severity)
				msg := strings.TrimSpace(strings.ReplaceAll(d.Message, "\n", " "))
				if msg != "" {
					diags = append(diags, fmt.Sprintf("Line %d [%s]: %s", d.Range.Start.Line+1, sev, msg))
				}
			}
		}
	}

	var history []mentor.Message
	if m.mentor != nil {
		history = append([]mentor.Message(nil), m.mentor.freeformMsgs...)
	}

	return mentor.ChatRequest{
		ProjectRoot: m.root,
		GuideTitle:  "Editor Chat",
		Strictness:  "balanced",
		Persona:     persona,
		Mark: mentor.ResolvedMark{
			Mark: mentor.Mark{
				ID:           mentorFreeformMarkID,
				Order:        1,
				File:         fileRel,
				Title:        "In-editor chat",
				Instructions: "Answer the user's question about the current code concisely and collaboratively without modifying files.",
			},
			LiveLine:    start1,
			LiveEndLine: end1,
		},
		CodeSnippet: snippet,
		Diagnostics: diags,
		History:     history,
		UserPrompt:  prompt,
	}
}

func (m *Model) sendMentorFreeformChat(prompt string) tea.Cmd {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil
	}
	mw := m.ensureMentorWorkspace()
	backend, err := m.resolveMentorBackend()
	if err != nil {
		if m.mentorPop != nil {
			m.mentorPop.lastErr = err.Error()
		}
		m.status = "Mentor: " + err.Error()
		return nil
	}

	m.cancelMentorStream()
	req := m.buildMentorFreeformRequest(prompt)
	mw.freeformMsgs = append(mw.freeformMsgs, mentor.Message{Role: "user", Content: prompt})

	ctx, cancel := context.WithCancel(context.Background())
	mw.streamSeq++
	st := &mentorChatStream{
		seq:         mw.streamSeq,
		markID:      mentorFreeformMarkID,
		backendName: backend.Name(),
		cancel:      cancel,
		notifyCh:    make(chan struct{}, 1),
	}
	mw.activeStream = st
	if m.mentorPop != nil && m.mentorPop.mode == mentorModeFreeform {
		m.mentorPop.lastErr = ""
		m.mentorPop.autoFollow = true
		m.mentorPop.typing = false
	}

	go func() {
		sid, streamErr := backend.Stream(ctx, req, func(delta string) {
			st.appendDelta(delta)
		})
		st.finish(sid, streamErr)
	}()

	return waitMentorChatEvent(st.seq, st.notifyCh)
}

func (m *Model) sendMentorGenericChat(prompt string) tea.Cmd {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil
	}
	mw := m.ensureMentorWorkspace()
	backend, err := m.resolveMentorBackend()
	if err != nil {
		if m.mentorPop != nil {
			m.mentorPop.lastErr = err.Error()
		}
		m.status = "Quick Chat: " + err.Error()
		return nil
	}

	m.cancelMentorStream()
	req := mentor.ChatRequest{
		Generic:     true,
		ProjectRoot: m.root,
		History:     append([]mentor.Message(nil), mw.genericMsgs...),
		UserPrompt:  prompt,
	}
	mw.genericMsgs = append(mw.genericMsgs, mentor.Message{Role: "user", Content: prompt})

	ctx, cancel := context.WithCancel(context.Background())
	mw.streamSeq++
	st := &mentorChatStream{
		seq:         mw.streamSeq,
		markID:      mentorGenericMarkID,
		backendName: backend.Name(),
		cancel:      cancel,
		notifyCh:    make(chan struct{}, 1),
	}
	mw.activeStream = st
	if m.mentorPop != nil && m.mentorPop.mode == mentorModeGeneric {
		m.mentorPop.lastErr = ""
		m.mentorPop.autoFollow = true
		m.mentorPop.typing = false
	}

	go func() {
		sid, streamErr := backend.Stream(ctx, req, func(delta string) {
			st.appendDelta(delta)
		})
		st.finish(sid, streamErr)
	}()

	return waitMentorChatEvent(st.seq, st.notifyCh)
}

func (m *Model) handleMentorChatEvent(msg mentorChatEventMsg) tea.Cmd {
	if m.mentor == nil || m.mentor.activeStream == nil || m.mentor.activeStream.seq != msg.seq {
		return nil
	}
	st := m.mentor.activeStream
	text, sid, done, err := st.snapshot()
	if !done {
		if m.mentorPop != nil && m.mentorPop.markID == st.markID && m.mentorPop.autoFollow {
			m.scrollMentorPopupToBottom()
		}
		return waitMentorChatEvent(st.seq, st.notifyCh)
	}

	m.mentor.activeStream = nil
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			if m.mentorPop != nil && m.mentorPop.markID == st.markID {
				m.mentorPop.lastErr = err.Error()
				m.scrollMentorPopupToBottom()
			}
			m.status = "Mentor chat error: " + err.Error()
		}
		return nil
	}

	reply := strings.TrimSpace(text)
	if reply != "" {
		switch st.markID {
		case mentorFreeformMarkID:
			m.mentor.freeformMsgs = append(m.mentor.freeformMsgs, mentor.Message{Role: "assistant", Content: reply})
		case mentorGenericMarkID:
			m.mentor.genericMsgs = append(m.mentor.genericMsgs, mentor.Message{Role: "assistant", Content: reply})
		default:
			ms := m.ensureMentorMarkState(st.markID)
			ms.Messages = append(ms.Messages, mentor.Message{Role: "assistant", Content: reply})
			if sid != "" {
				ms.SessionID = sid
			}
			m.mentor.stateDirty = true
			m.flushMentorState()
		}
	}
	if m.mentorPop != nil && m.mentorPop.markID == st.markID && m.mentorPop.autoFollow {
		m.scrollMentorPopupToBottom()
	}
	// Reload any open files and file tree changes that the AI backend made on disk immediately.
	m.checkActiveDisk()
	return m.pollTreeRefresh()
}

func (m *Model) scrollMentorPopupToBottom() {
	mp := m.mentorPop
	if mp == nil {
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
	mp.scroll = max(0, len(content)-maxBody)
}

func (m Model) isMentorStreamingMark(markID string) (streaming bool, partial string, backendName string) {
	if m.mentor == nil || m.mentor.activeStream == nil || m.mentor.activeStream.markID != markID {
		return false, "", ""
	}
	text, _, done, _ := m.mentor.activeStream.snapshot()
	if done {
		return false, "", ""
	}
	return true, text, m.mentor.activeStream.backendName
}

func (m *Model) openMentorBackendPicker() {
	m.ensureMentorWorkspace()
	m.clearTransientPopupsForMentor()
	m.mentorPop = nil
	opts := mentor.ListBackendOptions(m.cfg.Mentor)
	p := &mentorPicker{
		mode:     mentorPickBackends,
		input:    newRenameBox(""),
		backends: opts,
	}
	m.refilterMentorPicker(p)
	m.mentorPick = p
}

func (m *Model) applyMentorBackendOption(opt mentor.BackendOption) {
	if opt.CfgPatch != nil {
		opt.CfgPatch(&m.cfg.Mentor)
	}
	if m.mentor != nil {
		m.mentor.backendLabelInit = false
	}
	if m.recordState {
		_ = config.Save(m.cfg)
	}
	m.status = fmt.Sprintf("Mentor backend: %s", opt.Label)
}
