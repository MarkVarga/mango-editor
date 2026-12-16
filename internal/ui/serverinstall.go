package ui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/MarkVarga/mango-editor/internal/install"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// serverInstaller installs language servers; tests use a fake.
type serverInstaller interface {
	Installed(name string) (string, bool)
	Install(ctx context.Context, spec lsp.ServerSpec) (string, error)
	LogPath(name string) string
}

// masonInstaller installs from mason-registry recipes into
// <user cache>/mango/servers.
type masonInstaller struct {
	root     string // .../mango/servers
	cacheDir string // .../mango (registry cache, logs)
}

func newMasonInstaller() (*masonInstaller, error) {
	root, err := install.DefaultRoot()
	if err != nil {
		return nil, err
	}
	return &masonInstaller{root: root, cacheDir: filepath.Dir(root)}, nil
}

func (mi *masonInstaller) Installed(name string) (string, bool) {
	return (&install.Installer{Root: mi.root}).Installed(name)
}

func (mi *masonInstaller) LogPath(name string) string {
	return filepath.Join(mi.cacheDir, "install-"+name+".log")
}

func (mi *masonInstaller) Install(ctx context.Context, spec lsp.ServerSpec) (string, error) {
	if err := os.MkdirAll(mi.cacheDir, 0o755); err != nil {
		return "", err
	}
	logf, err := os.Create(mi.LogPath(spec.Mason))
	if err != nil {
		return "", err
	}
	defer logf.Close()
	pkgs, err := install.LoadRegistry(ctx, mi.cacheDir, &http.Client{}, install.RegistryURL)
	if err != nil {
		return "", err
	}
	p, ok := install.Find(pkgs, spec.Mason)
	if !ok {
		return "", fmt.Errorf("%s is not in the mason registry", spec.Mason)
	}
	recipe, err := install.ResolveRecipe(p, spec.Command, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(logf, "installing %s %s (%s)\n", recipe.Name, recipe.Version, recipe.Kind)
	exe, err := install.New(mi.root, logf).Install(ctx, recipe, logf)
	if err != nil {
		fmt.Fprintf(logf, "FAILED: %v\n", err)
	}
	return exe, err
}

// stateMissing marks a server that can be installed; the status bar asks.
const stateMissing = "missing"

// stateFailed marks a failed install; lspManager.failures holds why.
const stateFailed = "install failed"

type installFailure struct{ reason, log string }

type serverInstalledMsg struct {
	spec lsp.ServerSpec
	exe  string
	err  error
}

// find resolves a server: PATH and Go's bin folder first, then Mango's own
// installs.
func (lm *lspManager) find(spec lsp.ServerSpec) (string, error) {
	exe, err := lm.resolve(spec)
	if err == nil {
		return exe, nil
	}
	if lm.installer != nil && spec.Mason != "" {
		if p, ok := lm.installer.Installed(spec.Mason); ok {
			return p, nil
		}
	}
	return "", err
}

// installServer runs the install in a tea.Cmd; quitting cancels it.
func (lm *lspManager) installServer(spec lsp.ServerSpec) tea.Cmd {
	lm.state[spec.Name] = "installing…"
	lm.starting.Add(1)
	return func() tea.Msg {
		defer lm.starting.Done()
		exe, err := lm.installer.Install(lm.ctx, spec)
		return serverInstalledMsg{spec: spec, exe: exe, err: err}
	}
}

func (lm *lspManager) handleInstalled(msg serverInstalledMsg) tea.Cmd {
	if msg.err != nil {
		lm.state[msg.spec.Name] = stateFailed
		lm.failures[msg.spec.Name] = installFailure{reason: msg.err.Error(), log: lm.installer.LogPath(msg.spec.Mason)}
		return nil
	}
	lm.state[msg.spec.Name] = "starting"
	return lm.startServer(msg.spec, msg.exe)
}

// pendingInstall returns the open buffer's server when the status bar is
// asking whether to install it.
func (m Model) pendingInstall() (lsp.ServerSpec, bool) {
	if m.buf == nil {
		return lsp.ServerSpec{}, false
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok || m.lsp.state[spec.Name] != stateMissing {
		return lsp.ServerSpec{}, false
	}
	return spec, true
}

// fitFailure builds "<name>: install failed: <reason> (log: <path>)" within
// width cells. The log path is what the user needs, so the reason is
// shortened first, then dropped, and finally only the end of the path stays.
func fitFailure(name, reason, log string, width int) string {
	tail := " (log: " + log + ")"
	head := name + ": install failed: "
	if full := head + reason + tail; runewidth.StringWidth(full) <= width {
		return full
	}
	if avail := width - runewidth.StringWidth(head+tail); avail >= 12 {
		return head + ellipsize(reason, avail) + tail
	}
	if short := name + ": install failed" + tail; runewidth.StringWidth(short) <= width {
		return short
	}
	// Very narrow: the path matters more than the label.
	prefix := "log: …"
	if keep := width - runewidth.StringWidth(prefix); keep > 0 {
		r := []rune(log)
		return prefix + string(r[max(0, len(r)-keep):])
	}
	return ""
}

func ellipsize(s string, width int) string {
	if runewidth.StringWidth(s) <= width {
		return s
	}
	return runewidth.Truncate(s, width, "…")
}

// overlayInstallPrompt draws a compact non-blocking popup when the active
// buffer's configured language server is not installed, so narrow screens
// (e.g. tablets/phones) never truncate the install prompt.
func (m Model) overlayInstallPrompt(lines []string, w int) []string {
	if w < 22 || len(lines) < 7 {
		return lines
	}
	// Don't compete with other popups/modals.
	if m.lspCfg != nil || m.fmtPick != nil || m.lintPick != nil || m.tabPick != nil || m.projectPick != nil || m.themePick != nil ||
		m.quick != nil || m.search != nil || m.diagList != nil || m.treeOp != nil ||
		m.helpOpen || m.chordArmed || m.hunkPop != nil || m.hover != nil || m.diagPop != nil {
		return lines
	}
	spec, ok := m.pendingInstall()
	if !ok {
		return lines
	}
	inner := max(20, min(58, w-2))
	ext := strings.ToLower(filepath.Ext(m.buf.Path))
	title := " Language Server Not Installed "
	foot := " Ctrl+R install · Ctrl+K l c configure · Esc dismiss "

	msgLines := []string{
		fmt.Sprintf(" %s is not installed for %s files.", spec.Name, ext),
		"",
		" " + wkKeyStyle.Render("Ctrl+R    ") + " Install " + spec.Name + " via Mason",
		" " + wkKeyStyle.Render("Ctrl+K l c") + " Configure or choose another LSP",
		" " + wkKeyStyle.Render("Esc       ") + " Dismiss (continue without LSP)",
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, ml := range msgLines {
		box = append(box, pickBoxStyle.Render("│")+boxFill(ansi.Truncate(ml, inner, "…"), inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	bw := ansi.StringWidth(box[0])
	col := max(0, (w-bw)/2)
	startRow := max(0, len(lines)-len(box)-1)
	out := append([]string(nil), lines...)
	for i, bRow := range box {
		r := startRow + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", max(0, col-ansi.StringWidth(left)))
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(ansi.Truncate(left+bRow+right, w, ""), w)
	}
	return out
}

// shortenHome writes the home folder as ~ to save status-bar space.
func shortenHome(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(path, home) {
		return "~" + path[len(home):]
	}
	return path
}
