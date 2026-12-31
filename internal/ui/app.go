// Package ui is the Bubble Tea front end: file tree, editor and status bar.
package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/arkaw"
	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/filetree"
	"github.com/MarkVarga/mango-editor/internal/git"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/theme"
)

type focus int

const (
	focusTree focus = iota
	focusEditor
)

// Model is the root Bubble Tea model. Pointer fields (tree, tabs, the
// embedded active tab) are shared between copies, which is fine: Bubble Tea
// only keeps the latest copy.
type Model struct {
	root          string
	tree          *filetree.Tree
	treeRootCanon string // canonicalized tree.Root.Path for zero-syscall gitRelPath
	cfg           config.Config
	recordState   bool // true in production CLI; false in hermetic tests

	treeSel, treeTop int
	treeVisible      bool              // whether the left file tree sidebar is visible (Ctrl+K B)
	treeMarked       map[string]string // canonical path -> full path of items marked for move in file tree

	tabs       []*tab
	active     int // index into tabs; -1 when none is open
	*tab           // the active tab; an empty tab (buf == nil) when none is open
	split      splitKind
	activePane int       // 0 = left/top, 1 = right/bottom
	otherPane  splitPane // view state of the inactive split pane

	awaitingPaste bool // Ctrl+V asked the terminal for its clipboard
	clip          clipboard
	localClip     string // in-editor fallback when OS clipboard is unavailable

	lsp *lspManager

	gitRoot          string             // top-level git work tree path; "" if not a git repo
	gitRootCanon     string             // canonicalized gitRoot for zero-syscall gitRelPath
	gitStatus        git.RepoStatus     // latest async branch + file/dir status snapshot
	gitSeq           int                // monotonic counter to drop stale gitStatusMsg
	gitDirty         bool               // trigger an async git status refresh in Update()
	gitStatusPending bool               // true while a git status subprocess is in flight
	gitStatusLast    time.Time          // last git status refresh timestamp
	blame            blameState         // latest async inline git blame for cursor line
	blameSeq         int                // monotonic counter to drop stale blameMsg
	blameCancel      context.CancelFunc // cancels in-flight git blame subprocess
	searchGlobCache  []string           // cached workspace glob pool for Ctrl+K /
	searchGlobAt     time.Time          // timestamp of searchGlobCache
	workspace        workspaceKind      // active full-bleed top-level workspace tab (Editor / Git / Agents)
	gitView          *gitWorkspace      // Magit-inspired Git workspace state
	agentView        *agentWorkspace    // Agents & Terminals embedded PTY workspace state
	arkaw            *arkaw.Manager     // ARKAW Mode (Agents Running Keep AWake) inhibitor
	mentor           *mentorWorkspace   // Mentor Mode (Mentor -> Marks) state
	mentorPop        *mentorPopup       // open Mark instructions/hints popup; nil when closed
	mentorPick       *mentorPicker      // open Marks list / Guide switcher modal; nil when closed

	defTimeout      time.Duration   // how long F12 waits for the server
	defSeq          int             // number of the newest F12 request
	defWant         defRequest      // where the editor was when it was sent
	refTimeout      time.Duration   // how long Shift+F12 waits for the server
	refSeq          int             // number of the newest Shift+F12 request
	refWant         defRequest      // where the editor was when it was sent
	hoverTimeout    time.Duration   // how long Ctrl+K Ctrl+I waits for the server
	hoverSeq        int             // number of the newest hover request
	hoverWant       defRequest      // where the editor was when it was sent
	hover           *hoverBox       // open hover box; nil when closed
	renameTimeout   time.Duration   // how long F2 prepare/rename waits for the server
	renameSeq       int             // number of the newest rename request
	renameWant      defRequest      // where the editor was when it was sent
	rename          *renameBox      // open rename input box; nil when closed
	sigTimeout      time.Duration   // how long signatureHelp waits for the server
	sigSeq          int             // number of the newest signatureHelp request
	sigWant         defRequest      // where the editor was when a manual Ctrl+P was sent
	sig             *signatureBox   // open signature help popup; nil when closed
	actionTimeout   time.Duration   // how long codeAction waits for the server
	actionSeq       int             // number of the newest codeAction request
	actionWant      defRequest      // where the editor was when it was sent
	actions         *actionMenu     // open code actions menu; nil when closed
	formatTimeout   time.Duration   // how long formatting waits for the server
	formatSeq       int             // number of the newest formatting request
	formatWant      defRequest      // tab + version when formatting was requested
	comp            *completion     // completion session; nil when none
	snip            *snippetSession // active snippet tabstop session; nil when none
	find            *findBar        // open in-file find/replace bar; nil when closed
	lastFindQuery   string          // remembered across find sessions
	lastFindCase    bool
	quickSeq        int            // number of the newest quick-open scan
	quick           *quickOpen     // open Ctrl+K p fuzzy file finder; nil when closed
	searchSeq       int            // number of the newest project-wide search
	search          *projectSearch // open Ctrl+K / project search palette; nil when closed
	lastSearchQuery string
	lastSearchCase  bool
	diagMode        bool               // Ctrl+K e Spacemacs-style File Errors transient state
	diagPop         *diagPopup         // hover-style diagnostic detail popup
	hunkPop         *hunkPopup         // Ctrl+K H inline/anchored git hunk diff & revert popup
	diagList        *diagPalette       // Ctrl+K E project-wide diagnostics modal with preview
	treeOp          *treeOpModal       // file tree create/rename/delete modal
	treeHelp        bool               // ? file tree shortcuts Which-Key popup
	themePick       *themePicker       // Ctrl+K t theme selector modal
	tabPick         *tabPicker         // Ctrl+K Tab open tabs switcher modal
	lspCfg          *lspConfigModal    // Ctrl+K l c / no-LSP configure or install server modal
	fmtPick         *formatPickerModal // Ctrl+K l f select formatter for filetype modal
	lintPick        *linterPickerModal // Ctrl+K l l select linter for filetype modal
	projectPick     *projectPicker     // Ctrl+K P in-app project switcher modal
	symPick         *symbolPicker      // Ctrl+K o / Ctrl+K l o symbol outline & workspace symbols
	symSeq          int                // monotonic counter to drop stale symbol replies
	cmdPal          *cmdPalette        // Ctrl+K Space fuzzy command palette
	jump            *jumpSession       // Ctrl+K j Jump/Select word mode
	smartSel        *smartSelectState  // Ctrl+K S Smart Expand/Shrink Selection transient state
	smartSelSeq     int                // monotonic counter to drop stale selectionRange replies
	welcome         *welcomeScreen     // home dashboard when launched with no arguments
	appVersion      string             // running Mango Editor version (e.g. "v0.14.2")
	updateModal     *updateModal       // startup/manual update prompt & progress modal
	notesModal      *releaseNotesModal // post-update "What's New" Markdown modal
	updateExecPath  string             // optional executable path override for tests
	helpOpen        bool               // Ctrl+K ? full shortcuts cheatsheet modal
	helpTop         int                // vertical scroll offset inside help modal
	compSeq         int                // number of the newest completion request
	compTimeout     time.Duration      // how long a completion request waits for the server
	chordArmed      bool               // Ctrl+K was pressed, waiting for the second key
	chordGroup      string             // active Which-Key sub-menu ("l" = LSP & Tools, "V" = View & Splits)
	pick            *pickList          // open pick list (F12 or Shift+F12 results); nil when closed
	back, fwd       []place            // navigation history (Alt+Left / Alt+Right)

	focus          focus
	status         string
	quitArmed      bool
	closeArmed     bool // Ctrl+W on a tab with unsaved changes asked what to do
	overwriteArmed bool // Ctrl+S on a file modified on disk asked what to do
	mouseDragging  bool // left mouse button held down in editor for drag selection

	lspPopOpen   bool // bottom-right clickable/toggleable LSP status popover
	meowNormal   bool // Meow modal editing: true = NORMAL/BEACON, false = INSERT
	meowPending  string
	meowSelKind  string // active Meow selection unit ("word", "word-back", "line", "find")
	meowFindRune rune   // last f/t target rune for numeric expand hints
	meowFindTill bool
	meowHints    []meowStepHint // live 1..9 inline step indicators in Meow NORMAL mode

	width, height int
}

// NewModel opens root in the file tree.
func NewModel(root string) (Model, error) {
	tree, err := filetree.New(root)
	if err != nil {
		return Model{}, err
	}
	cfg, _ := config.Load()
	loadCustomLSPs(cfg)
	loadCustomLinters(cfg)
	p, _ := theme.ByName(cfg.Theme)
	applyTheme(p.WithOverrides(cfg.CustomColors))
	initFocus := focusTree
	if !cfg.ShowFileTree {
		initFocus = focusEditor
	}
	m := Model{root: tree.Root.Path, tree: tree, treeRootCanon: git.CanonicalPath(tree.Root.Path), treeVisible: cfg.ShowFileTree, otherPane: splitPane{tabIdx: -1}, focus: initFocus, cfg: cfg, meowNormal: cfg.ModalMode == "meow", recordState: true, lsp: newLSPManager(tree.Root.Path), arkaw: arkaw.New(arkaw.ParseMode(cfg.ArkawMode)), clip: systemClipboard{}, width: 80, height: 24, defTimeout: defaultDefTimeout, refTimeout: defaultRefTimeout, hoverTimeout: defaultHoverTimeout, renameTimeout: defaultRenameTimeout, sigTimeout: defaultSigTimeout, actionTimeout: defaultActionTimeout, formatTimeout: defaultFormatTimeout, compTimeout: defaultCompTimeout}
	m.activate(-1)
	if mi, err := newMasonInstaller(); err == nil {
		m.lsp.installer = mi
	}
	m.ensureMentorWorkspace()
	return m, nil
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(scheduleDiskCheck(), m.initGitStatusCmd(), m.startupUpdateCheckCmd())
}

// Update implements tea.Model. After every message the open buffer is
// synced to its language server.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	m = next.(Model)
	if m.welcome != nil {
		return m, cmd
	}
	m.validateCompletion()
	m.validateSignature()
	if sync := m.syncLSP(); sync != nil {
		cmd = tea.Batch(cmd, sync)
	}
	if gcmd := m.syncGit(); gcmd != nil {
		cmd = tea.Batch(cmd, gcmd)
	}
	if bcmd := m.syncBlame(); bcmd != nil {
		cmd = tea.Batch(cmd, bcmd)
	}
	if icmd := m.syncInlayHints(); icmd != nil {
		cmd = tea.Batch(cmd, icmd)
	}
	m.syncMentor()
	return m, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.lsp != nil {
		if cmd, ok := m.lsp.handle(msg); ok {
			switch lm := msg.(type) {
			case lspStoppedMsg:
				if lm.gen == m.lsp.gen {
					if len(lm.names) == 1 {
						m.status = "restarting " + lm.names[0] + "..."
					} else {
						m.status = "restarting language servers..."
					}
				}
			case serverInstalledMsg:
				if lm.err != nil && (strings.HasPrefix(m.status, "installing ") || strings.HasPrefix(m.status, "configured ")) {
					m.status = ""
				}
			case serverStartedMsg:
				if lm.gen == m.lsp.gen {
					switch {
					case strings.HasPrefix(m.status, "restarting ") || strings.HasPrefix(m.status, "stopping "):
						if lm.err == nil {
							m.status = lm.name + " restarted"
						} else {
							m.status = ""
						}
					case strings.HasPrefix(m.status, "installing ") || strings.HasPrefix(m.status, "configured "):
						if lm.err == nil {
							m.status = lm.name + " ready"
						} else {
							m.status = ""
						}
					}
				}
			}
			return m, cmd
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scrollToCursor()
		m.fitPick()
		m.resizeAgentSessions()
		return m, nil
	case highlightMsg:
		var cmds []tea.Cmd
		for _, t := range m.tabs { // the tab may be in the background by now
			if t.buf == msg.buf && msg.version == t.buf.Version {
				if t.buf.LineCount() > asyncHighlightLineThreshold {
					cmds = append(cmds, rehighlightAsyncCmd(t))
				} else {
					t.rehighlight()
				}
				if t.gitGutterVersion != t.buf.Version {
					t.recomputeGitGutter()
				}
			}
		}
		return m, tea.Batch(cmds...)
	case highlightDoneMsg:
		for _, t := range m.tabs {
			if t.buf == msg.buf && msg.version == t.buf.Version {
				t.spans = msg.spans
				t.spansStart = msg.spansStart
				t.spansWindowed = msg.spansWindowed
				t.spansVersion = msg.version
			}
		}
		return m, nil
	case diskCheckMsg:
		m.checkActiveDisk()
		m.pollMentorGuides()
		treeCmd := m.pollTreeRefresh()
		if m.arkaw != nil {
			_ = m.arkaw.Tick(time.Now())
		}
		return m, tea.Batch(scheduleDiskCheck(), treeCmd, m.maybePollGitStatus())
	case agentEventMsg:
		m.syncArkawWithAgents()
		if m.agentView != nil && len(m.agentView.sessions) > 0 {
			return m, waitAgentEvent(m.agentView.notifyCh)
		}
		if m.agentView != nil {
			m.agentView.listening = false
		}
		return m, nil
	case agentTickMsg:
		m.syncArkawWithAgents()
		if m.arkaw != nil {
			_ = m.arkaw.Tick(time.Now())
		}
		if m.agentView != nil && len(m.agentView.sessions) > 0 {
			return m, scheduleAgentTick()
		}
		if m.agentView != nil {
			m.agentView.ticking = false
		}
		return m, nil
	case mentorChatEventMsg:
		return m, m.handleMentorChatEvent(msg)
	case updateCheckMsg:
		m.applyUpdateCheck(msg)
		return m, nil
	case updateApplyMsg:
		m.applyUpdateResult(msg)
		return m, nil
	case gitStatusMsg:
		m.applyGitStatus(msg)
		return m, nil
	case gitHeadMsg:
		m.applyGitHead(msg)
		return m, nil
	case gitCommitsMsg:
		m.applyGitCommits(msg)
		return m, nil
	case gitFileDiffMsg:
		m.applyGitFileDiff(msg)
		return m, nil
	case gitOpDoneMsg:
		return m, m.applyGitOpDone(msg)
	case gitBranchesMsg:
		m.applyGitBranches(msg)
		return m, nil
	case gitCommitShowMsg:
		m.applyGitCommitShow(msg)
		return m, nil
	case gitStashesMsg:
		m.applyGitStashes(msg)
		return m, nil
	case blameDebounceMsg:
		return m, m.runBlameDebounce(msg)
	case blameMsg:
		m.applyBlame(msg)
		return m, nil
	case inlayHintsDebounceMsg:
		return m, m.runInlayHintsDebounce(msg)
	case inlayHintsMsg:
		m.applyInlayHints(msg)
		return m, nil
	case definitionMsg:
		m.applyDefinition(msg)
		return m, nil
	case referencesMsg:
		m.applyReferences(msg)
		return m, nil
	case hoverMsg:
		m.applyHover(msg)
		return m, nil
	case hoverExpandMsg:
		m.applyHoverExpand(msg)
		return m, nil
	case prepareRenameMsg:
		m.applyPrepareRename(msg)
		return m, nil
	case renameMsg:
		return m, m.applyRename(msg)
	case sigDebounceMsg:
		return m, m.runSigDebounce(msg)
	case signatureMsg:
		m.applySignatureReply(msg)
		return m, nil
	case codeActionsMsg:
		m.applyCodeActions(msg)
		return m, nil
	case codeActionDoneMsg:
		return m, m.applyCodeActionDone(msg)
	case formatMsg:
		return m, m.applyFormat(msg)
	case formatterInstalledMsg:
		if msg.err != nil {
			m.status = msg.fc.Name + " install failed: " + msg.err.Error()
			return m, nil
		}
		m.status = msg.fc.Name + " installed"
		return m, m.requestFormatInternal(false)
	case smartSelectMsg:
		m.handleSmartSelectMsg(msg)
		return m, nil
	case quickOpenFilesMsg:
		m.applyQuickOpenFiles(msg)
		return m, nil
	case searchGlobPoolMsg:
		m.applySearchGlobPool(msg)
		return m, nil
	case projectSearchMsg:
		m.applyProjectSearch(msg)
		return m, nil
	case symbolsMsg:
		m.applySymbols(msg)
		return m, nil
	case applyEditMsg:
		if m.lsp == nil || m.lsp.clients[msg.name] != msg.client {
			return m, nil
		}
		_, _, cmd, err := m.applyWorkspaceEdit(msg.edit)
		if err != nil {
			m.status = "apply edit failed: " + err.Error()
		}
		return m, tea.Batch(cmd, waitApplyEdit(msg.name, msg.client))
	case compReissueMsg:
		return m, m.runCompReissue(msg)
	case completionMsg:
		return m, m.applyCompletionReply(msg)
	case resolveMsg:
		return m, m.applyResolve(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.MouseClickMsg:
		return m.handleMouseClick(msg)
	case tea.MouseMotionMsg:
		return m.handleMouseMotion(msg)
	case tea.MouseReleaseMsg:
		m.mouseDragging = false
		if m.agentView != nil && m.agentView.selDragging {
			m.agentView.selDragging = false
			if m.agentView.selAnchor == m.agentView.selCur {
				m.agentView.selActive = false
			}
		}
		return m, nil
	case tea.MouseWheelMsg:
		return m.handleMouseWheel(msg)
	case tea.PasteMsg:
		if m.workspace == wsAgents {
			if m.agentView != nil {
				switch {
				case m.agentView.rename != nil:
					m.agentView.rename.insert(msg.Content)
				case m.agentView.launcher != nil && m.agentView.launcher.customInput != nil:
					m.agentView.launcher.customInput.insert(msg.Content)
				case m.agentView.launcher == nil && m.agentView.confirm == nil && m.agentView.picker == nil:
					m.writeAgentPaste(msg.Content)
				}
			}
			return m, nil
		}
		if m.workspace == wsGit {
			if m.gitView != nil {
				switch {
				case m.gitView.commit != nil && m.gitView.commit.input != nil:
					m.gitView.commit.input.insert(msg.Content)
				case m.gitView.branch != nil && m.gitView.branch.creating && m.gitView.branch.createIn != nil:
					m.gitView.branch.createIn.insert(msg.Content)
				case m.gitView.stash != nil && m.gitView.stash.pushing && m.gitView.stash.pushIn != nil:
					m.gitView.stash.pushIn.insert(msg.Content)
				}
			}
			return m, nil
		}
		if m.treeOp != nil {
			if m.treeOp.input != nil {
				m.treeOp.errMsg = ""
				m.treeOp.tabMatches = nil
				m.treeOp.suggIdx = 0
				m.treeOp.input.insert(msg.Content)
			}
			return m, nil
		}
		if m.search != nil {
			if m.search.insert(msg.Content) {
				return m, m.triggerProjectSearch()
			}
			return m, nil
		}
		if m.quick != nil {
			m.quick.insert(msg.Content)
			return m, nil
		}
		if m.cmdPal != nil {
			m.handleCommandPaletteKey("", msg.Content)
			return m, nil
		}
		if m.mentorPick != nil {
			m.handleMentorPickerKey("", msg.Content)
			return m, nil
		}
		if m.mentorPop != nil && m.mentorPop.focused && !m.mentorPopupYielded() {
			if m.mentorPop.mode == mentorModeAgent && m.mentorPop.typing {
				if s, _ := m.findAgentSessionByID(m.mentorPop.agentSessionID); s != nil {
					m.mentorPop.agentScroll = 0
					_ = s.Paste(msg.Content)
					m.syncArkawWithAgents()
				}
			} else if m.mentorPop.mode != mentorModeAgent {
				if m.mentorPop.input == nil {
					m.mentorPop.input = newMentorChatInput("")
				}
				m.mentorPop.typing = true
				insertMentorChatText(m.mentorPop.input, msg.Content)
				m.mentorPop.histActive = false
				m.mentorPop.histDraft = ""
			}
			return m, nil
		}
		if m.symPick != nil {
			return m, m.handleSymbolPickerKey("", msg.Content)
		}
		if m.find != nil {
			if m.find.insert(msg.Content) && !(m.find.showReplace && m.find.focusReplace) {
				m.refreshFind(true)
			}
			return m, nil
		}
		if m.rename != nil {
			m.rename.insert(msg.Content)
			return m, nil
		}
		if m.actions != nil {
			m.actions = nil
			return m, nil
		}
		if m.pick != nil { // the pick list is modal: a paste closes it like any other key
			m.pick = nil
			return m, nil
		}
		if m.diagList != nil {
			m.diagList = nil
			return m, nil
		}
		if m.themePick != nil {
			m.setTheme(m.themePick.orig)
			m.themePick = nil
			return m, nil
		}
		if m.tabPick != nil {
			m.tabPick = nil
			return m, nil
		}
		if m.lspCfg != nil {
			m.handleLSPConfigKey("", msg.Content)
			return m, nil
		}
		if m.fmtPick != nil {
			m.handleFormatPickerKey("", msg.Content)
			return m, nil
		}
		if m.lintPick != nil {
			m.handleLinterPickerKey("", msg.Content)
			return m, nil
		}
		if m.jump != nil {
			m.jump = nil
			m.status = ""
			return m, nil
		}
		m.diagMode = false
		m.diagPop = nil
		m.smartSel = nil
		if m.hover != nil && m.hover.focused { // so is the focused hover box
			m.hover = nil
			return m, nil
		}
		return m, m.pasted(msg.Content)
	case tea.ClipboardMsg: // the terminal's answer to our OSC 52 read
		if !m.awaitingPaste {
			return m, nil // never insert clipboard content nobody asked for
		}
		m.awaitingPaste = false
		if m.workspace == wsAgents {
			if m.agentView != nil {
				switch {
				case m.agentView.rename != nil:
					m.agentView.rename.insert(msg.Content)
				case m.agentView.launcher != nil && m.agentView.launcher.customInput != nil:
					m.agentView.launcher.customInput.insert(msg.Content)
				case m.agentView.launcher == nil && m.agentView.confirm == nil && m.agentView.picker == nil:
					m.writeAgentPaste(msg.Content)
				}
			}
			return m, nil
		}
		if m.workspace == wsGit {
			return m, nil
		}
		if m.treeOp != nil {
			if m.treeOp.input != nil {
				m.treeOp.errMsg = ""
				m.treeOp.tabMatches = nil
				m.treeOp.suggIdx = 0
				m.treeOp.input.insert(msg.Content)
			}
			return m, nil
		}
		if m.search != nil {
			if m.search.insert(msg.Content) {
				return m, m.triggerProjectSearch()
			}
			return m, nil
		}
		if m.quick != nil {
			m.quick.insert(msg.Content)
			return m, nil
		}
		if m.cmdPal != nil {
			m.handleCommandPaletteKey("", msg.Content)
			return m, nil
		}
		if m.mentorPick != nil {
			m.handleMentorPickerKey("", msg.Content)
			return m, nil
		}
		if m.mentorPop != nil && m.mentorPop.focused && !m.mentorPopupYielded() {
			if m.mentorPop.mode == mentorModeAgent && m.mentorPop.typing {
				if s, _ := m.findAgentSessionByID(m.mentorPop.agentSessionID); s != nil {
					m.mentorPop.agentScroll = 0
					_ = s.Paste(msg.Content)
					m.syncArkawWithAgents()
				}
			} else if m.mentorPop.mode != mentorModeAgent {
				if m.mentorPop.input == nil {
					m.mentorPop.input = newMentorChatInput("")
				}
				m.mentorPop.typing = true
				insertMentorChatText(m.mentorPop.input, msg.Content)
				m.mentorPop.histActive = false
				m.mentorPop.histDraft = ""
			}
			return m, nil
		}
		if m.symPick != nil {
			return m, m.handleSymbolPickerKey("", msg.Content)
		}
		if m.find != nil {
			if m.find.insert(msg.Content) && !(m.find.showReplace && m.find.focusReplace) {
				m.refreshFind(true)
			}
			return m, nil
		}
		if m.rename != nil {
			m.rename.insert(msg.Content)
			return m, nil
		}
		if m.actions != nil {
			return m, nil
		}
		if m.pick != nil {
			return m, nil
		}
		if m.hover != nil && m.hover.focused {
			m.hover = nil
			return m, nil
		}
		return m, m.pasted(msg.Content)
	}
	return m, nil
}

// pasted is paste for a message arriving from the terminal: like a key, it
// ends an armed chord, and the text change drops a hover box or a pending
// request that described the old text.
func (m *Model) pasted(text string) tea.Cmd {
	if m.chordArmed && m.status == chordWaiting {
		m.status = ""
	}
	m.chordArmed = false
	m.endCompletion() // a paste is not typing inside the word
	cmd := m.paste(text)
	m.dropStaleRequests()
	return cmd
}

// paste inserts text as one undo step that replaces any selection.
func (m *Model) paste(text string) tea.Cmd {
	if m.focus != focusEditor || m.buf == nil {
		return nil
	}
	if m.hasMultiCursor() {
		if m.pasteMulti(text) {
			return scheduleHighlight(m.buf, m.buf.Version)
		}
		return nil
	}
	oldLines, oldEndLen := 0, 0
	if m.snip != nil && m.snip.tab == m.tab {
		oldLines = m.buf.LineCount()
		oldEndLen = len(m.buf.Line(m.snip.stops[m.snip.cur].end.Line))
	}
	edited := false
	m.buf.Atomic(func() {
		m.deleteSelection()
		edited = m.insertText(text)
	})
	m.snippetAdjust(oldLines, oldEndLen, edited)
	m.scrollToCursor()
	if edited {
		return scheduleHighlight(m.buf, m.buf.Version)
	}
	return nil
}

// OpenFile shows path in the editor and focuses it: it switches to the
// file's tab, or opens a new tab right after the active one. A file that
// cannot be opened adds no tab; the reason is put in the status bar.
func (m *Model) OpenFile(path string) error {
	if i := m.findTab(path); i >= 0 {
		m.activate(i)
		m.focus = focusEditor
		return nil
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
	t := &tab{buf: b, ec: config.ResolveEditorConfig(path), bufKey: lsp.Canonical(path)}
	t.rehighlight()
	m.reanchorMentorTab(t)
	at := m.active + 1
	m.tabs = append(m.tabs[:at], append([]*tab{t}, m.tabs[at:]...)...)
	m.activate(at)
	m.focus = focusEditor
	m.status = ""
	if m.recordState {
		_ = config.RecordFile(path)
	}
	return nil
}

// highlightDelay is how long typing must pause before the whole file is
// re-tokenized; meanwhile the previous spans stay on screen.
const (
	highlightDelay              = 150 * time.Millisecond
	asyncHighlightLineThreshold = 500
)

// highlightMsg asks to re-highlight buf if it is still at version.
type highlightMsg struct {
	buf     *buffer.Buffer
	version int
}

// highlightDoneMsg delivers asynchronously computed syntax spans for larger files.
type highlightDoneMsg struct {
	buf           *buffer.Buffer
	version       int
	spans         [][]highlight.Span
	spansStart    int
	spansWindowed bool
}

func scheduleHighlight(b *buffer.Buffer, version int) tea.Cmd {
	return tea.Tick(highlightDelay, func(time.Time) tea.Msg { return highlightMsg{buf: b, version: version} })
}

func rehighlightAsyncCmd(t *tab) tea.Cmd {
	b := t.buf
	ver := b.Version
	path := b.Path
	n := b.LineCount()
	if n > highlight.LargeFileLines {
		lo := max(0, t.top-highlight.WindowContextLines)
		hi := min(n, max(t.top+80+highlight.WindowContextLines, lo+1))
		var sb strings.Builder
		sb.Grow((hi - lo) * 48)
		for i := lo; i < hi; i++ {
			if i > lo {
				sb.WriteByte('\n')
			}
			sb.WriteString(string(b.Line(i)))
		}
		text := sb.String()
		return func() tea.Msg {
			return highlightDoneMsg{
				buf:           b,
				version:       ver,
				spans:         highlight.Highlight(path, text),
				spansStart:    lo,
				spansWindowed: true,
			}
		}
	}
	text := b.Text()
	return func() tea.Msg {
		return highlightDoneMsg{
			buf:           b,
			version:       ver,
			spans:         highlight.Highlight(path, text),
			spansStart:    0,
			spansWindowed: false,
		}
	}
}

func (m *Model) save() {
	if m.buf == nil {
		return
	}
	if !m.overwriteArmed {
		if st, err := m.buf.CheckDisk(); err == nil && st == buffer.DiskModified {
			m.overwriteArmed = true
			m.tab.diskWarned = true
			m.status = overwritePrompt
			return
		}
	}
	m.saveForce()
}

func (m *Model) saveForce() {
	if m.buf == nil {
		return
	}
	m.overwriteArmed = false
	if m.tab != nil {
		ec := m.tab.ec
		if ec.EndOfLine == "crlf" {
			m.buf.SetCRLF(true)
		} else if ec.EndOfLine == "lf" {
			m.buf.SetCRLF(false)
		}
		trim := m.cfg.TrimTrailingWhitespace
		if ec.TrimTrailingWhitespace != nil {
			trim = *ec.TrimTrailingWhitespace
		}
		if trim && m.buf.TrimTrailingWhitespace() {
			m.cur = m.buf.Clamp(m.cur)
			if m.selecting {
				m.anchor = m.buf.Clamp(m.anchor)
			}
		}
		if ec.InsertFinalNewline != nil && *ec.InsertFinalNewline {
			if m.buf.EnsureFinalNewline() {
				m.cur = m.buf.Clamp(m.cur)
			}
		}
	}
	if err := m.buf.Save(); err != nil {
		m.status = "save failed: " + err.Error()
		return
	}
	m.tab.diskWarned = false
	m.tab.recomputeGitGutter()
	if m.gitRoot != "" {
		m.gitDirty = true
	}
	m.status = "saved " + m.relPath(m.buf.Path)
	m.flushMentorState()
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
	if !m.treeVisible {
		return 0
	}
	limit := m.cfg.FileTreeWidth
	if limit < 15 || limit > 50 {
		limit = maxTreeWidth
	}
	if m.width >= 4*limit {
		return limit
	}
	return min(limit, max(15, m.width/4))
}

func (m Model) totalEditorWidth() int {
	if !m.treeVisible {
		return max(1, m.width)
	}
	return max(1, m.width-m.treeWidth()-1) // 1 = separator
}

func (m Model) editorWidth() int {
	total := m.totalEditorWidth()
	if m.split == splitVertical {
		lw, rw := m.splitPaneWidths(total)
		if rw > 0 {
			if m.activePane == 0 {
				return lw
			}
			return rw
		}
	}
	return total
}

func (m Model) bodyHeight() int { return max(1, m.height-1-m.workspaceBarHeight()) } // 1 = status bar + optional workspace bar

func (m Model) editorHeight() int {
	h := m.bodyHeight()
	if m.split != splitNone {
		paneH := h
		if len(m.tabs) > 1 && h >= 4 {
			paneH = h - 1
		}
		if m.split == splitHorizontal {
			th, bh := m.splitPaneHeights(paneH)
			if bh > 0 {
				if m.activePane == 0 {
					return max(1, th-1)
				}
				return max(1, bh-1)
			}
		}
		return max(1, paneH-1)
	}
	if len(m.tabs) > 0 {
		return max(1, h-1)
	}
	return h
}

var separatorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))

// View implements tea.Model: the full-screen (alternate screen) layout.
func (m Model) View() tea.View {
	if m.welcome != nil {
		v := tea.NewView(m.renderWelcome())
		v.AltScreen = true
		if m.cfg.MouseEnabled {
			v.MouseMode = tea.MouseModeCellMotion
		}
		return v
	}
	v := tea.NewView(m.render())
	v.AltScreen = true
	if m.cfg.MouseEnabled {
		v.MouseMode = tea.MouseModeCellMotion
	}
	v.Cursor = m.viewCursor()
	return v
}

func (m Model) viewCursor() *tea.Cursor {
	if m.workspace == wsAgents {
		return m.agentCursor()
	}
	if m.workspace == wsEditor {
		return m.editorCursor()
	}
	return nil
}

func (m Model) render() string {
	var sb strings.Builder
	if m.workspaceBarHeight() > 0 {
		sb.WriteString(m.renderWorkspaceBar())
		sb.WriteByte('\n')
	}
	h := m.bodyHeight()
	if m.workspace == wsGit {
		gitLines := m.renderGitWorkspace(h, max(1, m.width))
		gitLines = m.overlayConfirmPrompt(gitLines, max(1, m.width))
		gitLines = m.overlayUpdateModal(gitLines, max(1, m.width))
		gitLines = m.overlayReleaseNotes(gitLines, max(1, m.width))
		for i := 0; i < h; i++ {
			sb.WriteString(padRight(gitLines[i], max(1, m.width)))
			sb.WriteByte('\n')
		}
		sb.WriteString(m.renderStatus())
		return sb.String()
	}
	if m.workspace == wsAgents {
		agentLines := m.renderAgentWorkspace(h, max(1, m.width))
		agentLines = m.overlayConfirmPrompt(agentLines, max(1, m.width))
		agentLines = m.overlayUpdateModal(agentLines, max(1, m.width))
		agentLines = m.overlayReleaseNotes(agentLines, max(1, m.width))
		for i := 0; i < h; i++ {
			sb.WriteString(padRight(agentLines[i], max(1, m.width)))
			sb.WriteByte('\n')
		}
		sb.WriteString(m.renderStatus())
		return sb.String()
	}
	var treeLines []string
	if m.treeVisible {
		treeLines = m.renderTree(h)
	}
	totalW := m.totalEditorWidth()
	editorLines := m.renderEditorArea(h, totalW)
	editorLines = m.overlayMentorPopup(editorLines, totalW)
	editorLines = m.overlayPick(editorLines, totalW)
	editorLines = m.overlayHover(editorLines, totalW)
	editorLines = m.overlayDiagPopup(editorLines, totalW)
	editorLines = m.overlayHunkPopup(editorLines, totalW)
	editorLines = m.overlaySignature(editorLines, totalW)
	editorLines = m.overlayCompletion(editorLines, totalW)
	editorLines = m.overlayActions(editorLines, totalW)
	editorLines = m.overlayRename(editorLines, totalW)
	editorLines = m.overlayFind(editorLines, totalW)
	editorLines = m.overlayQuickOpen(editorLines, totalW)
	editorLines = m.overlaySearch(editorLines, totalW)
	editorLines = m.overlayDiagPalette(editorLines, totalW)
	editorLines = m.overlayTreeOp(editorLines, totalW)
	editorLines = m.overlayThemePicker(editorLines, totalW)
	editorLines = m.overlayTabPicker(editorLines, totalW)
	editorLines = m.overlayLSPConfig(editorLines, totalW)
	editorLines = m.overlayFormatPicker(editorLines, totalW)
	editorLines = m.overlayLinterPicker(editorLines, totalW)
	editorLines = m.overlayInstallPrompt(editorLines, totalW)
	editorLines = m.overlayProjectPicker(editorLines, totalW)
	editorLines = m.overlaySymbolPicker(editorLines, totalW)
	editorLines = m.overlayCommandPalette(editorLines, totalW)
	editorLines = m.overlayMentorPicker(editorLines, totalW)
	editorLines = m.overlayDiagTransient(editorLines, totalW)
	editorLines = m.overlayTreeHelp(editorLines, totalW)
	editorLines = m.overlayWhichKey(editorLines, totalW)
	editorLines = m.overlayLSPStatus(editorLines, totalW)
	editorLines = m.overlayConfirmPrompt(editorLines, totalW)
	editorLines = m.overlayUpdateModal(editorLines, totalW)
	editorLines = m.overlayReleaseNotes(editorLines, totalW)
	editorLines = m.overlayHelp(editorLines, totalW)
	if m.gutterWidth() >= totalW { // a column at or narrower than the gutter (tw clamped to 1) must not push the screen wider
		for i, l := range editorLines {
			editorLines[i] = padRight(l, totalW)
		}
	}
	sep := separatorStyle.Render("│")
	for i := 0; i < h; i++ {
		if m.treeVisible {
			sb.WriteString(treeLines[i])
			sb.WriteString(sep)
		}
		sb.WriteString(editorLines[i])
		sb.WriteByte('\n')
	}
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func (m Model) quitAgentsConfirmOpen() bool {
	return m.agentView != nil && m.agentView.confirm != nil && m.agentView.confirm.kind == "quit"
}

// confirmPopupVisible reports whether overlayConfirmPrompt has enough room to
// render a centered modal so the status bar can avoid repeating the prompt.
func (m Model) confirmPopupVisible() bool {
	if !m.quitArmed && !m.closeArmed && !m.overwriteArmed && !m.quitAgentsConfirmOpen() {
		return false
	}
	w := m.totalEditorWidth()
	if m.workspace == wsGit || m.workspace == wsAgents {
		w = max(1, m.width)
	}
	return w >= 22 && m.bodyHeight() >= 7
}

// overlayConfirmPrompt draws a centered confirmation popup when quitting,
// closing a dirty tab, or saving over an externally modified file, so narrow
// screens never truncate the warning.
func (m Model) overlayConfirmPrompt(lines []string, w int) []string {
	if m.quitAgentsConfirmOpen() {
		return m.overlayAgentConfirm(lines, w, m.agentView.confirm)
	}
	if (!m.quitArmed && !m.closeArmed && !m.overwriteArmed) || w < 22 || len(lines) < 7 {
		return lines
	}
	var title string
	var msgLines []string
	switch {
	case m.quitArmed:
		n := m.dirtyCount()
		noun := "file has"
		if n != 1 {
			noun = "files have"
		}
		title = " Unsaved Changes "
		msgLines = []string{
			fmt.Sprintf(" %d %s unsaved changes.", n, noun),
			"",
			" " + wkKeyStyle.Render("Ctrl+Q") + "  Quit without saving",
			" " + wkKeyStyle.Render("Ctrl+S") + "  Save current file",
			" " + wkKeyStyle.Render("Esc   ") + "  Cancel and stay in editor",
		}
	case m.closeArmed:
		name := "file"
		if m.buf != nil {
			name = filepath.Base(m.buf.Path)
		}
		title = " Close Unsaved File "
		msgLines = []string{
			fmt.Sprintf(" %s has unsaved changes.", name),
			"",
			" " + wkKeyStyle.Render("Ctrl+S") + "  Save and close tab",
			" " + wkKeyStyle.Render("Ctrl+W") + "  Discard changes and close",
			" " + wkKeyStyle.Render("Esc   ") + "  Cancel",
		}
	case m.overwriteArmed:
		name := "file"
		if m.buf != nil {
			name = filepath.Base(m.buf.Path)
		}
		title = " File Modified on Disk "
		msgLines = []string{
			fmt.Sprintf(" %s changed on disk since last load.", name),
			"",
			" " + wkKeyStyle.Render("Ctrl+S") + "  Overwrite disk with buffer",
			" " + wkKeyStyle.Render("Ctrl+R") + "  Reload from disk (discard edits)",
			" " + wkKeyStyle.Render("Esc   ") + "  Cancel",
		}
	}

	boxW := min(max(22, w-2), 58)
	inner := max(1, boxW-2)
	rows := make([]string, 0, len(msgLines))
	for _, ml := range msgLines {
		rows = append(rows, boxFill(ansi.Truncate(ml, inner, "…"), inner))
	}
	return overlayCenteredModal(lines, w, title, "", rows, boxW)
}

// padRight pads or truncates s (which may contain ANSI codes) to w cells.
func padRight(s string, w int) string {
	n := lipgloss.Width(s)
	if n > w {
		s = ansi.Truncate(s, w, "")
		n = lipgloss.Width(s)
	}
	if n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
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
