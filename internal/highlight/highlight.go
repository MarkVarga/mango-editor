// Package highlight turns source text into styled spans per line using Chroma.
package highlight

import (
	"strings"
	"sync"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"

	"mango-editor/internal/theme"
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

// MaxBytes is the largest text that gets highlighted.
const MaxBytes = 1 << 20

var (
	styleMu         sync.RWMutex
	activeStyleName = theme.MangoMidnightDusk.Name
)

func init() {
	for _, p := range theme.All() {
		styles.Register(buildChromaStyle(p))
	}
}

func buildChromaStyle(p theme.Palette) *chroma.Style {
	return chroma.MustNewStyle(p.Name, chroma.StyleEntries{
		chroma.Text:                p.Foreground,
		chroma.Punctuation:         p.Foreground,
		chroma.Operator:            p.Keyword,
		chroma.Keyword:             "bold " + p.Keyword,
		chroma.KeywordConstant:     p.Number,
		chroma.KeywordDeclaration:  "bold " + p.Keyword,
		chroma.KeywordNamespace:    "bold " + p.Keyword,
		chroma.KeywordType:         p.Type,
		chroma.NameBuiltin:         p.Type,
		chroma.NameClass:           p.Type,
		chroma.NameFunction:        p.Function,
		chroma.NameDecorator:       p.Function,
		chroma.NameAttribute:       p.Type,
		chroma.NameTag:             "bold " + p.Keyword,
		chroma.LiteralString:       p.String,
		chroma.LiteralNumber:       p.Number,
		chroma.Comment:             "italic " + p.Comment,
		chroma.GenericDeleted:      p.Error,
		chroma.GenericInserted:     p.Comment,
		chroma.GenericHeading:      "bold " + p.Accent,
		chroma.GenericSubheading:   "bold " + p.Type,
		chroma.Error:               p.Error,
	})
}

// SetStyle selects the active Chroma style name (e.g. "mango-midnight-dusk"
// or "mango-sunlit-parchment"). Unknown names fall back to the default theme.
func SetStyle(name string) {
	p, _ := theme.ByName(name)
	styleMu.Lock()
	activeStyleName = p.Name
	styleMu.Unlock()
}

// StyleName returns the currently active Chroma style name.
func StyleName() string {
	styleMu.RLock()
	defer styleMu.RUnlock()
	return activeStyleName
}

// Highlight tokenizes the whole text (so multi-line constructs work) and
// returns one span slice per line. It returns nil above MaxBytes.
func Highlight(filename, text string) [][]Span {
	if len(text) > MaxBytes {
		return nil
	}
	lexer := lexers.Match(filename)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)
	style := styles.Get(StyleName())

	out := make([][]Span, strings.Count(text, "\n")+1)
	it, err := lexer.Tokenise(nil, text)
	if err != nil {
		return out
	}
	line, col := 0, 0
	openQuote := false // an unterminated string started on this line
	for tok := it(); tok != chroma.EOF; tok = it() {
		st := toLipgloss(style.Get(tok.Type))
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
