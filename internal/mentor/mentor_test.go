package mentor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestSchemaJSONValid(t *testing.T) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(SchemaJSON()), &parsed); err != nil {
		t.Fatalf("SchemaJSON invalid: %v", err)
	}
	if parsed["title"] != "Mango Mentor Guide" {
		t.Fatalf("unexpected schema title: %v", parsed["title"])
	}
}

func TestDiscoverHybridGuidesAndStatePersistence(t *testing.T) {
	cfgDir := t.TempDir()
	proj := t.TempDir()

	localPath := filepath.Join(GuidesDirFor(cfgDir, proj), "rate-limiter.json")
	localGuide := Guide{
		Version: 1,
		ID:      "rate-limiter",
		Title:   "Add Rate Limiter",
		Summary: "Token bucket middleware",
		Marks: []Mark{
			{ID: "m2", Order: 2, File: `internal\http\router.go`, Line: 40, Title: "Wire middleware", Instructions: "Attach limiter."},
			{ID: "m1", Order: 1, File: "./internal/mw/limit.go", Line: 12, EndLine: 20, AnchorText: "type Limiter struct", Title: "Create Limiter", Instructions: "Track tokens.", Hints: []string{"Use sync.Mutex", "Clamp at burst"}},
			{ID: "bad", Order: 3, File: "../outside.go", Line: 1, Title: "Escape attempt", Instructions: "Should be dropped"},
		},
	}
	if err := SaveGuide(localPath, localGuide); err != nil {
		t.Fatal(err)
	}

	repoPath := filepath.Join(RepoGuidesPath(proj), "onboarding.json")
	repoGuide := Guide{
		Version: 1,
		ID:      "onboarding",
		Title:   "Repo Onboarding",
		Marks: []Mark{
			{ID: "o1", Order: 1, File: "main.go", Line: 5, Title: "Entry point", Instructions: "Inspect main()."},
		},
	}
	if err := SaveGuide(repoPath, repoGuide); err != nil {
		t.Fatal(err)
	}

	// Broken JSON file should be ignored cleanly without failing discovery.
	if err := os.WriteFile(filepath.Join(RepoGuidesPath(proj), "broken.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	guides, err := DiscoverGuidesIn(cfgDir, proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(guides) != 2 {
		t.Fatalf("expected 2 discovered guides, got %d: %+v", len(guides), guides)
	}

	var gotLocal, gotRepo *Guide
	for i := range guides {
		switch guides[i].ID {
		case "rate-limiter":
			gotLocal = &guides[i]
		case "onboarding":
			gotRepo = &guides[i]
		}
	}
	if gotLocal == nil || gotRepo == nil {
		t.Fatalf("missing expected guides: %+v", guides)
	}
	if gotLocal.Shared || !gotRepo.Shared {
		t.Fatalf("shared flags wrong: local=%v repo=%v", gotLocal.Shared, gotRepo.Shared)
	}
	if len(gotLocal.Marks) != 2 {
		t.Fatalf("expected invalid ../ mark dropped, got %d marks", len(gotLocal.Marks))
	}
	if gotLocal.Marks[0].ID != "m1" || gotLocal.Marks[0].File != "internal/mw/limit.go" {
		t.Fatalf("expected m1 sorted first with normalized file path, got %+v", gotLocal.Marks[0])
	}
	if gotLocal.Marks[1].ID != "m2" || gotLocal.Marks[1].File != "internal/http/router.go" {
		t.Fatalf("expected m2 sorted second with forward slashes, got %+v", gotLocal.Marks[1])
	}

	// Save private local state (including Phase 2 chat messages) and reload.
	st := GuideState{
		GuideID: "rate-limiter",
		Marks: map[string]*MarkState{
			"m1": {
				Status:        StatusDone,
				Line:          15,
				EndLine:       24,
				HintsRevealed: 1,
				Messages:      []Message{{Role: "user", Content: "Looks right?"}},
			},
		},
	}
	if err := SaveStateIn(cfgDir, proj, st); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadStateIn(cfgDir, proj, "rate-limiter")
	if err != nil {
		t.Fatal(err)
	}
	resolved := Resolve(*gotLocal, reloaded)
	if resolved[0].Status != StatusDone || resolved[0].LiveLine != 15 || resolved[0].LiveEndLine != 24 || resolved[0].HintsRevealed != 1 {
		t.Fatalf("unexpected resolved mark 0: %+v", resolved[0])
	}
	if len(reloaded.Marks["m1"].Messages) != 1 {
		t.Fatalf("expected Phase 2 chat message preserved in state, got %+v", reloaded.Marks["m1"])
	}

	// Mod signature changes when a guide file is touched/added.
	sig1 := GuidesModSignatureIn(cfgDir, proj)
	if sig1 == "" {
		t.Fatal("expected non-empty mod signature")
	}
	if err := SaveGuide(filepath.Join(RepoGuidesPath(proj), "third.json"), repoGuide); err != nil {
		t.Fatal(err)
	}
	sig2 := GuidesModSignatureIn(cfgDir, proj)
	if sig1 == sig2 {
		t.Fatal("expected mod signature to change after adding guide")
	}

	// DeleteState removes the active state file; PruneOrphanedStates removes stale state files.
	if err := SaveStateIn(cfgDir, proj, GuideState{GuideID: "deleted-guide", Marks: map[string]*MarkState{}}); err != nil {
		t.Fatal(err)
	}
	pruned, err := PruneOrphanedStatesIn(cfgDir, proj)
	if err != nil || pruned != 1 {
		t.Fatalf("PruneOrphanedStatesIn = (%d, %v), want (1, nil)", pruned, err)
	}
	if err := DeleteStateIn(cfgDir, proj, "rate-limiter"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(StatePathFor(cfgDir, proj, "rate-limiter")); !os.IsNotExist(err) {
		t.Fatalf("expected rate-limiter state file deleted, stat err=%v", err)
	}
}

func TestApplyChangesLineDrift(t *testing.T) {
	marks := []*ResolvedMark{
		{Mark: Mark{ID: "m1", Line: 5, EndLine: 7}, LiveLine: 5, LiveEndLine: 7},
		{Mark: Mark{ID: "m2", Line: 15, EndLine: 18}, LiveLine: 15, LiveEndLine: 18},
	}

	// Insert 3 lines above m1 (at 0-based line 1): both m1 and m2 shift +3.
	changed := ApplyChanges(marks, []buffer.Change{
		{StartLine: 1, EndLine: 1, Text: "a\nb\nc\n"},
	})
	if !changed || marks[0].LiveLine != 8 || marks[0].LiveEndLine != 10 || marks[1].LiveLine != 18 || marks[1].LiveEndLine != 21 {
		t.Fatalf("after insert above: changed=%v m1=%d..%d m2=%d..%d", changed, marks[0].LiveLine, marks[0].LiveEndLine, marks[1].LiveLine, marks[1].LiveEndLine)
	}

	// Insert 2 lines inside m1 (at 0-based line 8): m1 expands endLine +2, m2 shifts +2.
	ApplyChanges(marks, []buffer.Change{
		{StartLine: 8, EndLine: 8, Text: "x\ny\n"},
	})
	if marks[0].LiveLine != 8 || marks[0].LiveEndLine != 12 || marks[1].LiveLine != 20 || marks[1].LiveEndLine != 23 {
		t.Fatalf("after insert inside m1: m1=%d..%d m2=%d..%d", marks[0].LiveLine, marks[0].LiveEndLine, marks[1].LiveLine, marks[1].LiveEndLine)
	}

	// Delete 4 lines between m1 and m2 (0-based lines 13..17): m1 stays, m2 shifts -4.
	ApplyChanges(marks, []buffer.Change{
		{StartLine: 13, EndLine: 17, Text: ""},
	})
	if marks[0].LiveLine != 8 || marks[0].LiveEndLine != 12 || marks[1].LiveLine != 16 || marks[1].LiveEndLine != 19 {
		t.Fatalf("after delete between: m1=%d..%d m2=%d..%d", marks[0].LiveLine, marks[0].LiveEndLine, marks[1].LiveLine, marks[1].LiveEndLine)
	}

	// Enter at column 0 of m1's start line shifts m1 down by 1.
	ApplyChanges(marks, []buffer.Change{
		{StartLine: 7, StartUTF16: 0, EndLine: 7, EndUTF16: 0, Text: "\n"},
	})
	if marks[0].LiveLine != 9 || marks[0].LiveEndLine != 13 {
		t.Fatalf("after newline at col 0 of m1: m1=%d..%d", marks[0].LiveLine, marks[0].LiveEndLine)
	}
}

func TestReanchorMarksFuzzy(t *testing.T) {
	lines := strings.Split(strings.Join([]string{
		"package main",
		"// added comment 1",
		"// added comment 2",
		"// added comment 3",
		"func handleRequest(w http.ResponseWriter, r *http.Request) {",
		"    return",
		"}",
	}, "\n"), "\n")

	marks := []*ResolvedMark{
		{
			Mark:        Mark{ID: "m1", Line: 2, EndLine: 4, AnchorText: "func handleRequest("},
			LiveLine:    2,
			LiveEndLine: 4,
		},
	}
	if !ReanchorMarks(marks, lines) {
		t.Fatal("expected mark to reanchor to line 5")
	}
	if marks[0].LiveLine != 5 || marks[0].LiveEndLine != 7 {
		t.Fatalf("reanchored to %d..%d, want 5..7", marks[0].LiveLine, marks[0].LiveEndLine)
	}
}
