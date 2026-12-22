package git

import (
	"context"
	"errors"
	"strings"
)

// StashEntry represents one entry from `git stash list`.
type StashEntry struct {
	Ref     string // e.g. "stash@{0}"
	Message string // e.g. "WIP on main: abc1234 ..."
}

// StashList returns all git stash entries in repoRoot (newest first).
func StashList(ctx context.Context, repoRoot string) ([]StashEntry, error) {
	out, err := run(ctx, repoRoot, "stash", "list", "--format=%gd%x1f%gs")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	var entries []StashEntry
	for _, l := range lines {
		if l == "" {
			continue
		}
		ref, msg, ok := strings.Cut(l, "\x1f")
		if !ok {
			continue
		}
		entries = append(entries, StashEntry{Ref: strings.TrimSpace(ref), Message: strings.TrimSpace(msg)})
	}
	return entries, nil
}

// StashPush creates a new stash (optionally including untracked files).
func StashPush(ctx context.Context, repoRoot, message string, includeUntracked bool) (string, error) {
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if msg := strings.TrimSpace(message); msg != "" {
		args = append(args, "-m", msg)
	}
	out, err := runMut(ctx, repoRoot, DefaultTimeout, "", args...)
	if err != nil {
		return out, err
	}
	if out == "" {
		return "stashed changes", nil
	}
	return firstLine(out), nil
}

// StashPop pops ref (e.g. "stash@{0}") and removes it from the stash stack.
func StashPop(ctx context.Context, repoRoot, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("stash ref cannot be empty")
	}
	out, err := runMut(ctx, repoRoot, DefaultTimeout, "", "stash", "pop", ref)
	if err != nil {
		return out, err
	}
	return "popped " + ref, nil
}

// StashApply applies ref without removing it from the stash stack.
func StashApply(ctx context.Context, repoRoot, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("stash ref cannot be empty")
	}
	out, err := runMut(ctx, repoRoot, DefaultTimeout, "", "stash", "apply", ref)
	if err != nil {
		return out, err
	}
	return "applied " + ref, nil
}

// StashDrop permanently deletes ref from the stash stack.
func StashDrop(ctx context.Context, repoRoot, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("stash ref cannot be empty")
	}
	out, err := runMut(ctx, repoRoot, DefaultTimeout, "", "stash", "drop", ref)
	if err != nil {
		return out, err
	}
	return "dropped " + ref, nil
}
