package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/arkaw"
	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/filetree"
	"github.com/MarkVarga/mango-editor/internal/git"
	"github.com/MarkVarga/mango-editor/internal/theme"
)

type welcomeItemKind int

const (
	welcomeProject welcomeItemKind = iota
	welcomeFile
	welcomeCwd
)

type welcomeItem struct {
	kind   welcomeItemKind
	hotkey string // "1".."9" or "."
	name   string
	path   string
}

type welcomeScreen struct {
	cwd     string
	version string
	items   []welcomeItem
	sel     int
	errMsg  string
}

var (
	welcomeTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
	welcomeSubStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	welcomeSecStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("111"))
)

// NewWelcomeModel creates a Model showing the Welcome Screen (Home Dashboard)
// populated from MRU state.json.
func NewWelcomeModel(cwd, version string) (Model, error) {
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		absCwd = cwd
	}
	cfg, _ := config.Load()
	p, _ := theme.ByName(cfg.Theme)
	applyTheme(p.WithOverrides(cfg.CustomColors))
	st, _ := config.LoadState()

	m := Model{
		cfg:           cfg,
		recordState:   true,
		arkaw:         arkaw.New(arkaw.ParseMode(cfg.ArkawMode)),
		clip:          systemClipboard{},
		width:         80,
		height:        24,
		defTimeout:    defaultDefTimeout,
		refTimeout:    defaultRefTimeout,
		hoverTimeout:  defaultHoverTimeout,
		renameTimeout: defaultRenameTimeout,
		sigTimeout:    defaultSigTimeout,
		actionTimeout: defaultActionTimeout,
		formatTimeout: defaultFormatTimeout,
		compTimeout:   defaultCompTimeout,
		welcome:       buildWelcomeScreen(absCwd, version, st),
	}
	m.activate(-1)
	return m, nil
}

func buildWelcomeScreen(cwd, version string, st config.State) *welcomeScreen {
	var items []welcomeItem
	num := 1

	maxProj := min(5, len(st.RecentProjects))
	for i := 0; i < maxProj && num <= 9; i++ {
		p := st.RecentProjects[i]
		items = append(items, welcomeItem{
			kind:   welcomeProject,
			hotkey: fmt.Sprintf("%d", num),
			name:   filepath.Base(p),
			path:   p,
		})
		num++
	}

	maxFiles := min(5, len(st.RecentFiles))
	for i := 0; i < maxFiles && num <= 9; i++ {
		f := st.RecentFiles[i]
		items = append(items, welcomeItem{
			kind:   welcomeFile,
			hotkey: fmt.Sprintf("%d", num),
			name:   filepath.Base(f),
			path:   f,
		})
		num++
	}

	items = append(items, welcomeItem{
		kind:   welcomeCwd,
		hotkey: ".",
		name:   "Open current folder",
		path:   cwd,
	})

	return &welcomeScreen{
		cwd:     cwd,
		version: version,
		items:   items,
	}
}

// OpenFileAtLine opens path in a tab and moves the cursor to 1-based line (if > 0).
func (m *Model) OpenFileAtLine(path string, line int) error {
	if err := m.OpenFile(path); err != nil {
		return err
	}
	if line > 0 && m.buf != nil {
		m.cur = m.buf.Clamp(buffer.Pos{Line: line - 1, Col: 0})
		m.scrollToCursor()
	}
	return nil
}

// enterWorkspace transitions out of the Welcome Screen into a live workspace
// rooted at root, optionally opening filePath at 1-based line.
func (m *Model) enterWorkspace(root, filePath string, line int) error {
	tree, err := filetree.New(root)
	if err != nil {
		return err
	}
	m.root = tree.Root.Path
	m.tree = tree
	m.treeVisible = m.cfg.ShowFileTree
	m.treeSel = 0
	m.treeTop = 0
	if !m.treeVisible {
		m.focus = focusEditor
	}
	m.lsp = newLSPManager(m.root)
	if mi, err := newMasonInstaller(); err == nil {
		m.lsp.installer = mi
	}
	m.welcome = nil
	m.gitRoot = ""
	m.gitStatus = git.RepoStatus{}
	m.gitDirty = true
	m.status = ""
	if m.recordState {
		_ = config.RecordProject(m.root)
	}
	if filePath != "" {
		if err := m.OpenFileAtLine(filePath, line); err != nil {
			return err
		}
	} else {
		m.RestoreWorkspaceSession()
	}
	return nil
}

func (m *Model) handleWelcomeKey(stroke, text string) tea.Cmd {
	w := m.welcome
	if w == nil {
		return nil
	}
	w.errMsg = ""
	switch {
	case stroke == "ctrl+q" || stroke == "q" || text == "q":
		return tea.Quit
	case stroke == "?" || text == "?":
		m.helpOpen = true
		m.helpTop = 0
		return nil
	case stroke == "t" || text == "t":
		m.openThemePicker()
		return nil
	case stroke == "up" || stroke == "k" || text == "k":
		if w.sel > 0 {
			w.sel--
		}
		return nil
	case stroke == "down" || stroke == "j" || text == "j":
		if w.sel+1 < len(w.items) {
			w.sel++
		}
		return nil
	case stroke == "enter":
		if w.sel >= 0 && w.sel < len(w.items) {
			m.activateWelcomeItem(w.items[w.sel])
		}
		return nil
	case stroke == "." || text == ".":
		for _, it := range w.items {
			if it.kind == welcomeCwd {
				m.activateWelcomeItem(it)
				return nil
			}
		}
		return nil
	default:
		hk := stroke
		if len(text) == 1 {
			hk = text
		}
		if len(hk) == 1 && hk[0] >= '1' && hk[0] <= '9' {
			for _, it := range w.items {
				if it.hotkey == hk {
					m.activateWelcomeItem(it)
					return nil
				}
			}
		}
	}
	return nil
}

func (m *Model) activateWelcomeItem(it welcomeItem) {
	var err error
	switch it.kind {
	case welcomeProject, welcomeCwd:
		err = m.enterWorkspace(it.path, "", 0)
	case welcomeFile:
		err = m.enterWorkspace(filepath.Dir(it.path), it.path, 0)
	}
	if err != nil && m.welcome != nil {
		m.welcome.errMsg = err.Error()
	}
}

// renderWelcome draws the Welcome Screen dashboard with a compact TrueColor
// Unicode half-block Mango logo in the upper third and the Recent Projects /
// Files / Quick Start card centered in the middle.
func (m Model) renderWelcome() string {
	w := m.welcome
	width := max(1, m.width)
	height := max(1, m.height)

	cardW := min(72, max(20, width-4))

	var rows []string
	ver := w.version
	if ver == "" {
		ver = "dev"
	}
	rows = append(rows, ansi.Truncate(welcomeTitleStyle.Render("Mango Editor")+" "+welcomeSubStyle.Render("(mg "+ver+")"), cardW, "…"))
	rows = append(rows, ansi.Truncate(welcomeSubStyle.Render("Fast terminal code editor · Ctrl+K for commands"), cardW, "…"))
	rows = append(rows, "")

	renderSection := func(heading string, kind welcomeItemKind) {
		hasAny := false
		for _, it := range w.items {
			if it.kind == kind {
				hasAny = true
				break
			}
		}
		if !hasAny {
			return
		}
		rows = append(rows, welcomeSecStyle.Render(heading))
		for i, it := range w.items {
			if it.kind != kind {
				continue
			}
			sel := i == w.sel
			prefix := "  "
			if sel {
				prefix = "▶ "
			}
			hk := wkKeyStyle.Render("[" + it.hotkey + "]")
			short := shortenHome(it.path)
			nameCol := it.name
			if sel {
				hk = "[" + it.hotkey + "]"
			}
			left := prefix + hk + " " + nameCol
			pathStr := short
			if !sel {
				pathStr = welcomeSubStyle.Render(short)
			}
			gap := max(2, cardW-ansi.StringWidth(left)-ansi.StringWidth(short))
			line := left + strings.Repeat(" ", gap) + pathStr
			line = ansi.Truncate(line, cardW, "…")
			line += strings.Repeat(" ", max(0, cardW-ansi.StringWidth(line)))
			if sel {
				line = pickSelStyle.Render(line)
			} else {
				line = editorBgStyle.Render(line)
			}
			rows = append(rows, line)
		}
		rows = append(rows, "")
	}

	renderSection("Recent Projects", welcomeProject)
	renderSection("Recent Files", welcomeFile)
	renderSection("Quick Start", welcomeCwd)

	if w.errMsg != "" {
		rows = append(rows, treeOpWarnStyle.Render("Error: "+w.errMsg))
		rows = append(rows, "")
	}

	hints := wkKeyStyle.Render("↑/↓") + " nav · " +
		wkKeyStyle.Render("1-9") + " open · " +
		wkKeyStyle.Render(".") + " cwd · " +
		wkKeyStyle.Render("t") + " theme · " +
		wkKeyStyle.Render("?") + " help · " +
		wkKeyStyle.Render("q") + " quit"
	rows = append(rows, ansi.Truncate(hints, cardW, ""))

	// Compact logo in the upper 1/3 when there is enough vertical space above
	// the dashboard card.
	var logoLines []string
	var logoW int
	if m.cfg.ShowWelcomeLogo && width >= 28 && height >= 20 {
		maxLogoRows := min(9, max(6, height/3-1))
		maxLogoCols := min(20, max(12, width-4))
		// Only show the logo if logo + 1 gap + card fit cleanly (or at least
		// logo + header/first section fit).
		if height >= len(rows)+7 {
			logoLines, logoW = renderHalfBlockLogo(activeTheme.Background, maxLogoCols, maxLogoRows)
		}
	}

	// Render full-bleed background canvas.
	blank := editorBgStyle.Render(strings.Repeat(" ", width))
	screen := make([]string, height)
	for i := range screen {
		screen[i] = blank
	}

	cardLeft := max(0, (width-cardW)/2)
	cardPad := editorBgStyle.Render(strings.Repeat(" ", cardLeft))

	if len(logoLines) > 0 {
		upperH := max(len(logoLines)+1, height/3)
		logoStart := max(0, (upperH-len(logoLines))/2)
		cardStart := max(logoStart+len(logoLines)+1, (height-len(rows))/2)
		if cardStart+len(rows) > height {
			// Tighter vertical screen: pack logo + 1 blank row + card centered together.
			totalH := len(logoLines) + 1 + len(rows)
			logoStart = max(0, (height-totalH)/2)
			cardStart = logoStart + len(logoLines) + 1
		}
		logoLeft := max(0, (width-logoW)/2)
		logoPad := editorBgStyle.Render(strings.Repeat(" ", logoLeft))
		for i, l := range logoLines {
			y := logoStart + i
			if y >= 0 && y < height {
				screen[y] = padRightBg(logoPad+l, width, editorBgStyle)
			}
		}
		for i, r := range rows {
			y := cardStart + i
			if y >= 0 && y < height {
				screen[y] = padRightBg(cardPad+padRightBg(r, cardW, editorBgStyle), width, editorBgStyle)
			}
		}
	} else {
		cardStart := max(0, (height-len(rows))/2)
		for i, r := range rows {
			y := cardStart + i
			if y >= 0 && y < height {
				screen[y] = padRightBg(cardPad+padRightBg(r, cardW, editorBgStyle), width, editorBgStyle)
			}
		}
	}

	if m.themePick != nil {
		screen = m.overlayThemePicker(screen, width)
	}
	if m.helpOpen {
		screen = m.overlayHelp(screen, width)
	}
	return strings.Join(screen, "\n")
}
