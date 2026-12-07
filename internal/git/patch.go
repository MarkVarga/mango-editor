package git

import (
	"context"
	"strconv"
	"strings"
)

// Hunk is one contiguous diff hunk within a FileDiff.
type Hunk struct {
	Header   string   // e.g. "@@ -10,6 +10,8 @@ func main()"
	OldStart int      // 1-based start line in old file
	NewStart int      // 1-based start line in new file
	Lines    []string // diff body lines (' ', '+', '-', '\')
}

// FileDiff holds the parsed unified diff for one file.
type FileDiff struct {
	Path   string
	Header []string // "diff --git ...", "index ...", "--- ...", "+++ ..."
	Hunks  []Hunk
	Binary bool
}

// HunkPatch reconstructs a valid standalone unified diff patch for hunkIdx,
// suitable for piping to `git apply [--cached] [--reverse] -`.
func (fd FileDiff) HunkPatch(hunkIdx int) string {
	if hunkIdx < 0 || hunkIdx >= len(fd.Hunks) || len(fd.Header) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, h := range fd.Header {
		sb.WriteString(h)
		sb.WriteByte('\n')
	}
	hk := fd.Hunks[hunkIdx]
	sb.WriteString(hk.Header)
	sb.WriteByte('\n')
	for _, l := range hk.Lines {
		sb.WriteString(l)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// ParseUnifiedDiff parses `git diff --no-color` output into structured FileDiffs.
func ParseUnifiedDiff(raw string) []FileDiff {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	var out []FileDiff
	var cur *FileDiff
	var curHunk *Hunk

	flushHunk := func() {
		if cur != nil && curHunk != nil {
			cur.Hunks = append(cur.Hunks, *curHunk)
			curHunk = nil
		}
	}
	flushFile := func() {
		flushHunk()
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}

	for i, line := range lines {
		// Drop trailing empty element from final newline.
		if i == len(lines)-1 && line == "" {
			continue
		}
		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			cur = &FileDiff{Header: []string{line}}
			if p := parseDiffGitPath(line); p != "" {
				cur.Path = p
			}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			flushHunk()
			oldStart, newStart := parseHunkStarts(line)
			curHunk = &Hunk{
				Header:   line,
				OldStart: oldStart,
				NewStart: newStart,
			}
			continue
		}
		if curHunk == nil {
			if strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch" {
				cur.Binary = true
			}
			if strings.HasPrefix(line, "+++ b/") {
				cur.Path = strings.TrimPrefix(line, "+++ b/")
			}
			cur.Header = append(cur.Header, line)
		} else {
			curHunk.Lines = append(curHunk.Lines, line)
		}
	}
	flushFile()
	return out
}

func parseDiffGitPath(line string) string {
	// Format: diff --git a/<old> b/<new>
	idx := strings.LastIndex(line, " b/")
	if idx < 0 {
		return ""
	}
	return line[idx+3:]
}

func parseHunkStarts(header string) (oldStart, newStart int) {
	// Format: @@ -oldStart[,oldCount] +newStart[,newCount] @@ ...
	fields := strings.Fields(header)
	if len(fields) < 3 {
		return 1, 1
	}
	oldStart = parseRangeStart(strings.TrimPrefix(fields[1], "-"))
	newStart = parseRangeStart(strings.TrimPrefix(fields[2], "+"))
	return oldStart, newStart
}

func parseRangeStart(s string) int {
	if comma := strings.IndexByte(s, ','); comma >= 0 {
		s = s[:comma]
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 1
	}
	return n
}

// DiffFile returns the parsed unified diff for a single repo-relative file.
func DiffFile(ctx context.Context, repoRoot, relPath string, staged bool) (FileDiff, error) {
	args := []string{"diff", "--no-color", "-U3"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", relPath)
	out, err := run(ctx, repoRoot, args...)
	if err != nil {
		return FileDiff{}, err
	}
	diffs := ParseUnifiedDiff(string(out))
	if len(diffs) == 0 {
		return FileDiff{Path: relPath}, nil
	}
	if diffs[0].Path == "" {
		diffs[0].Path = relPath
	}
	return diffs[0], nil
}

// CommitDiff returns the human-readable stat + patch for a commit hash.
func CommitDiff(ctx context.Context, repoRoot, hash string) (string, error) {
	out, err := run(ctx, repoRoot, "show", "--stat", "--patch", "--no-color", hash)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
