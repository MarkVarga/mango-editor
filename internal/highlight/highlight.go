// Package highlight turns source text into styled spans per line using Chroma.
package highlight

import (
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"

	"github.com/MarkVarga/mango-editor/internal/theme"
)

// TokenKind is the coarse category of a span, used to tell comments and
// strings from code.
type TokenKind uint8

const (
	TokenOther TokenKind = iota
	TokenComment
	TokenString
)

// Span styles runes [Start, End) of one line.
type Span struct {
	Start, End int
	Style      lipgloss.Style
	Kind       TokenKind
}

// KindAt returns the kind of the span covering rune col, or TokenOther.
func KindAt(spans []Span, col int) TokenKind {
	for _, s := range spans {
		if s.Start <= col && col < s.End {
			return s.Kind
		}
	}
	return TokenOther
}

func kindOf(t chroma.TokenType) TokenKind {
	switch {
	case t.InCategory(chroma.Comment):
		return TokenComment
	case t.InSubCategory(chroma.LiteralString):
		return TokenString
	}
	return TokenOther
}

// LineSpans lexes one line of text on its own (no earlier lines as context) and
// returns its spans. It is for a quick answer about the line being typed when
// the buffer's spans are stale.
func LineSpans(filename, lineText string) []Span {
	if out := Highlight(filename, lineText); len(out) > 0 {
		return out[0]
	}
	return nil
}

// MaxBytes is the largest text that gets highlighted in a single Highlight call.
const MaxBytes = 1 << 20

// LargeFileLines is the line-count threshold above which the editor switches
// from whole-file highlighting to viewport-scoped highlighting so 10k-50k+
// line files stay instantaneous on every edit and scroll.
const (
	LargeFileLines     = 2000
	WindowContextLines = 120
)

// compiledStyle caches Chroma TokenType -> Lip Gloss style conversions for
// one Chroma style so Highlight never rebuilds lipgloss.Style per token.
type compiledStyle struct {
	style *chroma.Style
	mu    sync.RWMutex
	cache map[chroma.TokenType]lipgloss.Style
}

func newCompiledStyle(st *chroma.Style) *compiledStyle {
	return &compiledStyle{
		style: st,
		cache: make(map[chroma.TokenType]lipgloss.Style, 64),
	}
}

func (cs *compiledStyle) get(tt chroma.TokenType) lipgloss.Style {
	cs.mu.RLock()
	st, ok := cs.cache[tt]
	cs.mu.RUnlock()
	if ok {
		return st
	}
	st = toLipgloss(cs.style.Get(tt))
	cs.mu.Lock()
	cs.cache[tt] = st
	cs.mu.Unlock()
	return st
}

const maxCachedLexers = 256

var (
	styleMu         sync.RWMutex
	activeStyleName = theme.MangoMidnightDusk.Name
	activeCustom    *chroma.Style
	activeCompiled  *compiledStyle

	lexerCacheMu sync.RWMutex
	lexerCache   = map[string]chroma.Lexer{}
)

func matchLexer(filename string) chroma.Lexer {
	key := strings.ToLower(filepath.Ext(filename))
	if key == "" {
		key = filepath.Base(filename)
	}
	lexerCacheMu.RLock()
	lex, ok := lexerCache[key]
	lexerCacheMu.RUnlock()
	if ok {
		return lex
	}
	lex = lexers.Match(filename)
	if lex == nil {
		lex = lexers.Fallback
	}
	lex = chroma.Coalesce(lex)
	lexerCacheMu.Lock()
	if len(lexerCache) >= maxCachedLexers {
		clear(lexerCache)
	}
	lexerCache[key] = lex
	lexerCacheMu.Unlock()
	return lex
}

func init() {
	for _, p := range theme.All() {
		styles.Register(buildChromaStyle(p))
	}
}

func buildChromaStyle(p theme.Palette) *chroma.Style {
	return chroma.MustNewStyle(p.Name, chroma.StyleEntries{
		chroma.Text:                  p.Foreground,
		chroma.Punctuation:           p.StatusFG,
		chroma.Operator:              p.Keyword,
		chroma.OperatorWord:          "bold " + p.Keyword,
		chroma.Keyword:               "bold " + p.Keyword,
		chroma.KeywordConstant:       p.Number,
		chroma.KeywordDeclaration:    "bold " + p.Keyword,
		chroma.KeywordNamespace:      "bold " + p.Keyword,
		chroma.KeywordPseudo:         p.Keyword,
		chroma.KeywordReserved:       "bold " + p.Keyword,
		chroma.KeywordType:           p.Type,
		chroma.NameBuiltin:           p.Type,
		chroma.NameBuiltinPseudo:     "italic " + p.Number,
		chroma.NameClass:             p.Type,
		chroma.NameConstant:          p.Number,
		chroma.NameDecorator:         p.Function,
		chroma.NameEntity:            p.Accent,
		chroma.NameException:         p.Error,
		chroma.NameFunction:          p.Function,
		chroma.NameFunctionMagic:     p.Function,
		chroma.NameLabel:             p.Accent,
		chroma.NameNamespace:         p.Type,
		chroma.NameProperty:          p.Function,
		chroma.NameAttribute:         p.Type,
		chroma.NameTag:               "bold " + p.Keyword,
		chroma.NameVariable:          p.Foreground,
		chroma.NameVariableClass:     p.Type,
		chroma.NameVariableGlobal:    p.Number,
		chroma.NameVariableInstance:  p.Function,
		chroma.LiteralString:         p.String,
		chroma.LiteralStringDoc:      "italic " + p.Comment,
		chroma.LiteralStringEscape:   "bold " + p.Keyword,
		chroma.LiteralStringInterpol: "bold " + p.Keyword,
		chroma.LiteralStringRegex:    p.Type,
		chroma.LiteralStringSymbol:   p.Number,
		chroma.LiteralNumber:         p.Number,
		chroma.Comment:               "italic " + p.Comment,
		chroma.CommentHashbang:       "bold " + p.Comment,
		chroma.CommentPreproc:        "bold " + p.Comment,
		chroma.CommentSpecial:        "bold italic " + p.Comment,
		chroma.GenericDeleted:        p.Error,
		chroma.GenericInserted:       p.Comment,
		chroma.GenericHeading:        "bold " + p.Accent,
		chroma.GenericSubheading:     "bold " + p.Type,
		chroma.GenericEmph:           "italic " + p.Foreground,
		chroma.GenericStrong:         "bold " + p.Foreground,
		chroma.Error:                 p.Error,
	})
}

// isPascalCase reports whether s looks like a PascalCase type/component name
// (starts with an uppercase letter and contains at least one lowercase letter).
func isPascalCase(s string) bool {
	if len(s) < 2 {
		return false
	}
	r0, size := utf8.DecodeRuneInString(s)
	if !unicode.IsUpper(r0) {
		return false
	}
	for _, r := range s[size:] {
		if unicode.IsLower(r) {
			return true
		}
	}
	return false
}

// isAllCapsConst reports whether s looks like an ALL_CAPS constant (at least 2
// letters, all uppercase letters/digits/underscores).
func isAllCapsConst(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsUpper(r) {
			letters++
		} else if unicode.IsDigit(r) || r == '_' {
			continue
		} else {
			return false
		}
	}
	return letters >= 2
}

// enrichTokens promotes generic NameOther/Name tokens using 1-token context
// (function calls, member properties, PascalCase types, ALL_CAPS constants) so
// Chroma produces rich, IDE-grade highlighting for Go, TS/JS, Rust, etc.
func enrichTokens(toks []chroma.Token) {
	prevNonSpace := -1
	for i := range toks {
		tt := toks[i].Type
		val := toks[i].Value
		if strings.TrimSpace(val) == "" {
			continue
		}
		if tt == chroma.NameOther || tt == chroma.Name {
			// Find next non-whitespace token.
			nextNonSpace := -1
			for j := i + 1; j < len(toks); j++ {
				if strings.TrimSpace(toks[j].Value) != "" {
					nextNonSpace = j
					break
				}
			}
			prevDot := prevNonSpace >= 0 && toks[prevNonSpace].Value == "."
			nextParen := nextNonSpace >= 0 && strings.HasPrefix(toks[nextNonSpace].Value, "(")
			switch {
			case nextParen:
				toks[i].Type = chroma.NameFunction
			case prevDot:
				toks[i].Type = chroma.NameProperty
			case isPascalCase(val):
				toks[i].Type = chroma.NameClass
			case isAllCapsConst(val):
				toks[i].Type = chroma.NameConstant
			}
		}
		prevNonSpace = i
	}
}

// SetStyle selects the active Chroma style name (e.g. "mango-midnight-dusk"
// or "mango-sunlit-parchment"). Unknown names fall back to the default theme.
func SetStyle(name string) {
	p, _ := theme.ByName(name)
	styleMu.Lock()
	activeStyleName = p.Name
	activeCustom = nil
	activeCompiled = newCompiledStyle(styles.Get(p.Name))
	styleMu.Unlock()
}

// SetPalette compiles and activates a Chroma style directly from p (including
// any user customColors overrides).
func SetPalette(p theme.Palette) {
	st := buildChromaStyle(p)
	styleMu.Lock()
	activeStyleName = p.Name
	activeCustom = st
	activeCompiled = newCompiledStyle(st)
	styleMu.Unlock()
}

// StyleName returns the currently active Chroma style name.
func StyleName() string {
	styleMu.RLock()
	defer styleMu.RUnlock()
	return activeStyleName
}

func activeCompiledStyle() *compiledStyle {
	styleMu.RLock()
	cs := activeCompiled
	styleMu.RUnlock()
	if cs != nil {
		return cs
	}
	styleMu.Lock()
	defer styleMu.Unlock()
	if activeCompiled == nil {
		st := activeCustom
		if st == nil {
			st = styles.Get(activeStyleName)
		}
		activeCompiled = newCompiledStyle(st)
	}
	return activeCompiled
}

// Highlight tokenizes the whole text (so multi-line constructs work) and
// returns one span slice per line. It returns nil above MaxBytes.
func Highlight(filename, text string) [][]Span {
	if len(text) > MaxBytes {
		return nil
	}
	lexer := matchLexer(filename)
	cs := activeCompiledStyle()

	out := make([][]Span, strings.Count(text, "\n")+1)
	it, err := lexer.Tokenise(nil, text)
	if err != nil {
		return out
	}
	toks := it.Tokens()
	enrichTokens(toks)
	line, col := 0, 0
	openQuote := false // an unterminated string started on this line
	for _, tok := range toks {
		st := cs.get(tok.Type)
		base := kindOf(tok.Type)
		if tok.Type == chroma.Error && (tok.Value == "\"" || tok.Value == "'" || tok.Value == "`") {
			openQuote = true // the lexer gives a lone opening quote no string token
		}
		parts := strings.Split(tok.Value, "\n")
		for i, part := range parts {
			if i > 0 {
				line, col, openQuote = line+1, 0, false
				if line >= len(out) {
					return out // lexers may append a trailing newline
				}
			}
			kind := base
			if openQuote && kind == TokenOther { // per part: a newline inside a token ends the open string
				kind = TokenString
			}
			n := utf8.RuneCountInString(part)
			if n > 0 {
				out[line] = append(out[line], Span{Start: col, End: col + n, Style: st, Kind: kind})
				col += n
			}
		}
	}
	return out
}

// HighlightWindow tokenizes only the lines [viewStart-ctxLines, viewEnd+ctxLines)
// clamped to [0, lineCount). It returns startLine (the 0-based buffer line
// corresponding to spans[0]) and the per-line spans for that window.
func HighlightWindow(filename string, lineAt func(int) []rune, lineCount, viewStart, viewEnd, ctxLines int) (int, [][]Span) {
	if lineCount <= 0 || lineAt == nil {
		return 0, nil
	}
	lo := max(0, viewStart-ctxLines)
	hi := min(lineCount, max(viewEnd+ctxLines, lo+1))
	var sb strings.Builder
	sb.Grow((hi - lo) * 48)
	for i := lo; i < hi; i++ {
		if i > lo {
			sb.WriteByte('\n')
		}
		sb.WriteString(string(lineAt(i)))
	}
	return lo, Highlight(filename, sb.String())
}

func toLipgloss(e chroma.StyleEntry) lipgloss.Style {
	s := lipgloss.NewStyle()
	if e.Colour.IsSet() {
		s = s.Foreground(lipgloss.Color(e.Colour.String()))
	}
	if e.Bold == chroma.Yes {
		s = s.Bold(true)
	}
	if e.Italic == chroma.Yes {
		s = s.Italic(true)
	}
	return s
}
