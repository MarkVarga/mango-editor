package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// BlameInfo describes the commit that last modified a single line.
type BlameInfo struct {
	Hash        string
	Author      string
	RelTime     string
	Summary     string
	Uncommitted bool
}

// Label formats a concise inline annotation (e.g. "Mark · 2d ago · feat: ...").
func (b BlameInfo) Label() string {
	if b.Uncommitted {
		return "You · Uncommitted changes"
	}
	if b.Author == "" && b.Summary == "" {
		return ""
	}
	parts := make([]string, 0, 3)
	if b.Author != "" {
		parts = append(parts, b.Author)
	}
	if b.RelTime != "" {
		parts = append(parts, b.RelTime)
	}
	if b.Summary != "" {
		parts = append(parts, b.Summary)
	}
	return strings.Join(parts, " · ")
}

// BlameLine runs `git blame --porcelain -L line,line` for a 1-based line in
// filePath inside repoRoot.
func BlameLine(ctx context.Context, repoRoot, filePath string, line1Based int) (BlameInfo, error) {
	if repoRoot == "" || filePath == "" || line1Based < 1 {
		return BlameInfo{}, nil
	}
	rel, ok := RelPath(repoRoot, filePath)
	if !ok || rel == "" {
		return BlameInfo{}, nil
	}
	rng := fmt.Sprintf("%d,%d", line1Based, line1Based)
	out, err := run(ctx, repoRoot, "blame", "--porcelain", "-L", rng, "--", rel)
	if err != nil {
		return BlameInfo{}, err
	}
	return parseBlamePorcelain(string(out), time.Now()), nil
}

func parseBlamePorcelain(raw string, now time.Time) BlameInfo {
	var info BlameInfo
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return info
	}
	fields := strings.Fields(lines[0])
	if len(fields) > 0 {
		h := fields[0]
		if len(h) >= 7 {
			info.Hash = h[:7]
		} else {
			info.Hash = h
		}
		if strings.Trim(h, "0") == "" {
			info.Uncommitted = true
			return info
		}
	}
	for _, l := range lines[1:] {
		switch {
		case strings.HasPrefix(l, "author "):
			info.Author = strings.TrimSpace(strings.TrimPrefix(l, "author "))
		case strings.HasPrefix(l, "author-time "):
			if sec, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(l, "author-time ")), 10, 64); err == nil {
				info.RelTime = formatRelativeTime(now.Sub(time.Unix(sec, 0)))
			}
		case strings.HasPrefix(l, "summary "):
			info.Summary = strings.TrimSpace(strings.TrimPrefix(l, "summary "))
		}
	}
	return info
}

func formatRelativeTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/(24*30)))
	default:
		return fmt.Sprintf("%dy ago", int(d.Hours()/(24*365)))
	}
}
