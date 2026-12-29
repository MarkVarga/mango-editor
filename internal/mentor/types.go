// Package mentor implements Mango Editor's Mentor Mode (Mentor -> Marks):
// shareable or local guided-coding plans, private per-mark progress/chat state,
// live line-drift tracking, and fuzzy re-anchoring.
package mentor

import (
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion = 1
	RepoGuidesDir = ".mango-mentor"
)

type Status string

const (
	StatusTodo Status = "todo"
	StatusDone Status = "done"
)

// Message stores one turn of a per-mark mentor conversation (used in Phase 2).
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Mark is one guided step placed at a file and 1-based line range.
type Mark struct {
	ID           string   `json:"id"`
	Order        int      `json:"order"`
	File         string   `json:"file"`
	Line         int      `json:"line"`
	EndLine      int      `json:"endLine,omitempty"`
	AnchorText   string   `json:"anchorText,omitempty"`
	Title        string   `json:"title"`
	Instructions string   `json:"instructions"`
	Hints        []string `json:"hints,omitempty"`
	Acceptance   string   `json:"acceptance,omitempty"`
}

// Guide is a complete guided-coding plan (either ad-hoc local or shareable in-repo).
type Guide struct {
	Version    int    `json:"version"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Summary    string `json:"summary,omitempty"`
	Strictness string `json:"strictness,omitempty"` // "nudge", "balanced", "detailed"
	Tone       string `json:"tone,omitempty"`       // optional per-guide persona override
	Marks      []Mark `json:"marks"`

	// Runtime metadata (not serialized).
	SourcePath string    `json:"-"`
	Shared     bool      `json:"-"`
	ModTime    time.Time `json:"-"`
}

// MarkState is the user's private local state for one mark (never committed to git).
type MarkState struct {
	Status        Status    `json:"status"`
	Line          int       `json:"line,omitempty"`
	EndLine       int       `json:"endLine,omitempty"`
	HintsRevealed int       `json:"hintsRevealed,omitempty"`
	SessionID     string    `json:"sessionId,omitempty"`
	Messages      []Message `json:"messages,omitempty"`
}

// GuideState holds local progress, drifted line positions, and per-mark chat
// history for one Guide in one project.
type GuideState struct {
	GuideID   string                `json:"guideId"`
	UpdatedAt time.Time             `json:"updatedAt"`
	Marks     map[string]*MarkState `json:"marks"`
}

// ResolvedMark pairs a Guide's immutable Mark definition with the user's live
// local state (drifted line numbers, completion status, and revealed hints).
type ResolvedMark struct {
	Mark
	Index         int    // 0-based index in the guide's ordered marks slice
	LiveLine      int    // 1-based current line
	LiveEndLine   int    // 1-based current end line
	Status        Status // todo or done
	HintsRevealed int
}

// RelFile returns the normalized forward-slash workspace-relative path.
func NormalizeRelFile(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	cleaned := filepath.ToSlash(filepath.Clean(p))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return ""
	}
	return cleaned
}

// Normalize sanitizes g in-place, sorting marks by Order and filtering invalid entries.
func (g *Guide) Normalize(fallbackID string) {
	if g.Version <= 0 {
		g.Version = SchemaVersion
	}
	g.ID = strings.TrimSpace(g.ID)
	if g.ID == "" {
		g.ID = fallbackID
	}
	g.Title = strings.TrimSpace(g.Title)
	if g.Title == "" {
		g.Title = g.ID
	}
	switch strings.ToLower(strings.TrimSpace(g.Strictness)) {
	case "nudge", "balanced", "detailed":
		g.Strictness = strings.ToLower(strings.TrimSpace(g.Strictness))
	default:
		g.Strictness = "balanced"
	}

	valid := make([]Mark, 0, len(g.Marks))
	seenID := map[string]bool{}
	for i, mk := range g.Marks {
		mk.File = NormalizeRelFile(mk.File)
		if mk.File == "" {
			continue
		}
		if mk.Line < 1 {
			mk.Line = 1
		}
		if mk.EndLine < mk.Line {
			mk.EndLine = mk.Line
		}
		mk.ID = strings.TrimSpace(mk.ID)
		if mk.ID == "" || seenID[mk.ID] {
			mk.ID = fmtMarkID(len(valid) + 1)
		}
		seenID[mk.ID] = true
		if mk.Order <= 0 {
			mk.Order = i + 1
		}
		mk.Title = strings.TrimSpace(mk.Title)
		if mk.Title == "" {
			mk.Title = mk.ID
		}
		valid = append(valid, mk)
	}
	sort.SliceStable(valid, func(i, j int) bool {
		return valid[i].Order < valid[j].Order
	})
	g.Marks = valid
}

func fmtMarkID(n int) string {
	digits := "0123456789"
	if n < 10 {
		return "m" + string(digits[n])
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	i--
	buf[i] = 'm'
	return string(buf[i:])
}

// Resolve merges g's marks with local state st into ordered ResolvedMarks.
func Resolve(g Guide, st GuideState) []*ResolvedMark {
	out := make([]*ResolvedMark, len(g.Marks))
	for i, mk := range g.Marks {
		rm := &ResolvedMark{
			Mark:        mk,
			Index:       i,
			LiveLine:    mk.Line,
			LiveEndLine: mk.EndLine,
			Status:      StatusTodo,
		}
		if st.Marks != nil {
			if ms := st.Marks[mk.ID]; ms != nil {
				if ms.Status == StatusDone {
					rm.Status = StatusDone
				}
				if ms.Line >= 1 {
					rm.LiveLine = ms.Line
				}
				if ms.EndLine >= rm.LiveLine {
					rm.LiveEndLine = ms.EndLine
				} else {
					rm.LiveEndLine = rm.LiveLine
				}
				if ms.HintsRevealed > 0 {
					rm.HintsRevealed = min(ms.HintsRevealed, len(mk.Hints))
				}
			}
		}
		out[i] = rm
	}
	return out
}

// SyncToState writes live mark positions, statuses, and revealed-hint counts
// back into st while preserving Phase 2 chat fields (SessionID, Messages).
func SyncToState(guideID string, marks []*ResolvedMark, st *GuideState) {
	if st.Marks == nil {
		st.Marks = make(map[string]*MarkState, len(marks))
	}
	st.GuideID = guideID
	st.UpdatedAt = time.Now().UTC()
	for _, rm := range marks {
		ms := st.Marks[rm.ID]
		if ms == nil {
			ms = &MarkState{}
			st.Marks[rm.ID] = ms
		}
		ms.Status = rm.Status
		ms.Line = rm.LiveLine
		ms.EndLine = rm.LiveEndLine
		ms.HintsRevealed = rm.HintsRevealed
	}
}
