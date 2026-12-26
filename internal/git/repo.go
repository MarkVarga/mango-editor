// Package git provides pure-Go, zero-dependency Git integration by shelling out
// asynchronously to the system git CLI with non-blocking lock and prompt guards.
package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultTimeout bounds individual git subprocess calls so a slow or hung
// repository never stalls the editor.
const DefaultTimeout = 5 * time.Second

// ErrNotRepo is returned when a directory is not inside a Git work tree.
var ErrNotRepo = errors.New("not a git repository")

// run executes git in dir with safe non-interactive, lock-free environment flags.
func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// DetectRoot returns the top-level Git work tree directory containing dir,
// or ErrNotRepo if dir is not inside a Git repository (or git is unavailable).
func DetectRoot(ctx context.Context, dir string) (string, error) {
	if dir == "" {
		return "", ErrNotRepo
	}
	out, err := run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", ErrNotRepo
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", ErrNotRepo
	}
	return filepath.Clean(root), nil
}

// RelPath converts an absolute or relative file path inside repoRoot into a
// slash-separated path relative to repoRoot (matching git porcelain output).
// It resolves symlinks (e.g. macOS /var -> /private/var, Windows 8.3 short paths)
// so paths from the OS and from `git rev-parse --show-toplevel` always match.
func RelPath(repoRoot, path string) (string, bool) {
	if repoRoot == "" || path == "" {
		return "", false
	}
	absRoot, err1 := canonicalPath(repoRoot)
	absPath, err2 := canonicalPath(path)
	if err1 != nil || err2 != nil {
		return "", false
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		if runtime.GOOS == "windows" {
			// Handle drive-letter or directory case mismatch on Windows.
			lRoot := strings.ToLower(absRoot)
			lPath := strings.ToLower(absPath)
			if strings.HasPrefix(lPath, lRoot+string(filepath.Separator)) {
				rel = absPath[len(absRoot)+1:]
				err = nil
			}
		}
		if err != nil {
			return "", false
		}
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

// canonicalPath returns an absolute path with symlinks (and Windows 8.3 short
// names) resolved, falling back to resolving the nearest existing ancestor.
// CanonicalPath returns an absolute path with symlinks resolved, falling back
// to filepath.Clean if resolution fails.
func CanonicalPath(p string) string {
	if p == "" {
		return ""
	}
	if c, err := canonicalPath(p); err == nil {
		return c
	}
	return filepath.Clean(p)
}

func canonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	// File may not exist yet (e.g. deleted file): resolve its parent directory.
	dir := filepath.Dir(abs)
	if dir != abs {
		if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolvedDir, filepath.Base(abs)), nil
		}
	}
	return filepath.Clean(abs), nil
}
