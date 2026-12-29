package mdlite

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// findCodeSpanEnd returns the end byte index right after the closing backtick
// fence matching s[start:], if one exists on the same line.
func findCodeSpanEnd(s string, start int) (int, bool) {
	n := 1
	for start+n < len(s) && s[start+n] == '`' {
		n++
	}
	fence := s[start : start+n]
	for j := start + n; j < len(s); j++ {
		if strings.HasPrefix(s[j:], fence) && (j+n >= len(s) || s[j+n] != '`') && s[j-1] != '`' {
			return j + n, true
		}
	}
	return 0, false
}

// splitTableRow splits a GFM pipe-table row into trimmed cell strings.
// Returns (nil, false) if line contains no unescaped table pipe outside code spans.
func splitTableRow(line string) ([]string, bool) {
	s := strings.TrimSpace(line)
	if !strings.Contains(s, "|") {
		return nil, false
	}

	var cells []string
	var cur strings.Builder
	hasPipe := false
	lastWasPipe := false

	i := 0
	if len(s) > 0 && s[0] == '|' {
		hasPipe = true
		lastWasPipe = true
		i = 1
	}
	for i < len(s) {
		c := s[i]
		if c == '\\' && i+1 < len(s) && s[i+1] == '|' {
			cur.WriteByte('|')
			lastWasPipe = false
			i += 2
			continue
		}
		if c == '`' {
			if end, ok := findCodeSpanEnd(s, i); ok {
				for k := i; k < end; k++ {
					if s[k] == '\\' && k+1 < end && s[k+1] == '|' {
						cur.WriteByte('|')
						k++
						continue
					}
					cur.WriteByte(s[k])
				}
				lastWasPipe = false
				i = end
				continue
			}
		}
		if c == '|' {
			hasPipe = true
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			lastWasPipe = true
			i++
			continue
		}
		cur.WriteByte(c)
		lastWasPipe = false
		i++
	}
	if !hasPipe {
		return nil, false
	}
	if !lastWasPipe {
		cells = append(cells, strings.TrimSpace(cur.String()))
	}
	if len(cells) == 0 {
		return nil, false
	}
	return cells, true
}

// parseTableSeparator parses a GFM delimiter row (e.g. | :--- | :---: | ---: |).
func parseTableSeparator(line string) ([]tableAlign, bool) {
	cells, ok := splitTableRow(line)
	if !ok || len(cells) == 0 {
		return nil, false
	}
	aligns := make([]tableAlign, len(cells))
	for i, c := range cells {
		if !reTableDelim.MatchString(c) {
			return nil, false
		}
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		switch {
		case left && right:
			aligns[i] = alignCenter
		case right:
			aligns[i] = alignRight
		default:
			aligns[i] = alignLeft
		}
	}
	return aligns, true
}

// cellParagraphs splits a table cell on <br>/<br/> tags outside inline code
// spans and strips inline Markdown from each segment.
func cellParagraphs(raw string) []string {
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] == '`' {
			if end, ok := findCodeSpanEnd(raw, i); ok {
				cur.WriteString(raw[i:end])
				i = end
				continue
			}
		}
		if raw[i] == '<' {
			if loc := reTableBR.FindStringIndex(raw[i:]); loc != nil && loc[0] == 0 {
				parts = append(parts, inline(strings.TrimSpace(cur.String())))
				cur.Reset()
				i += loc[1]
				continue
			}
		}
		cur.WriteByte(raw[i])
		i++
	}
	parts = append(parts, inline(strings.TrimSpace(cur.String())))
	return parts
}

func wrapCell(paras []string, colW int) []string {
	var out []string
	for _, p := range paras {
		words := strings.Fields(p)
		if len(words) == 0 {
			if len(paras) > 1 {
				out = append(out, "")
			}
			continue
		}
		cur, curW := "", 0
		for _, word := range words {
			ww := ansi.StringWidth(word)
			switch {
			case ww > colW:
				if cur != "" {
					out = append(out, cur)
					cur, curW = "", 0
				}
				pieces := breakCells(word, colW)
				for _, piece := range pieces[:len(pieces)-1] {
					out = append(out, piece)
				}
				last := pieces[len(pieces)-1]
				cur, curW = last, ansi.StringWidth(last)
			case cur == "":
				cur, curW = word, ww
			case curW+1+ww <= colW:
				cur += " " + word
				curW += 1 + ww
			default:
				out = append(out, cur)
				cur, curW = word, ww
			}
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func alignCell(text string, colW int, align tableAlign, st *lipgloss.Style) string {
	sw := ansi.StringWidth(text)
	pad := max(0, colW-sw)
	rendered := text
	if st != nil && text != "" {
		rendered = st.Render(text)
	}
	switch align {
	case alignRight:
		return strings.Repeat(" ", pad) + rendered
	case alignCenter:
		left := pad / 2
		right := pad - left
		return strings.Repeat(" ", left) + rendered + strings.Repeat(" ", right)
	default:
		return rendered + strings.Repeat(" ", pad)
	}
}

func tableRuleLine(colW []int, pad int, left, mid, right string) outLine {
	var sb strings.Builder
	sb.WriteString(left)
	for i, cw := range colW {
		if i > 0 {
			sb.WriteString(mid)
		}
		sb.WriteString(strings.Repeat("─", cw+2*pad))
	}
	sb.WriteString(right)
	return outLine{s: tableBorderStyle.Render(sb.String())}
}

func layoutTable(tb *tableBlock, w int) []outLine {
	ncols := len(tb.header)
	if ncols == 0 {
		return nil
	}

	// Clean inline markdown and split <br> breaks for header and all body rows.
	headerParas := make([][]string, ncols)
	bodyParas := make([][][]string, len(tb.rows))
	natW := make([]int, ncols)
	minW := make([]int, ncols)

	measure := func(c int, paras []string) {
		for _, p := range paras {
			if pw := ansi.StringWidth(p); pw > natW[c] {
				natW[c] = pw
			}
			for _, r := range p {
				if rw := runewidth.RuneWidth(r); rw > minW[c] {
					minW[c] = rw
				}
			}
		}
	}

	for c := 0; c < ncols; c++ {
		minW[c] = 1
		natW[c] = 1
		headerParas[c] = cellParagraphs(tb.header[c])
		measure(c, headerParas[c])
	}
	for r, row := range tb.rows {
		bodyParas[r] = make([][]string, ncols)
		for c := 0; c < ncols; c++ {
			bodyParas[r][c] = cellParagraphs(row[c])
			measure(c, bodyParas[r][c])
		}
	}

	minSum := 0
	for c := 0; c < ncols; c++ {
		if natW[c] < minW[c] {
			natW[c] = minW[c]
		}
		minSum += minW[c]
	}

	// Choose padded (│ x │) or compact (│x│) borders, or fall back to wrapped
	// pipe lines when the viewport is too narrow to box all columns.
	pad := 1
	avail := w - (3*ncols + 1)
	if minSum > avail {
		pad = 0
		avail = w - (ncols + 1)
	}
	if minSum > avail {
		return layoutTableFallback(headerParas, bodyParas, w)
	}

	// Water-fill column widths from minW[c] up to natW[c] within avail so short
	// columns keep their natural width while wide columns share remaining room.
	colW := make([]int, ncols)
	used := 0
	for c := 0; c < ncols; c++ {
		colW[c] = minW[c]
		used += colW[c]
	}
	for used < avail {
		minCur := -1
		for c := 0; c < ncols; c++ {
			if colW[c] < natW[c] && (minCur < 0 || colW[c] < minCur) {
				minCur = colW[c]
			}
		}
		if minCur < 0 {
			break
		}
		for c := 0; c < ncols && used < avail; c++ {
			if colW[c] < natW[c] && colW[c] == minCur {
				colW[c]++
				used++
			}
		}
	}

	// Wrap header and body rows against the final column widths.
	wrapRow := func(rowParas [][]string) ([][]string, int) {
		cells := make([][]string, ncols)
		height := 1
		for c := 0; c < ncols; c++ {
			cells[c] = wrapCell(rowParas[c], colW[c])
			if len(cells[c]) > height {
				height = len(cells[c])
			}
		}
		return cells, height
	}

	hdrCells, hdrH := wrapRow(headerParas)
	bodyCells := make([][][]string, len(bodyParas))
	bodyH := make([]int, len(bodyParas))
	hasMultiLineBody := false
	for r := range bodyParas {
		bodyCells[r], bodyH[r] = wrapRow(bodyParas[r])
		if bodyH[r] > 1 {
			hasMultiLineBody = true
		}
	}

	vbar := tableBorderStyle.Render("│")
	padStr := strings.Repeat(" ", pad)
	emitRow := func(cells [][]string, height int, st *lipgloss.Style) []outLine {
		lines := make([]outLine, height)
		for lineIdx := 0; lineIdx < height; lineIdx++ {
			var sb strings.Builder
			sb.WriteString(vbar)
			for c := 0; c < ncols; c++ {
				txt := ""
				if lineIdx < len(cells[c]) {
					txt = cells[c][lineIdx]
				}
				sb.WriteString(padStr)
				sb.WriteString(alignCell(txt, colW[c], tb.aligns[c], st))
				sb.WriteString(padStr)
				sb.WriteString(vbar)
			}
			lines[lineIdx] = outLine{s: sb.String()}
		}
		return lines
	}

	var out []outLine
	out = append(out, tableRuleLine(colW, pad, "┌", "┬", "┐"))
	out = append(out, emitRow(hdrCells, hdrH, &headStyle)...)
	if len(bodyCells) > 0 {
		sep := tableRuleLine(colW, pad, "├", "┼", "┤")
		out = append(out, sep)
		for r := range bodyCells {
			if r > 0 && hasMultiLineBody {
				out = append(out, sep)
			}
			out = append(out, emitRow(bodyCells[r], bodyH[r], nil)...)
		}
	}
	out = append(out, tableRuleLine(colW, pad, "└", "┴", "┘"))
	return out
}

func layoutTableFallback(headerParas [][]string, bodyParas [][][]string, w int) []outLine {
	joinRow := func(row [][]string) string {
		cols := make([]string, len(row))
		for c, paras := range row {
			cols[c] = strings.Join(paras, " ")
		}
		return strings.Join(cols, " | ")
	}
	var out []outLine
	out = append(out, wrapLines(joinRow(headerParas), w, "", "", &headStyle)...)
	if len(bodyParas) > 0 {
		out = append(out, outLine{rule: true})
		for _, row := range bodyParas {
			out = append(out, wrapLines(joinRow(row), w, "", "", nil)...)
		}
	}
	return out
}
