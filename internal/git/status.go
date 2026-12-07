package git

import (
	"bytes"
	"context"
	"path"
	"strconv"
	"strings"
)

// FileState is a semantic summary of a file or directory's Git status,
// used for coloring file tree badges and directory indicators.
type FileState uint8

const (
	StateNone FileState = iota
	StateIgnored
	StateUntracked
	StateAdded
	StateRenamed
	StateDeleted
	StateModified
	StateConflict
)

// FileStatus holds the parsed porcelain v2 status for a single repo-relative path.
type FileStatus struct {
	Path     string // slash-separated path relative to repo root
	OrigPath string // original path for renames/copies
	Index    byte   // X: staged status ('.', 'M', 'A', 'D', 'R', 'C', 'U', '?', '!')
	Worktree byte   // Y: unstaged status ('.', 'M', 'A', 'D', 'R', 'C', 'U', '?', '!')
}

// Badge returns the short 1-character badge and semantic state for UI display.
func (f FileStatus) Badge() (string, FileState) {
	switch {
	case f.Index == 'U' || f.Worktree == 'U' || (f.Index == 'A' && f.Worktree == 'A') || (f.Index == 'D' && f.Worktree == 'D'):
		return "U", StateConflict
	case f.Index == '?' && f.Worktree == '?':
		return "?", StateUntracked
	case f.Index == '!' && f.Worktree == '!':
		return "!", StateIgnored
	case f.Worktree == 'M' || f.Index == 'M':
		return "M", StateModified
	case f.Worktree == 'D' || f.Index == 'D':
		return "D", StateDeleted
	case f.Index == 'R' || f.Worktree == 'R':
		return "R", StateRenamed
	case f.Index == 'A' || f.Worktree == 'A':
		return "A", StateAdded
	default:
		return "", StateNone
	}
}

// RepoStatus is a point-in-time snapshot of a repository's branch and file states.
type RepoStatus struct {
	Root     string
	Branch   string // branch name, short SHA when detached, or "(no commits)"
	OID      string // short commit hash when available
	Upstream string // upstream ref (e.g. "origin/main")
	Ahead    int
	Behind   int
	Detached bool

	Files    map[string]FileStatus // slash-separated rel path -> status
	DirState map[string]FileState  // slash-separated rel dir -> highest-priority child state
	Ignored  map[string]bool       // slash-separated rel file or dir path -> ignored
}

// Status queries git status --porcelain=v2 --branch --ignored=matching -z.
func Status(ctx context.Context, repoRoot string) (RepoStatus, error) {
	out, err := run(ctx, repoRoot, "status", "--porcelain=v2", "--branch", "--ignored=matching", "-z")
	if err != nil {
		return RepoStatus{}, err
	}
	st := ParsePorcelainV2Z(out)
	st.Root = repoRoot
	return st, nil
}

// ParsePorcelainV2Z parses the NUL-delimited output of
// `git status --porcelain=v2 --branch --ignored=matching -z`.
func ParsePorcelainV2Z(raw []byte) RepoStatus {
	st := RepoStatus{
		Files:    make(map[string]FileStatus),
		DirState: make(map[string]FileState),
		Ignored:  make(map[string]bool),
	}
	tokens := bytes.Split(raw, []byte{0})
	for i := 0; i < len(tokens); i++ {
		tok := string(tokens[i])
		if tok == "" {
			continue
		}
		switch {
		case strings.HasPrefix(tok, "# branch.oid "):
			oid := strings.TrimPrefix(tok, "# branch.oid ")
			if oid != "(initial)" {
				if len(oid) > 7 {
					oid = oid[:7]
				}
				st.OID = oid
			}
		case strings.HasPrefix(tok, "# branch.head "):
			head := strings.TrimPrefix(tok, "# branch.head ")
			if head == "(detached)" {
				st.Detached = true
			} else {
				st.Branch = head
			}
		case strings.HasPrefix(tok, "# branch.upstream "):
			st.Upstream = strings.TrimPrefix(tok, "# branch.upstream ")
		case strings.HasPrefix(tok, "# branch.ab "):
			parts := strings.Fields(strings.TrimPrefix(tok, "# branch.ab "))
			if len(parts) == 2 {
				if a, err := strconv.Atoi(strings.TrimPrefix(parts[0], "+")); err == nil {
					st.Ahead = a
				}
				if b, err := strconv.Atoi(strings.TrimPrefix(parts[1], "-")); err == nil {
					st.Behind = b
				}
			}
		case strings.HasPrefix(tok, "1 ") && len(tok) > 4:
			// 1 XY sub mH mI mW hH hI path
			fields := strings.SplitN(tok, " ", 9)
			if len(fields) == 9 && len(fields[1]) == 2 {
				p := strings.TrimSuffix(fields[8], "/")
				fs := FileStatus{Path: p, Index: fields[1][0], Worktree: fields[1][1]}
				st.Files[p] = fs
				markParentDirs(st.DirState, p, fs)
			}
		case strings.HasPrefix(tok, "2 ") && len(tok) > 4:
			// 2 XY sub mH mI mW hH hI Xscore path\0origPath
			fields := strings.SplitN(tok, " ", 10)
			if len(fields) == 10 && len(fields[1]) == 2 {
				p := strings.TrimSuffix(fields[9], "/")
				orig := ""
				if i+1 < len(tokens) {
					i++
					orig = string(tokens[i])
				}
				fs := FileStatus{Path: p, OrigPath: orig, Index: fields[1][0], Worktree: fields[1][1]}
				st.Files[p] = fs
				markParentDirs(st.DirState, p, fs)
			}
		case strings.HasPrefix(tok, "u ") && len(tok) > 4:
			// u XY sub m1 m2 m3 mW h1 h2 h3 path
			fields := strings.SplitN(tok, " ", 11)
			if len(fields) == 11 && len(fields[1]) == 2 {
				p := strings.TrimSuffix(fields[10], "/")
				fs := FileStatus{Path: p, Index: 'U', Worktree: 'U'}
				st.Files[p] = fs
				markParentDirs(st.DirState, p, fs)
			}
		case strings.HasPrefix(tok, "? "):
			p := strings.TrimSuffix(strings.TrimPrefix(tok, "? "), "/")
			fs := FileStatus{Path: p, Index: '?', Worktree: '?'}
			st.Files[p] = fs
			markParentDirs(st.DirState, p, fs)
		case strings.HasPrefix(tok, "! "):
			p := strings.TrimSuffix(strings.TrimPrefix(tok, "! "), "/")
			st.Ignored[p] = true
		}
	}
	if st.Detached {
		if st.OID != "" {
			st.Branch = st.OID
		} else {
			st.Branch = "HEAD"
		}
	}
	if st.Branch == "" && st.OID == "" {
		st.Branch = "HEAD"
	}
	return st
}

func markParentDirs(dirState map[string]FileState, relPath string, fs FileStatus) {
	_, state := fs.Badge()
	if state == StateNone || state == StateIgnored {
		return
	}
	dir := path.Dir(relPath)
	for dir != "." && dir != "/" && dir != "" {
		if state > dirState[dir] {
			dirState[dir] = state
		}
		dir = path.Dir(dir)
	}
}

// IsIgnored reports whether relPath (or any of its parent directories) is gitignored.
func (s RepoStatus) IsIgnored(relPath string) bool {
	if len(s.Ignored) == 0 || relPath == "" {
		return false
	}
	if s.Ignored[relPath] {
		return true
	}
	dir := path.Dir(relPath)
	for dir != "." && dir != "/" && dir != "" {
		if s.Ignored[dir] {
			return true
		}
		dir = path.Dir(dir)
	}
	return false
}
