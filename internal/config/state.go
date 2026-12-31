package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxRecentProjects = 20
	maxRecentFiles    = 30
)

// SessionTab stores one open tab's path and cursor position for session restore.
type SessionTab struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// ProjectSession stores the open tabs and active tab index for a workspace.
type ProjectSession struct {
	Tabs   []SessionTab `json:"tabs"`
	Active int          `json:"active"`
}

// State holds persistent MRU lists of recently opened projects/files,
// per-project editor sessions, and update-check / release-notes metadata.
type State struct {
	RecentProjects   []string                  `json:"recentProjects"`
	RecentFiles      []string                  `json:"recentFiles"`
	Sessions         map[string]ProjectSession `json:"sessions,omitempty"`
	LastSeenVersion  string                    `json:"lastSeenVersion,omitempty"`
	LastUpdateCheck  time.Time                 `json:"lastUpdateCheck,omitempty"`
	LatestKnownTag   string                    `json:"latestKnownTag,omitempty"`
	LatestKnownNotes string                    `json:"latestKnownNotes,omitempty"`
	PendingNotesVer  string                    `json:"pendingNotesVersion,omitempty"`
	PendingNotesBody string                    `json:"pendingNotesBody,omitempty"`
	SkippedVersion   string                    `json:"skippedVersion,omitempty"`
}

// LoadState reads state.json from Dir(), pruning missing paths.
func LoadState() (State, error) {
	dir, err := Dir()
	if err != nil {
		return State{}, err
	}
	return LoadStateFrom(dir)
}

// LoadStateFrom reads state.json from dir, pruning paths that no longer exist
// on disk and deduplicating entries.
func LoadStateFrom(dir string) (State, error) {
	var st State
	data, err := os.ReadFile(filepath.Join(dir, stateFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, err
	}
	st.Prune()
	return st, nil
}

// SaveState writes st atomically to Dir()/state.json.
func SaveState(st State) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return SaveStateTo(dir, st)
}

// SaveStateTo writes st atomically to dir/state.json.
func SaveStateTo(dir string, st State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(filepath.Join(dir, stateFileName), data)
}

// AddProject moves path to the front of RecentProjects (deduplicated, capped).
func (s *State) AddProject(path string) {
	s.RecentProjects = prependPath(s.RecentProjects, path, maxRecentProjects)
}

// AddFile moves path to the front of RecentFiles (deduplicated, capped).
func (s *State) AddFile(path string) {
	s.RecentFiles = prependPath(s.RecentFiles, path, maxRecentFiles)
}

// Prune drops entries that no longer exist on disk (directories for projects,
// non-directory files for files) and removes duplicates.
func (s *State) Prune() {
	s.RecentProjects = prunePaths(s.RecentProjects, true, maxRecentProjects)
	s.RecentFiles = prunePaths(s.RecentFiles, false, maxRecentFiles)
}

// RecordProject loads state.json from Dir(), records path, and saves it back.
func RecordProject(path string) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return RecordProjectIn(dir, path)
}

// RecordProjectIn loads state.json from dir, records path, and saves it back.
func RecordProjectIn(dir, path string) error {
	st, _ := LoadStateFrom(dir)
	st.AddProject(path)
	return SaveStateTo(dir, st)
}

// RecordFile loads state.json from Dir(), records path, and saves it back.
func RecordFile(path string) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return RecordFileIn(dir, path)
}

// RecordFileIn loads state.json from dir, records path, and saves it back.
func RecordFileIn(dir, path string) error {
	st, _ := LoadStateFrom(dir)
	st.AddFile(path)
	return SaveStateTo(dir, st)
}

// SaveSession persists the open tabs and cursor positions for projectRoot.
func SaveSession(projectRoot string, sess ProjectSession) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return SaveSessionIn(dir, projectRoot, sess)
}

// SaveSessionIn persists sess for projectRoot inside dir/state.json.
func SaveSessionIn(dir, projectRoot string, sess ProjectSession) error {
	normRoot := normalizePath(projectRoot)
	if normRoot == "" {
		return nil
	}
	st, _ := LoadStateFrom(dir)
	if st.Sessions == nil {
		st.Sessions = map[string]ProjectSession{}
	}
	key := pathKey(normRoot)
	// Remove any case-variant duplicate keys on Windows/macOS.
	for k := range st.Sessions {
		if pathKey(k) == key && k != normRoot {
			delete(st.Sessions, k)
		}
	}
	if len(sess.Tabs) == 0 {
		delete(st.Sessions, normRoot)
	} else {
		cleanTabs := make([]SessionTab, 0, len(sess.Tabs))
		for _, t := range sess.Tabs {
			p := normalizePath(t.Path)
			if p == "" {
				continue
			}
			cleanTabs = append(cleanTabs, SessionTab{Path: p, Line: max(0, t.Line), Col: max(0, t.Col)})
		}
		if len(cleanTabs) == 0 {
			delete(st.Sessions, normRoot)
		} else {
			act := max(0, min(sess.Active, len(cleanTabs)-1))
			st.Sessions[normRoot] = ProjectSession{Tabs: cleanTabs, Active: act}
		}
	}
	return SaveStateTo(dir, st)
}

// LoadSession loads the saved ProjectSession for projectRoot, pruning files
// that no longer exist on disk.
func LoadSession(projectRoot string) (ProjectSession, bool) {
	dir, err := Dir()
	if err != nil {
		return ProjectSession{}, false
	}
	return LoadSessionFrom(dir, projectRoot)
}

// LoadSessionFrom loads the saved ProjectSession for projectRoot from dir.
func LoadSessionFrom(dir, projectRoot string) (ProjectSession, bool) {
	normRoot := normalizePath(projectRoot)
	if normRoot == "" {
		return ProjectSession{}, false
	}
	st, err := LoadStateFrom(dir)
	if err != nil || len(st.Sessions) == 0 {
		return ProjectSession{}, false
	}
	wantKey := pathKey(normRoot)
	var raw ProjectSession
	found := false
	for k, v := range st.Sessions {
		if pathKey(k) == wantKey {
			raw = v
			found = true
			break
		}
	}
	if !found || len(raw.Tabs) == 0 {
		return ProjectSession{}, false
	}
	var alive []SessionTab
	active := 0
	for i, t := range raw.Tabs {
		p := normalizePath(t.Path)
		if p == "" {
			continue
		}
		info, statErr := os.Stat(p)
		if statErr != nil || info.IsDir() {
			continue
		}
		if i == raw.Active {
			active = len(alive)
		}
		alive = append(alive, SessionTab{Path: p, Line: max(0, t.Line), Col: max(0, t.Col)})
	}
	if len(alive) == 0 {
		return ProjectSession{}, false
	}
	return ProjectSession{Tabs: alive, Active: active}, true
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

func pathKey(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

func prependPath(list []string, p string, limit int) []string {
	norm := normalizePath(p)
	if norm == "" {
		return list
	}
	key := pathKey(norm)
	out := make([]string, 0, min(len(list)+1, limit))
	out = append(out, norm)
	for _, existing := range list {
		if len(out) >= limit {
			break
		}
		exNorm := normalizePath(existing)
		if exNorm == "" || pathKey(exNorm) == key {
			continue
		}
		out = append(out, exNorm)
	}
	return out
}

func prunePaths(list []string, wantDir bool, limit int) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range list {
		if len(out) >= limit {
			break
		}
		p := normalizePath(raw)
		if p == "" {
			continue
		}
		k := pathKey(p)
		if seen[k] {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() != wantDir {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	return out
}
