package mentor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/MarkVarga/mango-editor/internal/config"
)

// ProjectHash returns a stable short hex identifier for projectRoot.
func ProjectHash(projectRoot string) string {
	p := strings.TrimSpace(projectRoot)
	if p != "" {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		p = filepath.Clean(p)
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			p = strings.ToLower(p)
		}
	}
	sum := sha256.Sum256([]byte(p))
	return hex.EncodeToString(sum[:8])
}

// GuidesDir returns the ad-hoc local guide directory for projectRoot under
// Mango's config directory (respecting MANGO_CONFIG_DIR).
func GuidesDir(projectRoot string) (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return GuidesDirFor(dir, projectRoot), nil
}

// GuidesDirFor returns the ad-hoc local guide directory under configDir.
func GuidesDirFor(configDir, projectRoot string) string {
	return filepath.Join(configDir, "mentor", "guides", ProjectHash(projectRoot))
}

// RepoGuidesPath returns the optional shareable in-repo guides directory.
func RepoGuidesPath(projectRoot string) string {
	return filepath.Join(projectRoot, RepoGuidesDir)
}

// StatePathFor returns the private local state file path for guideID in projectRoot.
func StatePathFor(configDir, projectRoot, guideID string) string {
	return filepath.Join(configDir, "mentor", "state", ProjectHash(projectRoot), sanitizeSlug(guideID)+".json")
}

func sanitizeSlug(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "default"
	}
	var sb strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	if sb.Len() == 0 {
		return "default"
	}
	return sb.String()
}

// DiscoverGuides finds all valid guides for projectRoot across both local
// ad-hoc guides and shareable in-repo .mango-mentor/ guides.
func DiscoverGuides(projectRoot string) ([]Guide, error) {
	dir, err := config.Dir()
	if err != nil {
		return nil, err
	}
	return DiscoverGuidesIn(dir, projectRoot)
}

// DiscoverGuidesIn discovers guides using an explicit configDir (for tests).
func DiscoverGuidesIn(configDir, projectRoot string) ([]Guide, error) {
	var out []Guide
	seenID := map[string]bool{}

	scan := func(dir string, shared bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
				continue
			}
			full := filepath.Join(dir, ent.Name())
			g, err := LoadGuideFile(full, shared)
			if err != nil || len(g.Marks) == 0 {
				continue
			}
			if seenID[g.ID] {
				// Disambiguate if both local and repo have the same ID.
				if shared {
					g.ID = g.ID + "-repo"
				} else {
					g.ID = g.ID + "-local"
				}
			}
			seenID[g.ID] = true
			out = append(out, g)
		}
	}

	// Local ad-hoc guides and shareable in-repo guides.
	scan(GuidesDirFor(configDir, projectRoot), false)
	scan(RepoGuidesPath(projectRoot), true)

	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].ModTime.After(out[j].ModTime)
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}

// LoadGuideFile reads and normalizes one guide JSON file.
func LoadGuideFile(path string, shared bool) (Guide, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Guide{}, err
	}
	var g Guide
	if err := json.Unmarshal(data, &g); err != nil {
		return Guide{}, err
	}
	fallbackID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	g.Normalize(fallbackID)
	g.SourcePath = path
	g.Shared = shared
	if info, err := os.Stat(path); err == nil {
		g.ModTime = info.ModTime()
	}
	return g, nil
}

// SaveGuide writes g atomically to path.
func SaveGuide(path string, g Guide) error {
	fallbackID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	g.Normalize(fallbackID)
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, data)
}

// LoadState reads the private local GuideState for guideID in projectRoot.
func LoadState(projectRoot, guideID string) (GuideState, error) {
	dir, err := config.Dir()
	if err != nil {
		return GuideState{GuideID: guideID, Marks: map[string]*MarkState{}}, err
	}
	return LoadStateIn(dir, projectRoot, guideID)
}

// LoadStateIn reads private local GuideState using an explicit configDir.
func LoadStateIn(configDir, projectRoot, guideID string) (GuideState, error) {
	st := GuideState{GuideID: guideID, Marks: map[string]*MarkState{}}
	data, err := os.ReadFile(StatePathFor(configDir, projectRoot, guideID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return GuideState{GuideID: guideID, Marks: map[string]*MarkState{}}, err
	}
	if st.Marks == nil {
		st.Marks = map[string]*MarkState{}
	}
	if st.GuideID == "" {
		st.GuideID = guideID
	}
	return st, nil
}

// SaveState writes st atomically under Mango's config dir.
func SaveState(projectRoot string, st GuideState) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	return SaveStateIn(dir, projectRoot, st)
}

// SaveStateIn writes st atomically under an explicit configDir.
func SaveStateIn(configDir, projectRoot string, st GuideState) error {
	if st.GuideID == "" {
		return errors.New("guide state missing guideId")
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(StatePathFor(configDir, projectRoot, st.GuideID), data)
}

// DeleteState removes the private local state file for guideID in projectRoot.
func DeleteState(projectRoot, guideID string) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	return DeleteStateIn(dir, projectRoot, guideID)
}

// DeleteStateIn removes the private local state file under an explicit configDir.
func DeleteStateIn(configDir, projectRoot, guideID string) error {
	if strings.TrimSpace(guideID) == "" {
		return nil
	}
	err := os.Remove(StatePathFor(configDir, projectRoot, guideID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// PruneOrphanedStates removes local state files in projectRoot whose guide no
// longer exists in either local or in-repo guide directories.
func PruneOrphanedStates(projectRoot string) (int, error) {
	dir, err := config.Dir()
	if err != nil {
		return 0, err
	}
	return PruneOrphanedStatesIn(dir, projectRoot)
}

// PruneOrphanedStatesIn prunes orphaned state files under an explicit configDir.
func PruneOrphanedStatesIn(configDir, projectRoot string) (int, error) {
	guides, err := DiscoverGuidesIn(configDir, projectRoot)
	if err != nil {
		return 0, err
	}
	validFiles := make(map[string]bool, len(guides))
	for _, g := range guides {
		validFiles[sanitizeSlug(g.ID)+".json"] = true
	}
	stateDir := filepath.Join(configDir, "mentor", "state", ProjectHash(projectRoot))
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	removed := 0
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		if !validFiles[ent.Name()] {
			if rmErr := os.Remove(filepath.Join(stateDir, ent.Name())); rmErr == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// GuidesModSignature returns a lightweight stat fingerprint across both local
// and in-repo guide directories so the editor can detect newly written guides
// without parsing JSON on every tick.
func GuidesModSignature(projectRoot string) string {
	dir, err := config.Dir()
	if err != nil {
		return ""
	}
	return GuidesModSignatureIn(dir, projectRoot)
}

// GuidesModSignatureIn computes the stat fingerprint using an explicit configDir.
func GuidesModSignatureIn(configDir, projectRoot string) string {
	var parts []string
	for _, dir := range []string{GuidesDirFor(configDir, projectRoot), RepoGuidesPath(projectRoot)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
				continue
			}
			if info, err := ent.Info(); err == nil {
				parts = append(parts, fmt.Sprintf("%s/%s:%d:%d", dir, ent.Name(), info.ModTime().UnixNano(), info.Size()))
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mentor-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// On Windows os.Rename fails if target exists in some environments; remove & retry.
		_ = os.Remove(path)
		if err2 := os.Rename(tmpName, path); err2 != nil {
			_ = os.Remove(tmpName)
			return err2
		}
	}
	return nil
}
