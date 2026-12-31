// Package buffer holds the text of one open file as lines of runes.
package buffer

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// DiskStatus describes how the file on disk compares to the version last
// loaded or saved by a Buffer.
type DiskStatus int

const (
	DiskUnchanged DiskStatus = iota
	DiskModified
	DiskDeleted
)

// ErrBinary is returned by Load for files that look binary.
var ErrBinary = errors.New("binary file")

// ErrNotUTF8 is returned by Load for text that is not valid UTF-8. Opening it
// would turn every invalid byte into U+FFFD on save.
var ErrNotUTF8 = errors.New("not UTF-8 (other encodings are not supported yet)")

const (
	binarySniffBytes = 8 << 10
	maxChangeLog     = 256
)

// Pos is a 0-based position; Col counts runes.
type Pos struct{ Line, Col int }

// Change records a single incremental edit (pre-edit UTF-16 range replaced by
// Text) that advanced the buffer to Version.
type Change struct {
	Version    int
	StartLine  int
	StartUTF16 int
	EndLine    int
	EndUTF16   int
	Text       string
}

// Buffer is an editable text document.
type Buffer struct {
	Path    string
	Dirty   bool
	Version int // incremented on every edit

	lines [][]rune
	crlf  bool
	hist  history

	pendingChanges []Change // raw ops accumulated before next Version bump
	changes        []Change // recent committed changes ordered by Version
	changesBaseVer int      // oldest Version from which incremental replay is valid

	hasDiskState bool
	diskModTime  time.Time
	diskSize     int64
	diskHash     [32]byte
}

func utf16Len(rs []rune) int {
	n := 0
	for _, r := range rs {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// ChangesSince returns the sequential incremental edits needed to transition
// from fromVersion to b.Version, or ok=false if incremental history is no
// longer available (caller should fall back to sending full buffer text).
func (b *Buffer) ChangesSince(fromVersion int) ([]Change, bool) {
	if fromVersion == b.Version {
		return nil, true
	}
	if fromVersion < b.changesBaseVer || fromVersion > b.Version {
		return nil, false
	}
	i := 0
	for i < len(b.changes) && b.changes[i].Version <= fromVersion {
		i++
	}
	if i >= len(b.changes) {
		return nil, false
	}
	return b.changes[i:], true
}

// New returns an empty buffer with one empty line.
func New(path string) *Buffer {
	return &Buffer{Path: path, lines: [][]rune{{}}}
}

// Load reads path. Line endings are remembered so Save writes them back.
func Load(path string) (*Buffer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := validateText(data); err != nil {
		return nil, err
	}
	b := &Buffer{Path: path}
	b.setLinesFromBytes(data)
	b.recordDiskState(data)
	return b, nil
}

func validateText(data []byte) error {
	sniff := data
	if len(sniff) > binarySniffBytes {
		sniff = sniff[:binarySniffBytes]
	}
	if bytes.IndexByte(sniff, 0) >= 0 {
		return ErrBinary
	}
	if !utf8.Valid(data) {
		return ErrNotUTF8
	}
	return nil
}

func (b *Buffer) setLinesFromBytes(data []byte) {
	b.crlf = bytes.Contains(data, []byte("\r\n"))
	b.lines = nil
	for _, l := range strings.Split(string(data), "\n") {
		b.lines = append(b.lines, []rune(strings.TrimSuffix(l, "\r")))
	}
}

func (b *Buffer) recordDiskState(data []byte) {
	b.diskHash = sha256.Sum256(data)
	b.hasDiskState = true
	if info, err := os.Stat(b.Path); err == nil {
		b.diskModTime = info.ModTime()
		b.diskSize = info.Size()
	} else {
		b.diskModTime = time.Time{}
		b.diskSize = int64(len(data))
	}
}

// CheckDisk reports whether b.Path was modified or deleted on disk since the
// last Load, Save, or Reload.
func (b *Buffer) CheckDisk() (DiskStatus, error) {
	if !b.hasDiskState || b.Path == "" {
		return DiskUnchanged, nil
	}
	info, err := os.Stat(b.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return DiskDeleted, nil
		}
		return DiskUnchanged, err
	}
	if !b.diskModTime.IsZero() && info.ModTime().Equal(b.diskModTime) && info.Size() == b.diskSize {
		return DiskUnchanged, nil
	}
	data, err := os.ReadFile(b.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return DiskDeleted, nil
		}
		return DiskUnchanged, err
	}
	if sha256.Sum256(data) == b.diskHash {
		// Content is identical (e.g. touch or git checkout of same bytes); refresh stat cache.
		b.diskModTime = info.ModTime()
		b.diskSize = info.Size()
		return DiskUnchanged, nil
	}
	return DiskModified, nil
}

// Reload re-reads b.Path from disk, replacing buffer contents and clearing
// undo history and the dirty flag. Version is incremented so callers (LSP,
// syntax highlighter) know the document changed.
func (b *Buffer) Reload() error {
	data, err := os.ReadFile(b.Path)
	if err != nil {
		return err
	}
	if err := validateText(data); err != nil {
		return err
	}
	b.setLinesFromBytes(data)
	b.hist = history{}
	b.Dirty = false
	b.Version++
	b.pendingChanges = nil
	b.changes = nil
	b.changesBaseVer = b.Version
	b.recordDiskState(data)
	return nil
}

// ReloadUndoable re-reads b.Path from disk and applies any text change as a
// single undoable edit so Ctrl+Z can recover prior buffer contents (including
// unsaved edits). The reloaded buffer is marked clean against the new disk
// state.
func (b *Buffer) ReloadUndoable(cur Pos) (changed bool, err error) {
	data, err := os.ReadFile(b.Path)
	if err != nil {
		return false, err
	}
	if err := validateText(data); err != nil {
		return false, err
	}
	newCRLF := bytes.Contains(data, []byte("\r\n"))
	rawLines := strings.Split(string(data), "\n")
	for i, l := range rawLines {
		rawLines[i] = strings.TrimSuffix(l, "\r")
	}
	newText := strings.Join(rawLines, "\n")
	oldText := b.Text()
	if oldText == newText {
		b.crlf = newCRLF
		b.recordDiskState(data)
		b.markSaved()
		return false, nil
	}
	beforeCur := b.Clamp(cur)
	endPos := Pos{Line: len(b.lines) - 1, Col: len(b.lines[len(b.lines)-1])}
	b.hist.broken = true
	b.rawDelete(Pos{0, 0}, endPos)
	b.rawInsert(Pos{0, 0}, newText)
	afterCur := b.Clamp(beforeCur)
	b.crlf = newCRLF
	b.record(kindAtomic, op{
		at:     Pos{0, 0},
		del:    oldText,
		ins:    newText,
		before: beforeCur,
		after:  afterCur,
	})
	b.recordDiskState(data)
	b.markSaved()
	return true, nil
}

// SetCRLF overrides the line ending mode used by Save (true = CRLF, false = LF).
func (b *Buffer) SetCRLF(crlf bool) { b.crlf = crlf }

// IsCRLF reports whether Save writes CRLF line endings.
func (b *Buffer) IsCRLF() bool { return b.crlf }

// TrimTrailingWhitespace strips trailing spaces and tabs from every line as
// one atomic undo step and reports whether anything changed.
func (b *Buffer) TrimTrailingWhitespace() bool {
	changed := false
	b.Atomic(func() {
		for l := 0; l < len(b.lines); l++ {
			line := b.lines[l]
			end := len(line)
			for end > 0 && (line[end-1] == ' ' || line[end-1] == '\t') {
				end--
			}
			if end < len(line) {
				b.DeleteRange(Pos{Line: l, Col: end}, Pos{Line: l, Col: len(line)})
				changed = true
			}
		}
	})
	return changed
}

// EnsureFinalNewline appends a trailing newline when the buffer is non-empty
// and does not already end with one.
func (b *Buffer) EnsureFinalNewline() bool {
	if len(b.lines) == 0 {
		return false
	}
	last := len(b.lines) - 1
	if last == 0 && len(b.lines[0]) == 0 {
		return false
	}
	if len(b.lines[last]) == 0 {
		return false
	}
	b.Atomic(func() {
		b.InsertNewline(Pos{Line: last, Col: len(b.lines[last])})
	})
	return true
}

// resolveSavePath returns the path Save should write to. When path is a
// symbolic link, it resolves to the link's destination so atomic rename
// updates the target instead of replacing the symlink with a regular file.
func resolveSavePath(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return path, nil
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	// Dangling symlink: walk the link chain so saving recreates the target
	// rather than overwriting the symlink itself.
	cur := path
	const maxSymlinkHops = 40
	for range maxSymlinkHops {
		fi, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return cur, nil
			}
			return "", err
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			return cur, nil
		}
		dest, err := os.Readlink(cur)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(cur), dest)
		}
		cur = dest
	}
	return "", errors.New("too many levels of symbolic links")
}

// Save atomically writes the buffer to Path with its original line endings
// (temp file in the same directory + sync + rename) so crashes never leave a
// truncated file. When Path is a symbolic link, the write targets the resolved
// destination so the symlink itself is preserved.
func (b *Buffer) Save() error {
	sep := "\n"
	if b.crlf {
		sep = "\r\n"
	}
	parts := make([]string, len(b.lines))
	for i, l := range b.lines {
		parts[i] = string(l)
	}
	data := []byte(strings.Join(parts, sep))

	targetPath, err := resolveSavePath(b.Path)
	if err != nil {
		return err
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(targetPath); err == nil {
		mode = info.Mode().Perm()
	}

	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".mango-save-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, mode)
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false

	b.recordDiskState(data)
	b.markSaved()
	return nil
}

// Text returns the content joined with "\n".
func (b *Buffer) Text() string {
	parts := make([]string, len(b.lines))
	for i, l := range b.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// LineCount returns the number of lines (at least 1).
func (b *Buffer) LineCount() int { return len(b.lines) }

// Line returns line i; callers must not modify it.
func (b *Buffer) Line(i int) []rune { return b.lines[i] }

// Clamp moves p to the nearest valid position.
func (b *Buffer) Clamp(p Pos) Pos {
	p.Line = max(0, min(p.Line, len(b.lines)-1))
	p.Col = max(0, min(p.Col, len(b.lines[p.Line])))
	return p
}

// Insert puts r at p and returns the position after it.
func (b *Buffer) Insert(p Pos, r rune) Pos {
	p = b.Clamp(p)
	end := b.rawInsert(p, string(r))
	b.record(kindType, op{at: p, ins: string(r), before: p, after: end})
	return end
}

// InsertNewline splits the line at p and returns the start of the new line.
func (b *Buffer) InsertNewline(p Pos) Pos {
	p = b.Clamp(p)
	end := b.rawInsert(p, "\n")
	b.record(kindNewline, op{at: p, ins: "\n", before: p, after: end})
	return end
}

// Backspace deletes the rune before p (joining lines at column 0).
func (b *Buffer) Backspace(p Pos) Pos {
	p = b.Clamp(p)
	var start Pos
	switch {
	case p.Col > 0:
		start = Pos{p.Line, p.Col - 1}
	case p.Line > 0:
		start = Pos{p.Line - 1, len(b.lines[p.Line-1])}
	default:
		return p
	}
	del := b.rawDelete(start, p)
	b.record(kindBackspace, op{at: start, del: del, before: p, after: start})
	return start
}

// DeleteForward deletes the rune at p (joining the next line at end of line).
func (b *Buffer) DeleteForward(p Pos) {
	p = b.Clamp(p)
	var end Pos
	switch {
	case p.Col < len(b.lines[p.Line]):
		end = Pos{p.Line, p.Col + 1}
	case p.Line+1 < len(b.lines):
		end = Pos{p.Line + 1, 0}
	default:
		return
	}
	del := b.rawDelete(p, end)
	b.record(kindDelete, op{at: p, del: del, before: p, after: p})
}

// rawInsert inserts s (which may contain "\n") at p without recording
// history, and returns the position after it.
func (b *Buffer) rawInsert(p Pos, s string) Pos {
	col16 := utf16Len(b.lines[p.Line][:p.Col])
	b.pendingChanges = append(b.pendingChanges, Change{
		StartLine:  p.Line,
		StartUTF16: col16,
		EndLine:    p.Line,
		EndUTF16:   col16,
		Text:       s,
	})
	parts := strings.Split(s, "\n")
	l := b.lines[p.Line]
	head := append([]rune(nil), l[:p.Col]...)
	tail := append([]rune(nil), l[p.Col:]...)
	if len(parts) == 1 {
		b.lines[p.Line] = append(append(head, []rune(s)...), tail...)
		return Pos{p.Line, p.Col + len([]rune(s))}
	}
	newLines := make([][]rune, 0, len(parts))
	newLines = append(newLines, append(head, []rune(parts[0])...))
	for _, mid := range parts[1 : len(parts)-1] {
		newLines = append(newLines, []rune(mid))
	}
	last := []rune(parts[len(parts)-1])
	newLines = append(newLines, append(append([]rune(nil), last...), tail...))
	rest := append([][]rune(nil), b.lines[p.Line+1:]...)
	b.lines = append(append(b.lines[:p.Line], newLines...), rest...)
	return Pos{p.Line + len(parts) - 1, len(last)}
}

// rawDelete removes [a, e) without recording history and returns the
// removed text ("\n" between lines).
func (b *Buffer) rawDelete(a, e Pos) string {
	start16 := utf16Len(b.lines[a.Line][:a.Col])
	end16 := utf16Len(b.lines[e.Line][:e.Col])
	b.pendingChanges = append(b.pendingChanges, Change{
		StartLine:  a.Line,
		StartUTF16: start16,
		EndLine:    e.Line,
		EndUTF16:   end16,
		Text:       "",
	})
	var removed []string
	if a.Line == e.Line {
		removed = append(removed, string(b.lines[a.Line][a.Col:e.Col]))
	} else {
		removed = append(removed, string(b.lines[a.Line][a.Col:]))
		for i := a.Line + 1; i < e.Line; i++ {
			removed = append(removed, string(b.lines[i]))
		}
		removed = append(removed, string(b.lines[e.Line][:e.Col]))
	}
	joined := append(append([]rune(nil), b.lines[a.Line][:a.Col]...), b.lines[e.Line][e.Col:]...)
	b.lines = append(append(b.lines[:a.Line], joined), b.lines[e.Line+1:]...)
	return strings.Join(removed, "\n")
}

type runeClass int

const (
	classSpace runeClass = iota
	classWord
	classPunct
)

func classOf(r rune) runeClass {
	switch {
	case unicode.IsSpace(r):
		return classSpace
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return classWord
	default:
		return classPunct
	}
}

// WordRight returns the end of the next word (Ctrl+Right): spaces are
// skipped, then one run of word or punctuation characters. At the end of a
// line it moves to the start of the next line.
func (b *Buffer) WordRight(p Pos) Pos {
	p = b.Clamp(p)
	l := b.lines[p.Line]
	if p.Col == len(l) {
		if p.Line+1 < len(b.lines) {
			return Pos{p.Line + 1, 0}
		}
		return p
	}
	c := p.Col
	for c < len(l) && classOf(l[c]) == classSpace {
		c++
	}
	if c < len(l) {
		cls := classOf(l[c])
		for c < len(l) && classOf(l[c]) == cls {
			c++
		}
	}
	return Pos{p.Line, c}
}

// WordLeft returns the start of the previous word (Ctrl+Left). At the start
// of a line it moves to the end of the previous line.
func (b *Buffer) WordLeft(p Pos) Pos {
	p = b.Clamp(p)
	if p.Col == 0 {
		if p.Line > 0 {
			return Pos{p.Line - 1, len(b.lines[p.Line-1])}
		}
		return p
	}
	l := b.lines[p.Line]
	c := p.Col
	for c > 0 && classOf(l[c-1]) == classSpace {
		c--
	}
	if c > 0 {
		cls := classOf(l[c-1])
		for c > 0 && classOf(l[c-1]) == cls {
			c--
		}
	}
	return Pos{p.Line, c}
}

// Less reports whether a comes before b.
func Less(a, b Pos) bool { return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col }

// Ordered returns a and b with the earlier one first.
func Ordered(a, b Pos) (Pos, Pos) {
	if Less(b, a) {
		return b, a
	}
	return a, b
}

// TextRange returns the text between a and b (either order), lines joined by "\n".
func (b *Buffer) TextRange(a, e Pos) string {
	a, e = Ordered(b.Clamp(a), b.Clamp(e))
	if a.Line == e.Line {
		return string(b.lines[a.Line][a.Col:e.Col])
	}
	parts := []string{string(b.lines[a.Line][a.Col:])}
	for i := a.Line + 1; i < e.Line; i++ {
		parts = append(parts, string(b.lines[i]))
	}
	parts = append(parts, string(b.lines[e.Line][:e.Col]))
	return strings.Join(parts, "\n")
}

// DeleteRange deletes the text between a and b (either order) as one
// recorded edit and returns the start, where the cursor belongs.
func (b *Buffer) DeleteRange(a, e Pos) Pos {
	a, e = Ordered(b.Clamp(a), b.Clamp(e))
	if a == e {
		return a
	}
	del := b.rawDelete(a, e)
	b.record(kindDelete, op{at: a, del: del, before: e, after: a})
	return a
}
