package ui

import (
	"image/color"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"

	"mango-editor/internal/lsp"
)

var (
	tabStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	tabActiveStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("252")).Bold(true)
	tabErrorFg     = lipgloss.Color("196") // same red/yellow as the gutter markers
	tabWarnFg      = lipgloss.Color("214")
)

const (
	tabSep       = "│"
	tabMoreLeft  = "‹"
	tabMoreRight = "›"
)

// tabLabels names each path by its base name; paths sharing a base name get
// the shortest trailing path that tells them apart ("ui/app.go").
func tabLabels(paths []string) []string {
	parts := make([][]string, len(paths))
	for i, p := range paths {
		parts[i] = strings.Split(strings.ReplaceAll(filepath.ToSlash(p), `\`, "/"), "/")
	}
	suffix := func(i, k int) string {
		ps := parts[i]
		return strings.Join(ps[max(0, len(ps)-k):], "/")
	}
	out := make([]string, len(paths))
	for i := range paths {
		for k := 1; ; k++ {
			l, unique := suffix(i, k), true
			for j := range paths {
				if j != i && suffix(j, k) == l {
					unique = false
					break
				}
			}
			if unique || k >= len(parts[i]) {
				out[i] = l
				break
			}
		}
	}
	return out
}

// editorHeight is the number of text rows: the body minus the tab bar.
func (m Model) editorHeight() int {
	if len(m.tabs) > 0 {
		return max(1, m.bodyHeight()-1)
	}
	return m.bodyHeight()
}

// renderTabBar draws the tabs in exactly w cells, scrolled so the active
// tab is visible; ‹ and › mark tabs hidden on either side.
func (m Model) renderTabBar(w int) string {
	n := len(m.tabs)
	paths := make([]string, n)
	for i, t := range m.tabs {
		paths[i] = t.buf.Path
	}
	labels := tabLabels(paths)
	texts := make([]string, n)
	widths := make([]int, n)
	for i, t := range m.tabs {
		texts[i] = " " + labels[i] + " "
		if t.buf.Dirty {
			texts[i] += "● "
		}
		widths[i] = lipgloss.Width(texts[i])
	}
	span := func(s, e int) int { // cells for tabs [s, e) plus separators and markers
		c := e - s - 1
		for i := s; i < e; i++ {
			c += widths[i]
		}
		if s > 0 {
			c++
		}
		if e < n {
			c++
		}
		return c
	}
	a := max(0, m.active)
	s, e := 0, a+1
	for s < a && span(s, e) > w {
		s++
	}
	for e < n && span(s, e+1) <= w {
		e++
	}
	var sb strings.Builder
	if s > 0 {
		sb.WriteString(tabStyle.Render(tabMoreLeft))
	}
	for i := s; i < e; i++ {
		if i > s {
			sb.WriteString(separatorStyle.Render(tabSep))
		}
		st := tabStyle
		if i == a {
			st = tabActiveStyle
		}
		if fg := m.tabDiagColor(m.tabs[i]); fg != nil {
			st = st.Foreground(fg)
		}
		sb.WriteString(st.Render(texts[i]))
	}
	if e < n {
		sb.WriteString(tabStyle.Render(tabMoreRight))
	}
	return padRight(sb.String(), w)
}

// tabDiagColor is red when t's file has errors, yellow for warnings only,
// nil otherwise.
func (m Model) tabDiagColor(t *tab) color.Color {
	worst := 0
	for _, d := range m.lsp.diags[t.bufKey] {
		if d.Severity == lsp.SeverityError || (d.Severity == lsp.SeverityWarning && worst == 0) {
			worst = d.Severity
		}
	}
	switch worst {
	case lsp.SeverityError:
		return tabErrorFg
	case lsp.SeverityWarning:
		return tabWarnFg
	}
	return nil
}
