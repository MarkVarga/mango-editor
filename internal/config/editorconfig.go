package config

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// EditorConfigProps holds the resolved .editorconfig properties for a file.
// Zero/nil fields mean "unset" (fall back to Mango config / auto-detection).
type EditorConfigProps struct {
	IndentStyle            string // "tab" or "space"
	IndentSize             int    // >0 when explicitly set
	IndentSizeTab          bool   // true when indent_size = tab
	TabWidth               int    // >0 when explicitly set
	EndOfLine              string // "lf" or "crlf"
	TrimTrailingWhitespace *bool
	InsertFinalNewline     *bool
}

type ecFile struct {
	dir  string
	path string
	data string
}

// ResolveEditorConfig walks upward from filePath's directory reading
// .editorconfig files until root = true (or filesystem root) and returns the
// merged properties matching filePath.
func ResolveEditorConfig(filePath string) EditorConfigProps {
	var out EditorConfigProps
	if strings.TrimSpace(filePath) == "" {
		return out
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return out
	}

	var chain []ecFile
	dir := filepath.Dir(abs)
	for {
		ecPath := filepath.Join(dir, ".editorconfig")
		if b, err := os.ReadFile(ecPath); err == nil {
			text := string(b)
			chain = append(chain, ecFile{dir: dir, path: ecPath, data: text})
			if isEditorConfigRoot(text) {
				break
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	// Apply outermost -> innermost so closer .editorconfig files win.
	for i := len(chain) - 1; i >= 0; i-- {
		applyEditorConfigFile(&out, chain[i].dir, chain[i].data, abs)
	}
	if out.IndentSizeTab && out.TabWidth > 0 {
		out.IndentSize = out.TabWidth
	}
	return out
}

func isEditorConfigRoot(data string) bool {
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			return false // reached first section before seeing root = true
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(k), "root") && strings.EqualFold(strings.TrimSpace(v), "true") {
			return true
		}
	}
	return false
}

func applyEditorConfigFile(props *EditorConfigProps, ecDir, data, targetAbs string) {
	rel, err := filepath.Rel(ecDir, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return
	}
	relSlash := filepath.ToSlash(rel)
	baseName := filepath.Base(targetAbs)

	sc := bufio.NewScanner(strings.NewReader(data))
	active := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			pat := line[1 : len(line)-1]
			active = matchEditorConfigGlob(pat, relSlash, baseName)
			continue
		}
		if !active {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.ToLower(strings.TrimSpace(v))
		if val == "unset" {
			unsetEditorConfigProp(props, key)
			continue
		}
		switch key {
		case "indent_style":
			if val == "tab" || val == "space" {
				props.IndentStyle = val
			}
		case "indent_size":
			if val == "tab" {
				props.IndentSizeTab = true
				if props.TabWidth > 0 {
					props.IndentSize = props.TabWidth
				}
			} else if n, err := strconv.Atoi(val); err == nil && n >= 1 && n <= 16 {
				props.IndentSize = n
				props.IndentSizeTab = false
			}
		case "tab_width":
			if n, err := strconv.Atoi(val); err == nil && n >= 1 && n <= 16 {
				props.TabWidth = n
				if props.IndentSizeTab {
					props.IndentSize = n
				}
			}
		case "end_of_line":
			if val == "lf" || val == "crlf" {
				props.EndOfLine = val
			}
		case "trim_trailing_whitespace":
			if b, ok := parseECBool(val); ok {
				props.TrimTrailingWhitespace = &b
			}
		case "insert_final_newline":
			if b, ok := parseECBool(val); ok {
				props.InsertFinalNewline = &b
			}
		}
	}
}

func unsetEditorConfigProp(props *EditorConfigProps, key string) {
	switch key {
	case "indent_style":
		props.IndentStyle = ""
	case "indent_size":
		props.IndentSize = 0
		props.IndentSizeTab = false
	case "tab_width":
		props.TabWidth = 0
	case "end_of_line":
		props.EndOfLine = ""
	case "trim_trailing_whitespace":
		props.TrimTrailingWhitespace = nil
	case "insert_final_newline":
		props.InsertFinalNewline = nil
	}
}

func parseECBool(v string) (bool, bool) {
	switch v {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

// matchEditorConfigGlob matches an EditorConfig section pattern against a
// forward-slash relative path and its basename.
func matchEditorConfigGlob(pattern, relSlash, baseName string) bool {
	if pattern == "" {
		return false
	}
	target := baseName
	if strings.Contains(pattern, "/") {
		pattern = strings.TrimPrefix(pattern, "/")
		target = relSlash
	}
	reStr := "^" + ecGlobToRegex(pattern) + "$"
	re, err := regexp.Compile(reStr)
	if err != nil {
		return false
	}
	return re.MatchString(target)
}

func ecGlobToRegex(pat string) string {
	var sb strings.Builder
	n := len(pat)
	for i := 0; i < n; i++ {
		ch := pat[i]
		switch ch {
		case '\\':
			if i+1 < n {
				i++
				sb.WriteString(regexp.QuoteMeta(string(pat[i])))
			}
		case '*':
			if i+1 < n && pat[i+1] == '*' {
				i++
				if i+1 < n && pat[i+1] == '/' {
					i++
					sb.WriteString("(?:.*/)?")
				} else {
					sb.WriteString(".*")
				}
			} else {
				sb.WriteString("[^/]*")
			}
		case '?':
			sb.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(pat[i+1:], ']')
			if end < 0 {
				sb.WriteString(`\[`)
				continue
			}
			cls := pat[i+1 : i+1+end]
			i += end + 1
			if strings.HasPrefix(cls, "!") {
				cls = "^" + cls[1:]
			}
			sb.WriteByte('[')
			sb.WriteString(cls)
			sb.WriteByte(']')
		case '{':
			end := findMatchingBrace(pat, i)
			if end < 0 {
				sb.WriteString(`\{`)
				continue
			}
			inner := pat[i+1 : end]
			i = end
			if lo, hi, ok := parseIntRange(inner); ok {
				var alts []string
				step := 1
				if lo > hi {
					step = -1
				}
				for v := lo; ; v += step {
					alts = append(alts, strconv.Itoa(v))
					if v == hi || len(alts) > 256 {
						break
					}
				}
				sb.WriteString("(?:" + strings.Join(alts, "|") + ")")
			} else if strings.Contains(inner, ",") {
				parts := splitTopLevelCommas(inner)
				alts := make([]string, len(parts))
				for idx, p := range parts {
					alts[idx] = ecGlobToRegex(p)
				}
				sb.WriteString("(?:" + strings.Join(alts, "|") + ")")
			} else {
				sb.WriteString(`\{` + ecGlobToRegex(inner) + `\}`)
			}
		default:
			sb.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	return sb.String()
}

func findMatchingBrace(s string, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitTopLevelCommas(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func parseIntRange(s string) (int, int, bool) {
	a, b, ok := strings.Cut(s, "..")
	if !ok {
		return 0, 0, false
	}
	lo, err1 := strconv.Atoi(a)
	hi, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return lo, hi, true
}
