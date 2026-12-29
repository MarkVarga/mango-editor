package mdlite

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

var mathBlockStyle = lipgloss.NewStyle().Italic(true)

func isASCIIAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// findInlineMathEnd parses a $...$ or $$...$$ math span starting at s[start].
// It enforces Pandoc/GFM boundary rules so currency ($5 and $10) and shell
// variables ($PATH:$HOME) are left untouched.
func findInlineMathEnd(s string, start int) (content string, end int, ok bool) {
	if start >= len(s) || s[start] != '$' {
		return "", 0, false
	}
	// Inline $$...$$ span.
	if start+1 < len(s) && s[start+1] == '$' {
		for j := start + 2; j+1 < len(s); j++ {
			if s[j] == '\\' {
				j++
				continue
			}
			if s[j] == '$' && s[j+1] == '$' {
				inner := strings.TrimSpace(s[start+2 : j])
				if inner == "" {
					return "", 0, false
				}
				return inner, j + 2, true
			}
		}
		return "", 0, false
	}
	// Single-dollar inline math: opening $ cannot be glued to a preceding
	// ASCII word char or immediately followed by whitespace.
	if start > 0 && isASCIIAlnum(s[start-1]) {
		return "", 0, false
	}
	if start+1 >= len(s) || s[start+1] == ' ' || s[start+1] == '\t' || s[start+1] == '$' {
		return "", 0, false
	}
	for j := start + 1; j < len(s); j++ {
		if s[j] == '\\' && j+1 < len(s) {
			j++
			continue
		}
		if s[j] == '$' {
			if j == start+1 || s[j-1] == ' ' || s[j-1] == '\t' {
				return "", 0, false
			}
			if j+1 < len(s) && isASCIIAlnum(s[j+1]) {
				return "", 0, false
			}
			return s[start+1 : j], j + 1, true
		}
	}
	return "", 0, false
}

// findDelimMathEnd parses \(...\) or \[...\] math spans starting at s[start].
func findDelimMathEnd(s string, start int) (content string, end int, ok bool) {
	if start+1 >= len(s) || s[start] != '\\' {
		return "", 0, false
	}
	var closeCh byte
	switch s[start+1] {
	case '(':
		closeCh = ')'
	case '[':
		closeCh = ']'
	default:
		return "", 0, false
	}
	for j := start + 2; j+1 < len(s); j++ {
		if s[j] == '\\' {
			if s[j+1] == closeCh {
				inner := strings.TrimSpace(s[start+2 : j])
				if inner == "" {
					return "", 0, false
				}
				return inner, j + 2, true
			}
			j++ // skip escaped character (including \\)
		}
	}
	return "", 0, false
}

// layoutMath renders a display math block ($$...$$ or \[...\]) into styled lines.
func layoutMath(lines []string, w int) []outLine {
	raw := strings.TrimSpace(strings.Join(lines, "\n"))
	if raw == "" {
		return nil
	}
	p := &mathParser{s: raw, block: true}
	rendered := p.parseUntil(0)
	prefix := "  "
	if w < 3 {
		prefix = ""
	}
	var out []outLine
	for _, row := range strings.Split(rendered, "\n") {
		row = normalizeMathSpaces(row)
		if row == "" {
			continue
		}
		out = append(out, wrapLines(row, w, prefix, prefix, &mathBlockStyle)...)
	}
	return out
}

// renderMath converts an inline LaTeX math expression into readable Unicode.
func renderMath(tex string) string {
	p := &mathParser{s: strings.TrimSpace(tex)}
	return normalizeMathSpaces(p.parseUntil(0))
}

type mathParser struct {
	s     string
	i     int
	block bool
}

func (p *mathParser) skipSpaces() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\n' || p.s[p.i] == '\r') {
		p.i++
	}
}

func (p *mathParser) parseUntil(stop byte) string {
	var sb strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		if stop != 0 && c == stop {
			break
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			p.skipSpaces()
			appendSpaceIfNeeded(&sb)
		case '{':
			p.i++
			inner := p.parseUntil('}')
			if p.i < len(p.s) && p.s[p.i] == '}' {
				p.i++
			}
			sb.WriteString(inner)
		case '}':
			// Unmatched closing brace: consume and ignore.
			p.i++
		case '^':
			p.i++
			arg := p.parseArg()
			sb.WriteString(formatSuperscript(arg))
		case '_':
			p.i++
			arg := p.parseArg()
			sb.WriteString(formatSubscript(arg))
		case '\\':
			tok, binOp := p.parseCommand()
			if binOp {
				appendBinOp(&sb, tok)
			} else if tok != "" {
				if isClosingDelim(tok) {
					trimTrailingSpaces(&sb)
				}
				sb.WriteString(tok)
			}
		case '~':
			p.i++
			appendSpaceIfNeeded(&sb)
		case '&':
			p.i++
			sb.WriteString("  ")
		case '=', '<', '>':
			p.i++
			appendBinOp(&sb, string(c))
		case '+', '-':
			p.i++
			if isUnaryContext(sb.String()) {
				sb.WriteByte(c)
			} else {
				appendBinOp(&sb, string(c))
			}
		case ',', ';':
			p.i++
			trimTrailingSpaces(&sb)
			sb.WriteByte(c)
			if p.i < len(p.s) && p.s[p.i] != ')' && p.s[p.i] != ']' && p.s[p.i] != '}' {
				sb.WriteByte(' ')
			}
		case ')', ']':
			p.i++
			trimTrailingSpaces(&sb)
			sb.WriteByte(c)
		case '(', '[':
			p.i++
			sb.WriteByte(c)
		default:
			r, sz := utf8.DecodeRuneInString(p.s[p.i:])
			p.i += sz
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (p *mathParser) parseArg() string {
	p.skipSpaces()
	if p.i >= len(p.s) {
		return ""
	}
	if p.s[p.i] == '{' {
		p.i++
		res := p.parseUntil('}')
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
		}
		return normalizeMathSpaces(res)
	}
	if p.s[p.i] == '\\' {
		tok, _ := p.parseCommand()
		return normalizeMathSpaces(tok)
	}
	r, sz := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += sz
	return string(r)
}

func (p *mathParser) parseOptionalBracketArg() (string, bool) {
	p.skipSpaces()
	if p.i >= len(p.s) || p.s[p.i] != '[' {
		return "", false
	}
	p.i++
	res := p.parseUntil(']')
	if p.i < len(p.s) && p.s[p.i] == ']' {
		p.i++
	}
	return normalizeMathSpaces(res), true
}

// parseTextArg reads the braced argument of \text{...}, \mathrm{...}, etc.
// preserving literal characters and unescaping LaTeX text escapes (\_, \%, etc.).
func (p *mathParser) parseTextArg() string {
	p.skipSpaces()
	if p.i >= len(p.s) {
		return ""
	}
	if p.s[p.i] != '{' {
		r, sz := utf8.DecodeRuneInString(p.s[p.i:])
		p.i += sz
		return string(r)
	}
	p.i++ // consume '{'
	depth := 1
	var sb strings.Builder
	for p.i < len(p.s) && depth > 0 {
		c := p.s[p.i]
		switch c {
		case '{':
			depth++
			p.i++
		case '}':
			depth--
			p.i++
		case '\\':
			p.i++
			if p.i >= len(p.s) {
				break
			}
			nc := p.s[p.i]
			if !isASCIILetter(nc) {
				p.i++
				switch nc {
				case '_', '{', '}', '%', '&', '#', '$', '\\', ' ':
					sb.WriteByte(nc)
				case '~':
					sb.WriteByte(' ')
				default:
					sb.WriteByte(nc)
				}
			} else {
				start := p.i
				for p.i < len(p.s) && isASCIILetter(p.s[p.i]) {
					p.i++
				}
				cmd := p.s[start:p.i]
				if sym, ok := mathSymbols[cmd]; ok {
					sb.WriteString(sym)
				} else if cmd == "text" || cmd == "textbf" || cmd == "textit" || cmd == "mathrm" {
					sb.WriteString(p.parseTextArg())
				} else {
					sb.WriteByte('\\')
					sb.WriteString(cmd)
				}
			}
		default:
			r, sz := utf8.DecodeRuneInString(p.s[p.i:])
			p.i += sz
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (p *mathParser) parseDelimiter() string {
	p.skipSpaces()
	if p.i >= len(p.s) {
		return ""
	}
	if p.s[p.i] == '.' {
		p.i++
		return ""
	}
	if p.s[p.i] == '\\' {
		p.i++
		if p.i >= len(p.s) {
			return ""
		}
		if !isASCIILetter(p.s[p.i]) {
			c := p.s[p.i]
			p.i++
			if c == '|' {
				return "‖"
			}
			return string(c)
		}
		start := p.i
		for p.i < len(p.s) && isASCIILetter(p.s[p.i]) {
			p.i++
		}
		name := p.s[start:p.i]
		if sym, ok := mathDelims[name]; ok {
			return sym
		}
		if sym, ok := mathSymbols[name]; ok {
			return sym
		}
		return "\\" + name
	}
	r, sz := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += sz
	return string(r)
}

func (p *mathParser) parseCommand() (string, bool) {
	p.i++ // consume '\'
	if p.i >= len(p.s) {
		return "", false
	}
	c := p.s[p.i]
	if !isASCIILetter(c) {
		p.i++
		switch c {
		case '!':
			return "", false
		case ',', ':', ';', ' ':
			return " ", false
		case '|':
			return "‖", false
		case '\\':
			if p.block {
				return "\n", false
			}
			return "; ", false
		case '_', '{', '}', '%', '&', '#', '$':
			return string(c), false
		default:
			return string(c), false
		}
	}
	start := p.i
	for p.i < len(p.s) && isASCIILetter(p.s[p.i]) {
		p.i++
	}
	name := p.s[start:p.i]

	switch name {
	// Delimiter sizing prefixes.
	case "left", "right", "big", "Big", "bigg", "Bigg",
		"bigl", "bigr", "Bigl", "Bigr", "biggl", "biggr", "Biggl", "Biggr",
		"middle":
		return p.parseDelimiter(), false

	// Text / font wrappers.
	case "text", "textrm", "textbf", "textit", "texttt", "textsf",
		"mathrm", "mathbf", "mathit", "mathsf", "mathtt", "operatorname",
		"mbox", "hbox":
		return p.parseTextArg(), false

	case "mathbb":
		arg := p.parseArg()
		var sb strings.Builder
		for _, r := range arg {
			if bb, ok := mathBlackboard[r]; ok {
				sb.WriteRune(bb)
			} else {
				sb.WriteRune(r)
			}
		}
		return sb.String(), false

	case "mathcal", "mathscr", "mathfrak", "boldsymbol", "bm", "underline", "mathord":
		return p.parseArg(), false

	// Accents.
	case "hat", "widehat":
		return applyCombiningAccent(p.parseArg(), '\u0302'), false
	case "bar", "overline":
		return applyCombiningAccent(p.parseArg(), '\u0304'), false
	case "tilde", "widetilde":
		return applyCombiningAccent(p.parseArg(), '\u0303'), false
	case "vec":
		return applyCombiningAccent(p.parseArg(), '\u20D7'), false
	case "dot":
		return applyCombiningAccent(p.parseArg(), '\u0307'), false
	case "ddot":
		return applyCombiningAccent(p.parseArg(), '\u0308'), false

	// Fractions.
	case "frac", "dfrac", "tfrac", "cfrac":
		num := p.parseArg()
		den := p.parseArg()
		return formatFraction(num, den), false

	// Binomials.
	case "binom", "dbinom", "tbinom":
		n := p.parseArg()
		k := p.parseArg()
		return "C(" + n + ", " + k + ")", false

	// Roots.
	case "sqrt":
		idx, hasIdx := p.parseOptionalBracketArg()
		body := p.parseArg()
		rad := "√"
		if hasIdx {
			switch idx {
			case "3":
				rad = "∛"
			case "4":
				rad = "∜"
			default:
				rad = formatSuperscript(idx) + "√"
			}
		}
		if isSimpleAtom(body) {
			return rad + body, false
		}
		return rad + "(" + body + ")", false

	// Negation prefix.
	case "not":
		p.skipSpaces()
		if p.i < len(p.s) && p.s[p.i] == '=' {
			p.i++
			return "≠", true
		}
		if p.i < len(p.s) && p.s[p.i] == '\\' {
			saved := p.i
			tok, _ := p.parseCommand()
			switch tok {
			case "∈":
				return "∉", true
			case "≡":
				return "≢", true
			case "⊂":
				return "⊄", true
			case "⊆":
				return "⊈", true
			case "∼":
				return "≁", true
			case "≈":
				return "≉", true
			}
			p.i = saved
		}
		return "¬", false

	// Environments & layout directives.
	case "begin", "end":
		_ = p.parseTextArg()
		return "", false
	case "displaystyle", "textstyle", "scriptstyle", "scriptscriptstyle",
		"limits", "nolimits", "notag", "nonumber", "rm", "bf", "it":
		return "", false
	case "quad":
		return "  ", false
	case "qquad":
		return "    ", false
	case "enspace", "enskip", "thinspace", "medspace", "thickspace":
		return " ", false
	case "hspace", "vspace", "phantom", "hphantom", "vphantom", "color":
		_ = p.parseTextArg()
		return "", false
	case "textcolor":
		_ = p.parseTextArg()
		return p.parseArg(), false
	case "tag":
		return " (" + p.parseTextArg() + ")", false
	case "pmod":
		return " (mod " + p.parseArg() + ")", false
	}

	if sym, ok := mathBinOps[name]; ok {
		return sym, true
	}
	if sym, ok := mathDelims[name]; ok {
		return sym, false
	}
	if sym, ok := mathSymbols[name]; ok {
		return sym, false
	}
	if fn, ok := mathFuncs[name]; ok {
		p.skipSpaces()
		if p.i < len(p.s) && (isASCIIAlnum(p.s[p.i]) || p.s[p.i] == '\\') {
			return fn + " ", false
		}
		return fn, false
	}

	return "\\" + name, false
}

func formatFraction(num, den string) string {
	nNeed := needsFracParens(num)
	dNeed := needsFracParens(den)
	if !nNeed && !dNeed {
		return num + "/" + den
	}
	if nNeed {
		num = "(" + num + ")"
	}
	if dNeed {
		den = "(" + den + ")"
	}
	return num + " / " + den
}

func needsFracParens(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || isWrappedInMatchingParens(s) {
		return false
	}
	for _, r := range s {
		switch r {
		case ' ', '+', '-', '·', '×', '/', '÷', '=', ',':
			return true
		}
	}
	return false
}

func isWrappedInMatchingParens(s string) bool {
	if len(s) < 2 {
		return false
	}
	open, closeCh := s[0], s[len(s)-1]
	if !((open == '(' && closeCh == ')') || (open == '[' && closeCh == ']')) {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == open {
			depth++
		} else if s[i] == closeCh {
			depth--
			if depth == 0 && i < len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}

func isSimpleAtom(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	if utf8.RuneCountInString(s) == 1 {
		return true
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func applyCombiningAccent(s string, comb rune) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) == 1 {
		return s + string(comb)
	}
	return s
}

func formatSuperscript(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if conv, ok := mapRunes(s, superRunes); ok {
		return conv
	}
	if isSimpleAtom(s) {
		return "^" + s
	}
	return "^(" + s + ")"
}

func formatSubscript(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if conv, ok := mapRunes(s, subRunes); ok {
		return conv
	}
	if isSimpleAtom(s) {
		return "_" + s
	}
	return "_(" + s + ")"
}

func mapRunes(s string, table map[rune]rune) (string, bool) {
	var sb strings.Builder
	for _, r := range s {
		if r == ' ' {
			continue
		}
		mapped, ok := table[r]
		if !ok {
			return "", false
		}
		sb.WriteRune(mapped)
	}
	if sb.Len() == 0 {
		return "", false
	}
	return sb.String(), true
}

func isClosingDelim(tok string) bool {
	switch tok {
	case ")", "]", "}", "⟩", "⌋", "⌉":
		return true
	}
	return false
}

func appendSpaceIfNeeded(sb *strings.Builder) {
	s := sb.String()
	if s == "" {
		return
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	switch r {
	case ' ', '(', '[', '{', '⟨', '⌊', '⌈', '\n':
		return
	}
	sb.WriteByte(' ')
}

func trimTrailingSpaces(sb *strings.Builder) {
	s := sb.String()
	trimmed := strings.TrimRight(s, " ")
	if len(trimmed) != len(s) {
		sb.Reset()
		sb.WriteString(trimmed)
	}
}

func appendBinOp(sb *strings.Builder, op string) {
	appendSpaceIfNeeded(sb)
	sb.WriteString(op)
	sb.WriteByte(' ')
}

func isUnaryContext(s string) bool {
	trimmed := strings.TrimRight(s, " ")
	if trimmed == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(trimmed)
	switch r {
	case '(', '[', '{', '=', '+', '-', '<', '>', ',', ';', '/', '^', '_',
		'·', '×', '÷', '≤', '≥', '≠', '≈', '≡', '→', '←', '⇒', '∈', '\n':
		return true
	}
	return false
}

func normalizeMathSpaces(s string) string {
	var sb strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' {
			if sb.Len() > 0 && !prevSpace {
				sb.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		sb.WriteRune(r)
		prevSpace = false
	}
	return strings.TrimSpace(sb.String())
}

var superRunes = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'n': 'ⁿ', 'i': 'ⁱ',
}

var subRunes = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '=': '₌', '(': '₍', ')': '₎',
	'a': 'ₐ', 'e': 'ₑ', 'h': 'ₕ', 'i': 'ᵢ', 'j': 'ⱼ',
	'k': 'ₖ', 'l': 'ₗ', 'm': 'ₘ', 'n': 'ₙ', 'o': 'ₒ',
	'p': 'ₚ', 'r': 'ᵣ', 's': 'ₛ', 't': 'ₜ', 'u': 'ᵤ',
	'v': 'ᵥ', 'x': 'ₓ',
}

var mathBlackboard = map[rune]rune{
	'C': 'ℂ', 'E': '𝔼', 'F': '𝔽', 'H': 'ℍ',
	'N': 'ℕ', 'P': 'ℙ', 'Q': 'ℚ', 'R': 'ℝ', 'Z': 'ℤ',
}

var mathDelims = map[string]string{
	"langle": "⟨", "rangle": "⟩",
	"lfloor": "⌊", "rfloor": "⌋",
	"lceil": "⌈", "rceil": "⌉",
	"lvert": "|", "rvert": "|",
	"lVert": "‖", "rVert": "‖",
	"vert": "|", "Vert": "‖",
	"lbrace": "{", "rbrace": "}",
	"backslash": `\`,
}

// mathBinOps are binary operators / relations rendered with surrounding spaces.
var mathBinOps = map[string]string{
	"cdot": "·", "times": "×", "div": "÷", "pm": "±", "mp": "∓",
	"ast": "∗", "star": "⋆", "circ": "∘", "bullet": "•",
	"oplus": "⊕", "otimes": "⊗", "setminus": "∖",
	"le": "≤", "leq": "≤", "ge": "≥", "geq": "≥",
	"ne": "≠", "neq": "≠", "approx": "≈", "equiv": "≡",
	"sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝",
	"ll": "≪", "gg": "≫", "doteq": "≐", "prec": "≺", "succ": "≻",
	"to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←",
	"leftrightarrow": "↔", "Rightarrow": "⇒", "implies": "⇒",
	"Leftarrow": "⇐", "Leftrightarrow": "⇔", "iff": "⇔",
	"mapsto": "↦", "longrightarrow": "→", "longleftarrow": "←",
	"in": "∈", "notin": "∉", "ni": "∋",
	"subset": "⊂", "subseteq": "⊆", "supset": "⊃", "supseteq": "⊇",
	"cup": "∪", "cap": "∩",
	"land": "∧", "wedge": "∧", "lor": "∨", "vee": "∨",
	"vdash": "⊢", "models": "⊨", "mid": "|", "parallel": "∥", "perp": "⊥",
}

var mathSymbols = map[string]string{
	// Greek lowercase.
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ",
	"epsilon": "ε", "varepsilon": "ε", "zeta": "ζ", "eta": "η",
	"theta": "θ", "vartheta": "θ", "iota": "ι", "kappa": "κ",
	"lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ",
	"pi": "π", "varpi": "π", "rho": "ρ", "varrho": "ρ",
	"sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ",
	"phi": "φ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	// Greek uppercase.
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ",
	"Xi": "Ξ", "Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ",
	"Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	// Operators, quantifiers, calculus & misc symbols.
	"infty": "∞", "partial": "∂", "nabla": "∇",
	"forall": "∀", "exists": "∃", "nexists": "∄",
	"emptyset": "∅", "varnothing": "∅",
	"lnot": "¬", "neg": "¬", "top": "⊤", "bot": "⊥",
	"therefore": "∴", "because": "∵",
	"sum": "∑", "prod": "∏", "coprod": "∐",
	"int": "∫", "iint": "∬", "iiint": "∭", "oint": "∮",
	"bigcup": "⋃", "bigcap": "⋂", "bigoplus": "⨁", "bigotimes": "⨂",
	"dots": "…", "ldots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱",
	"prime": "′", "angle": "∠", "degree": "°",
	"uparrow": "↑", "downarrow": "↓", "updownarrow": "↕",
	"ell": "ℓ", "hbar": "ℏ", "aleph": "ℵ", "Re": "ℜ", "Im": "ℑ",
	"checkmark": "✓", "dagger": "†", "ddagger": "‡",
}

var mathFuncs = map[string]string{
	"log": "log", "ln": "ln", "exp": "exp",
	"sin": "sin", "cos": "cos", "tan": "tan",
	"cot": "cot", "sec": "sec", "csc": "csc",
	"arcsin": "arcsin", "arccos": "arccos", "arctan": "arctan",
	"sinh": "sinh", "cosh": "cosh", "tanh": "tanh",
	"lim": "lim", "limsup": "lim sup", "liminf": "lim inf",
	"sup": "sup", "inf": "inf", "max": "max", "min": "min",
	"arg": "arg", "argmax": "argmax", "argmin": "argmin",
	"det": "det", "dim": "dim", "gcd": "gcd", "ker": "ker",
	"deg": "deg", "Pr": "Pr", "mod": "mod", "bmod": "mod",
}
