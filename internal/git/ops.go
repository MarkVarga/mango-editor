package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const networkTimeout = 30 * time.Second

// CommitInfo is one summary entry in Recent Commits.
type CommitInfo struct {
	Hash    string
	Subject string
	RelDate string
	Author  string
}

// BranchInfo is one local branch entry in the Branch Picker.
type BranchInfo struct {
	Name     string
	Upstream string
	Current  bool
}

// runMut executes a mutating or network git command with optional stdin,
// returning combined output and a clean error message on failure.
func runMut(ctx context.Context, dir string, timeout time.Duration, stdin string, args ...string) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	if err != nil {
		if text != "" {
			return text, errors.New(firstLine(text))
		}
		return "", err
	}
	return text, nil
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return strings.TrimSpace(s)
}

// StageFile stages a single file (tracked or untracked).
func StageFile(ctx context.Context, repoRoot, relPath string) error {
	_, err := runMut(ctx, repoRoot, DefaultTimeout, "", "add", "--", relPath)
	return err
}

// UnstageFile unstages a single file (handles both normal and unborn HEAD repos).
func UnstageFile(ctx context.Context, repoRoot, relPath string) error {
	if _, err := runMut(ctx, repoRoot, DefaultTimeout, "", "reset", "-q", "HEAD", "--", relPath); err == nil {
		return nil
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, "", "rm", "--cached", "-q", "--", relPath)
	return err
}

// StageAll stages all working-tree changes and untracked files.
func StageAll(ctx context.Context, repoRoot string) error {
	_, err := runMut(ctx, repoRoot, DefaultTimeout, "", "add", "-A")
	return err
}

// UnstageAll unstages all staged changes.
func UnstageAll(ctx context.Context, repoRoot string) error {
	_, err := runMut(ctx, repoRoot, DefaultTimeout, "", "reset", "-q", "HEAD")
	return err
}

// StageHunk stages a single hunk from an unstaged FileDiff via `git apply --cached`.
func StageHunk(ctx context.Context, repoRoot string, fd FileDiff, hunkIdx int) error {
	patch := fd.HunkPatch(hunkIdx)
	if patch == "" {
		return errors.New("empty hunk patch")
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, patch, "apply", "--cached", "-")
	return err
}

// UnstageHunk unstages a single hunk from a staged FileDiff via `git apply --cached --reverse`.
func UnstageHunk(ctx context.Context, repoRoot string, fd FileDiff, hunkIdx int) error {
	patch := fd.HunkPatch(hunkIdx)
	if patch == "" {
		return errors.New("empty hunk patch")
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, patch, "apply", "--cached", "--reverse", "-")
	return err
}

// DiscardFile reverts unstaged changes in a tracked file, or removes an untracked file.
func DiscardFile(ctx context.Context, repoRoot, relPath string, untracked bool) error {
	if untracked {
		full := filepath.Join(repoRoot, filepath.FromSlash(relPath))
		return os.Remove(full)
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, "", "checkout", "--", relPath)
	return err
}

// DiscardHunk reverts a single unstaged hunk in the working tree via `git apply --reverse`.
func DiscardHunk(ctx context.Context, repoRoot string, fd FileDiff, hunkIdx int) error {
	patch := fd.HunkPatch(hunkIdx)
	if patch == "" {
		return errors.New("empty hunk patch")
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, patch, "apply", "--reverse", "-")
	return err
}

// StageLines stages only the selected line indices within a single unstaged hunk.
func StageLines(ctx context.Context, repoRoot string, fd FileDiff, hunkIdx int, selected map[int]bool) error {
	patch := fd.HunkLinesPatch(hunkIdx, selected, false)
	if patch == "" {
		return errors.New("no changed lines selected")
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, patch, "apply", "--cached", "--recount", "-")
	return err
}

// UnstageLines unstages only the selected line indices within a single staged hunk.
func UnstageLines(ctx context.Context, repoRoot string, fd FileDiff, hunkIdx int, selected map[int]bool) error {
	patch := fd.HunkLinesPatch(hunkIdx, selected, true)
	if patch == "" {
		return errors.New("no changed lines selected")
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, patch, "apply", "--cached", "--reverse", "--recount", "-")
	return err
}

// DiscardLines reverts only the selected line indices within a single unstaged hunk.
func DiscardLines(ctx context.Context, repoRoot string, fd FileDiff, hunkIdx int, selected map[int]bool) error {
	patch := fd.HunkLinesPatch(hunkIdx, selected, true)
	if patch == "" {
		return errors.New("no changed lines selected")
	}
	_, err := runMut(ctx, repoRoot, DefaultTimeout, patch, "apply", "--reverse", "--recount", "-")
	return err
}

// Commit creates a new commit (or amends HEAD when amend is true) using message on stdin.
func Commit(ctx context.Context, repoRoot, message string, amend bool) (string, error) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return "", errors.New("commit message cannot be empty")
	}
	args := []string{"commit", "-F", "-"}
	if amend {
		args = append(args, "--amend")
	}
	return runMut(ctx, repoRoot, DefaultTimeout, msg+"\n", args...)
}

// Push runs `git push` asynchronously with a generous network timeout.
func Push(ctx context.Context, repoRoot string) (string, error) {
	out, err := runMut(ctx, repoRoot, networkTimeout, "", "push")
	if err != nil {
		return out, err
	}
	if out == "" {
		return "pushed", nil
	}
	return firstLine(out), nil
}

// Pull runs `git pull` asynchronously with a generous network timeout.
func Pull(ctx context.Context, repoRoot string) (string, error) {
	out, err := runMut(ctx, repoRoot, networkTimeout, "", "pull")
	if err != nil {
		return out, err
	}
	if out == "" {
		return "up to date", nil
	}
	return firstLine(out), nil
}

// RecentCommits returns up to limit recent commits from HEAD.
// Returns an empty slice without error on a repository with no commits yet.
func RecentCommits(ctx context.Context, repoRoot string, limit int) ([]CommitInfo, error) {
	if limit <= 0 {
		limit = 15
	}
	out, err := run(ctx, repoRoot, "log", "-n", strconv.Itoa(limit), "--format=%h%x1f%s%x1f%cr%x1f%an")
	if err != nil {
		return nil, nil
	}
	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	var commits []CommitInfo
	for _, l := range lines {
		if l == "" {
			continue
		}
		parts := strings.Split(l, "\x1f")
		if len(parts) < 4 {
			continue
		}
		commits = append(commits, CommitInfo{
			Hash:    parts[0],
			Subject: parts[1],
			RelDate: parts[2],
			Author:  parts[3],
		})
	}
	return commits, nil
}

// Branches lists local branches with the current branch first.
func Branches(ctx context.Context, repoRoot string) ([]BranchInfo, error) {
	out, err := run(ctx, repoRoot, "branch", "--format=%(HEAD)\t%(refname:short)\t%(upstream:short)")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	var branches []BranchInfo
	for _, l := range lines {
		if l == "" {
			continue
		}
		parts := strings.Split(l, "\t")
		if len(parts) < 2 {
			continue
		}
		up := ""
		if len(parts) >= 3 {
			up = parts[2]
		}
		branches = append(branches, BranchInfo{
			Name:     parts[1],
			Upstream: up,
			Current:  parts[0] == "*",
		})
	}
	return branches, nil
}

// CheckoutBranch switches to an existing branch.
func CheckoutBranch(ctx context.Context, repoRoot, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("branch name cannot be empty")
	}
	out, err := runMut(ctx, repoRoot, DefaultTimeout, "", "checkout", name)
	if err != nil {
		return out, err
	}
	return fmt.Sprintf("switched to %s", name), nil
}

// CreateBranch creates and switches to a new branch.
func CreateBranch(ctx context.Context, repoRoot, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("branch name cannot be empty")
	}
	out, err := runMut(ctx, repoRoot, DefaultTimeout, "", "checkout", "-b", name)
	if err != nil {
		return out, err
	}
	return fmt.Sprintf("created branch %s", name), nil
}
