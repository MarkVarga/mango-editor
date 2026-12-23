package ui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/git"
)

func (m *Model) applyGitStashes(msg gitStashesMsg) {
	if m.gitView == nil {
		m.gitView = newGitWorkspace()
	}
	if msg.err != nil {
		m.status = "git stash list: " + msg.err.Error()
		return
	}
	m.gitView.stash = &gitStashModal{
		entries: msg.entries,
		sel:     0,
	}
}

func (m *Model) handleGitStashKey(stroke, text string) tea.Cmd {
	gv := m.gitView
	st := gv.stash
	if st == nil {
		return nil
	}
	if st.pushing {
		submit, cancel := st.pushIn.key(stroke, text)
		if cancel {
			st.pushing = false
			st.pushIn = nil
			st.err = ""
			return nil
		}
		if submit {
			msg := strings.TrimSpace(string(st.pushIn.text))
			gv.stash = nil
			gv.busyMsg = "stashing..."
			root := m.gitRoot
			return func() tea.Msg {
				out, err := git.StashPush(context.Background(), root, msg, true)
				return gitOpDoneMsg{status: out, err: err}
			}
		}
		return nil
	}

	switch {
	case stroke == "esc" || stroke == "q" || text == "q":
		gv.stash = nil
		return nil
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		if st.sel > 0 {
			st.sel--
		}
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		if st.sel+1 < len(st.entries) {
			st.sel++
		}
	case stroke == "n" || text == "n" || stroke == "s" || text == "s":
		st.pushing = true
		st.pushIn = newRenameBox("")
		st.err = ""
	case stroke == "enter" || stroke == "p" || text == "p":
		if len(st.entries) == 0 {
			return nil
		}
		ref := st.entries[st.sel].Ref
		gv.stash = nil
		gv.busyMsg = "popping " + ref + "..."
		root := m.gitRoot
		return func() tea.Msg {
			out, err := git.StashPop(context.Background(), root, ref)
			return gitOpDoneMsg{status: out, err: err}
		}
	case stroke == "a" || text == "a":
		if len(st.entries) == 0 {
			return nil
		}
		ref := st.entries[st.sel].Ref
		gv.stash = nil
		gv.busyMsg = "applying " + ref + "..."
		root := m.gitRoot
		return func() tea.Msg {
			out, err := git.StashApply(context.Background(), root, ref)
			return gitOpDoneMsg{status: out, err: err}
		}
	case stroke == "d" || text == "d" || stroke == "x" || text == "x":
		if len(st.entries) == 0 {
			return nil
		}
		ref := st.entries[st.sel].Ref
		gv.stash = nil
		gv.busyMsg = "dropping " + ref + "..."
		root := m.gitRoot
		return func() tea.Msg {
			out, err := git.StashDrop(context.Background(), root, ref)
			return gitOpDoneMsg{status: out, err: err}
		}
	}
	return nil
}

func (m Model) overlayGitStashModal(lines []string, w int) []string {
	st := m.gitView.stash
	if st == nil || w < 24 || len(lines) < 7 {
		return lines
	}
	boxW := min(max(44, w-8), 72)
	inner := max(1, boxW-2)

	if st.pushing {
		title := " Stash Changes (tracked + untracked) "
		foot := " Enter stash · Esc back "
		rows := []string{
			boxFill(" "+wkDimStyle.Render("Optional stash message:"), inner),
			boxFill(" "+renderRenameInputField(st.pushIn, max(10, inner-2)), inner),
		}
		return overlayCenteredModal(lines, w, title, foot, rows, boxW)
	}

	title := fmt.Sprintf(" Git Stashes (%d) ", len(st.entries))
	foot := " n stash · p/Enter pop · a apply · d drop · Esc close "
	var rows []string
	if len(st.entries) == 0 {
		rows = append(rows, boxFill(" "+wkDimStyle.Render("No stashes. Press n to stash current changes."), inner))
	} else {
		maxRows := min(10, len(st.entries))
		start := 0
		if st.sel >= maxRows {
			start = st.sel - maxRows + 1
		}
		for i := start; i < start+maxRows; i++ {
			e := st.entries[i]
			label := fmt.Sprintf(" %-10s %s", e.Ref, e.Message)
			if i == st.sel {
				rows = append(rows, pickSelStyle.Render(padRight(ansi.Truncate(label, inner, "…"), inner)))
			} else {
				styled := " " + wkKeyStyle.Render(fmt.Sprintf("%-10s", e.Ref)) + " " + ansi.Truncate(e.Message, max(4, inner-13), "…")
				rows = append(rows, boxFill(ansi.Truncate(styled, inner, "…"), inner))
			}
		}
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}
