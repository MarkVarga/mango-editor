package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/mdlite"
	"github.com/MarkVarga/mango-editor/internal/mentor"
	updater "github.com/MarkVarga/mango-editor/internal/update"
)

type updateModalState int

const (
	updatePrompt updateModalState = iota
	updateApplying
	updateDone
	updateError
)

type updateModal struct {
	state      updateModalState
	currentVer string
	rel        updater.ReleaseInfo
	errMsg     string
	skillMsg   string
}

type releaseNotesModal struct {
	version string
	body    string
	top     int
}

type updateCheckMsg struct {
	manual bool
	rel    updater.ReleaseInfo
	err    error
}

type updateApplyMsg struct {
	rel      updater.ReleaseInfo
	skillMsg string
	err      error
}

// SetVersion attaches the running application version to the model and, when
// the user has just upgraded from an older recorded version, opens the
// scrollable "What's New" release notes modal once.
func (m *Model) SetVersion(v string) {
	m.appVersion = strings.TrimSpace(v)
	if m.welcome != nil && m.appVersion != "" {
		m.welcome.version = m.appVersion
	}
	if !m.recordState || m.appVersion == "" {
		return
	}
	st, err := config.LoadState()
	if err != nil {
		return
	}
	pendingMatch := st.PendingNotesVer == m.appVersion
	if st.LastSeenVersion == "" && !pendingMatch {
		st.LastSeenVersion = m.appVersion
		_ = config.SaveState(st)
		return
	}
	if pendingMatch || updater.IsNewer(m.appVersion, st.LastSeenVersion) {
		body := ""
		if st.PendingNotesVer == m.appVersion && strings.TrimSpace(st.PendingNotesBody) != "" {
			body = st.PendingNotesBody
		} else {
			body = updater.EmbeddedNotes(m.appVersion)
		}
		m.notesModal = &releaseNotesModal{
			version: m.appVersion,
			body:    body,
		}
		st.LastSeenVersion = m.appVersion
		st.PendingNotesVer = ""
		st.PendingNotesBody = ""
		st.SkippedVersion = ""
		_ = config.SaveState(st)
	}
}

// openReleaseNotesModal opens the scrollable Markdown "What's New" modal on demand.
func (m *Model) openReleaseNotesModal() {
	ver := m.appVersion
	if ver == "" {
		ver = "latest"
	}
	body := updater.EmbeddedNotes(ver)
	if m.recordState {
		if st, err := config.LoadState(); err == nil {
			if st.LatestKnownTag == ver && strings.TrimSpace(st.LatestKnownNotes) != "" {
				body = st.LatestKnownNotes
			}
		}
	}
	m.notesModal = &releaseNotesModal{
		version: ver,
		body:    body,
	}
}

// startupUpdateCheckCmd returns an asynchronous version check command on launch
// when checkUpdates is enabled and the 24-hour throttle has elapsed (or a newer
// version was previously cached).
func (m Model) startupUpdateCheckCmd() tea.Cmd {
	if !m.cfg.CheckUpdates || !m.recordState || m.appVersion == "" {
		return nil
	}
	cur := m.appVersion
	return func() tea.Msg {
		st, _ := config.LoadState()
		// Skip network call if checked recently and no newer release was known.
		if !st.LastUpdateCheck.IsZero() && time.Since(st.LastUpdateCheck) < updater.CheckInterval {
			if !updater.IsNewer(st.LatestKnownTag, cur) || st.LatestKnownTag == st.SkippedVersion {
				return nil
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), updater.CheckTimeout)
		defer cancel()
		rel, err := updater.FetchLatest(ctx, updater.LatestAPIURL())
		if err == nil {
			st.LastUpdateCheck = time.Now()
			st.LatestKnownTag = rel.TagName
			st.LatestKnownNotes = rel.Body
			_ = config.SaveState(st)
		}
		return updateCheckMsg{manual: false, rel: rel, err: err}
	}
}

// checkForUpdatesManualCmd triggers an immediate user-initiated release check.
func (m *Model) checkForUpdatesManualCmd() tea.Cmd {
	m.status = "checking for updates…"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), updater.CheckTimeout)
		defer cancel()
		rel, err := updater.FetchLatest(ctx, updater.LatestAPIURL())
		if err == nil {
			if st, stErr := config.LoadState(); stErr == nil {
				st.LastUpdateCheck = time.Now()
				st.LatestKnownTag = rel.TagName
				st.LatestKnownNotes = rel.Body
				_ = config.SaveState(st)
			}
		}
		return updateCheckMsg{manual: true, rel: rel, err: err}
	}
}

func (m *Model) applyUpdateCheck(msg updateCheckMsg) {
	if msg.err != nil {
		if msg.manual {
			m.status = "update check failed: " + msg.err.Error()
		}
		return
	}
	if !updater.IsNewer(msg.rel.TagName, m.appVersion) {
		if msg.manual {
			ver := m.appVersion
			if ver == "" {
				ver = msg.rel.TagName
			}
			m.status = fmt.Sprintf("Mango Editor %s is up to date", ver)
		}
		return
	}
	if !msg.manual {
		if m.recordState {
			if st, err := config.LoadState(); err == nil && st.SkippedVersion == msg.rel.TagName {
				return
			}
		}
		// Never interrupt a newly opened What's New modal on startup.
		if m.notesModal != nil {
			return
		}
	}
	m.status = ""
	m.updateModal = &updateModal{
		state:      updatePrompt,
		currentVer: m.appVersion,
		rel:        msg.rel,
	}
}

func (m *Model) startSelfUpdate(rel updater.ReleaseInfo) tea.Cmd {
	if m.updateModal != nil {
		m.updateModal.state = updateApplying
		m.updateModal.errMsg = ""
	}
	recordState := m.recordState
	execPath := m.updateExecPath
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), updater.DownloadTimeout)
		defer cancel()
		if err := updater.ApplyUpdate(ctx, rel, execPath); err != nil {
			return updateApplyMsg{rel: rel, err: err}
		}
		if recordState {
			if st, err := config.LoadState(); err == nil {
				st.PendingNotesVer = rel.TagName
				st.PendingNotesBody = strings.TrimSpace(rel.Body)
				st.SkippedVersion = ""
				_ = config.SaveState(st)
			}
		}
		skillMsg := refreshInstalledMentorSkills()
		return updateApplyMsg{rel: rel, skillMsg: skillMsg}
	}
}

// refreshInstalledMentorSkills updates any already-installed mango-mentor
// SKILL.md copies so users don't drift out of sync after upgrading mg.
func refreshInstalledMentorSkills() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	var existing []string
	for _, tgt := range mentor.DefaultSkillTargets(home) {
		if _, err := os.Stat(tgt.Path); err == nil {
			if _, err := mentor.InstallSkill(filepath.Dir(tgt.Path)); err == nil {
				existing = append(existing, tgt.Agent)
			}
		}
	}
	if len(existing) == 0 {
		return ""
	}
	return "Refreshed mango-mentor skill for " + strings.Join(existing, ", ")
}

func (m *Model) applyUpdateResult(msg updateApplyMsg) {
	if m.updateModal == nil {
		if msg.err != nil {
			m.status = "update failed: " + msg.err.Error()
		} else {
			m.status = fmt.Sprintf("updated to %s — restart mg to use the new version", msg.rel.TagName)
		}
		return
	}
	if msg.err != nil {
		m.updateModal.state = updateError
		m.updateModal.errMsg = msg.err.Error()
		return
	}
	m.updateModal.state = updateDone
	m.updateModal.skillMsg = msg.skillMsg
}

func (m *Model) handleUpdateModalKey(stroke, text string) tea.Cmd {
	um := m.updateModal
	if um == nil {
		return nil
	}
	switch um.state {
	case updatePrompt:
		switch {
		case stroke == "enter" || stroke == "u" || text == "u" || stroke == "y" || text == "y":
			return m.startSelfUpdate(um.rel)
		case stroke == "s" || text == "s":
			if m.recordState {
				if st, err := config.LoadState(); err == nil {
					st.SkippedVersion = um.rel.TagName
					_ = config.SaveState(st)
				}
			}
			m.status = "skipped update " + um.rel.TagName
			m.updateModal = nil
		case stroke == "esc" || stroke == "n" || text == "n" || stroke == "q" || text == "q":
			m.updateModal = nil
		}
	case updateApplying:
		if stroke == "esc" {
			m.updateModal = nil
			m.status = "updating in background…"
		}
	case updateDone:
		switch {
		case stroke == "enter" || stroke == "q" || text == "q":
			m.updateModal = nil
			return m.requestQuit()
		case stroke == "esc":
			m.updateModal = nil
			m.status = fmt.Sprintf("updated to %s — restart mg to apply", um.rel.TagName)
		}
	case updateError:
		if stroke == "esc" || stroke == "enter" || stroke == "q" || text == "q" {
			m.updateModal = nil
		}
	}
	return nil
}

func (m *Model) handleReleaseNotesKey(stroke, text string) {
	nm := m.notesModal
	if nm == nil {
		return
	}
	w, h := m.modalViewportDims()
	boxW := min(max(38, w-6), 84)
	inner := max(10, boxW-4)
	rendered := mdlite.RenderDocument(nm.body, inner)
	maxBody := max(4, min(22, h-6))
	maxTop := max(0, len(rendered)-maxBody)

	switch {
	case stroke == "esc" || stroke == "q" || text == "q" || stroke == "enter":
		m.notesModal = nil
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		nm.top = min(maxTop, nm.top+1)
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		nm.top = max(0, nm.top-1)
	case stroke == "pgdown" || stroke == "ctrl+d" || stroke == "space" || text == " ":
		nm.top = min(maxTop, nm.top+max(1, maxBody-2))
	case stroke == "pgup" || stroke == "ctrl+u":
		nm.top = max(0, nm.top-max(1, maxBody-2))
	case stroke == "home" || stroke == "g" || text == "g":
		nm.top = 0
	case stroke == "end" || stroke == "G" || stroke == "shift+g" || text == "G":
		nm.top = maxTop
	}
}

func (m Model) modalViewportDims() (w, h int) {
	if m.welcome != nil {
		return max(1, m.width), max(1, m.height)
	}
	return max(1, m.width), max(1, m.bodyHeight())
}

func (m Model) overlayUpdateModal(lines []string, w int) []string {
	um := m.updateModal
	if um == nil || w < 26 || len(lines) < 8 {
		return lines
	}
	boxW := min(max(36, w-6), 66)
	inner := max(1, boxW-2)

	var title, foot string
	var body []string

	switch um.state {
	case updatePrompt:
		title = " Update Available "
		foot = " u/Enter update · s skip · Esc later "
		body = append(body,
			fmt.Sprintf(" New Mango Editor release: %s → %s",
				wkDimStyle.Render(um.currentVer),
				wkKeyStyle.Render(um.rel.TagName)),
			"",
		)
		if summary := summarizeReleaseBody(um.rel.Body, 4, inner-2); len(summary) > 0 {
			for _, sl := range summary {
				body = append(body, " "+wkDimStyle.Render(sl))
			}
			body = append(body, "")
		}
		body = append(body,
			" "+wkKeyStyle.Render("u / Enter")+"  Download, verify SHA-256 & update now",
			" "+wkKeyStyle.Render("s        ")+"  Skip "+um.rel.TagName,
			" "+wkKeyStyle.Render("Esc      ")+"  Remind me later",
		)
	case updateApplying:
		title = " Updating Mango Editor "
		foot = " Esc hide "
		body = []string{
			fmt.Sprintf(" Downloading and verifying %s…", wkKeyStyle.Render(um.rel.TagName)),
			" " + wkDimStyle.Render("Verifying SHA-256 checksum and swapping binary."),
		}
	case updateDone:
		title = " Update Installed "
		foot = " Enter/q quit & restart · Esc continue "
		body = []string{
			fmt.Sprintf(" Updated to %s successfully!", wkKeyStyle.Render(um.rel.TagName)),
			" " + wkDimStyle.Render("Release notes will open automatically on next launch."),
		}
		if um.skillMsg != "" {
			body = append(body, " "+wkDimStyle.Render(um.skillMsg))
		}
		body = append(body,
			"",
			" "+wkKeyStyle.Render("Enter / q")+"  Quit Mango so you can restart "+um.rel.TagName,
			" "+wkKeyStyle.Render("Esc      ")+"  Keep editing in current session",
		)
	case updateError:
		title = " Update Failed "
		foot = " Enter/Esc close "
		body = []string{
			" " + um.errMsg,
			"",
			" " + wkDimStyle.Render("You can also update via:"),
			" " + wkKeyStyle.Render("go install github.com/MarkVarga/mango-editor/cmd/mg@latest"),
		}
	}

	rows := make([]string, 0, len(body))
	for _, b := range body {
		rows = append(rows, boxFill(ansi.Truncate(b, inner, "…"), inner))
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}

func (m Model) overlayReleaseNotes(lines []string, w int) []string {
	nm := m.notesModal
	if nm == nil || w < 28 || len(lines) < 8 {
		return lines
	}
	boxW := min(max(38, w-6), 84)
	inner := max(1, boxW-2)
	content := mdlite.RenderDocument(nm.body, max(10, inner-2))
	if len(content) == 0 {
		content = []string{"No release notes available."}
	}
	maxBody := max(4, min(22, len(lines)-4))
	rowsCount := min(maxBody, len(content))
	maxTop := max(0, len(content)-rowsCount)
	top := max(0, min(nm.top, maxTop))

	title := fmt.Sprintf(" ◆ What's New in Mango Editor %s ", nm.version)
	foot := " ↑/↓/PgUp/PgDn scroll · Enter/Esc close "
	if len(content) > rowsCount {
		foot = fmt.Sprintf(" %d-%d/%d · ↑/↓ scroll · Enter/Esc close ", top+1, top+rowsCount, len(content))
	}

	rows := make([]string, 0, rowsCount)
	for _, cl := range content[top : top+rowsCount] {
		rows = append(rows, boxFill(" "+cl, inner))
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}

func summarizeReleaseBody(body string, maxLines, maxW int) []string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "![") || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.ReplaceAll(line, "**", "")
		line = strings.ReplaceAll(line, "`", "")
		out = append(out, ansi.Truncate(line, max(10, maxW), "…"))
		if len(out) >= maxLines {
			break
		}
	}
	return out
}
