// Package filetree models a lazily loaded directory tree.
package filetree

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Node is a file or directory. Children is nil until a directory is loaded.
type Node struct {
	Name, Path string
	IsDir      bool
	Expanded   bool
	Depth      int
	Children   []*Node
	modTime    time.Time
}

// Tree is rooted at one directory.
type Tree struct{ Root *Node }

// New loads the root directory's children.
func New(root string) (*Tree, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	r := &Node{Name: filepath.Base(abs), Path: abs, IsDir: true, Depth: -1}
	if err := load(r); err != nil {
		return nil, err
	}
	r.Expanded = true
	return &Tree{Root: r}, nil
}

func load(n *Node) error {
	entries, err := os.ReadDir(n.Path)
	if err != nil {
		return err
	}
	children := make([]*Node, 0, len(entries))
	for _, e := range entries {
		if e.Name() == ".git" {
			continue
		}
		children = append(children, &Node{
			Name:  e.Name(),
			Path:  filepath.Join(n.Path, e.Name()),
			IsDir: e.IsDir(),
			Depth: n.Depth + 1,
		})
	}
	sort.Slice(children, func(i, j int) bool {
		a, b := children[i], children[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	n.Children = children
	if info, err := os.Stat(n.Path); err == nil {
		n.modTime = info.ModTime()
	}
	return nil
}

// Visible returns the nodes shown on screen, depth-first, excluding the root.
func (t *Tree) Visible() []*Node {
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			out = append(out, c)
			if c.IsDir && c.Expanded {
				walk(c)
			}
		}
	}
	walk(t.Root)
	return out
}

// Toggle expands or collapses a directory, loading it on first expand.
// Files are ignored. Directories are re-read on every expand.
func (t *Tree) Toggle(n *Node) error {
	if !n.IsDir {
		return nil
	}
	if n.Expanded {
		n.Expanded = false
		return nil
	}
	if err := load(n); err != nil {
		return err
	}
	n.Expanded = true
	return nil
}

// Reveal expands every directory between the root and path and returns
// path's index in Visible(). A path outside the root or not in the tree
// returns false and changes nothing.
func (t *Tree) Reveal(path string) (int, bool) {
	rel, err := filepath.Rel(t.Root.Path, path)
	if err != nil { // ".." components (outside the root) and "." match no child below
		return 0, false
	}
	var chain []*Node // directories to expand, then the target
	n := t.Root
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		if n.Children == nil || !n.Expanded { // re-read collapsed dirs, as Toggle does
			if err := load(n); err != nil {
				return 0, false
			}
		}
		var next *Node
		for _, c := range n.Children {
			if sameName(c.Name, name) {
				next = c
				break
			}
		}
		if next == nil {
			return 0, false
		}
		chain = append(chain, next)
		n = next
	}
	for _, d := range chain[:len(chain)-1] {
		d.Expanded = true
	}
	for i, v := range t.Visible() {
		if v == n {
			return i, true
		}
	}
	return 0, false
}

// NeedsRefresh reports whether the root or any currently expanded directory
// has changed on disk since it was last loaded.
func (t *Tree) NeedsRefresh() bool {
	if t == nil || t.Root == nil {
		return false
	}
	var changed func(n *Node) bool
	changed = func(n *Node) bool {
		info, err := os.Stat(n.Path)
		if err != nil {
			return true
		}
		if !n.modTime.IsZero() && !info.ModTime().Equal(n.modTime) {
			return true
		}
		for _, c := range n.Children {
			if c.IsDir && c.Expanded && changed(c) {
				return true
			}
		}
		return false
	}
	return changed(t.Root)
}

// Refresh reloads the root and every currently expanded directory from disk,
// preserving which directories are expanded.
func (t *Tree) Refresh() error {
	expanded := map[string]bool{}
	var collect func(n *Node)
	collect = func(n *Node) {
		for _, c := range n.Children {
			if c.IsDir && c.Expanded {
				expanded[pathKey(c.Path)] = true
				collect(c)
			}
		}
	}
	collect(t.Root)

	if err := load(t.Root); err != nil {
		return err
	}
	var restore func(n *Node)
	restore = func(n *Node) {
		for _, c := range n.Children {
			if c.IsDir && expanded[pathKey(c.Path)] {
				if err := load(c); err == nil {
					c.Expanded = true
					restore(c)
				}
			}
		}
	}
	restore(t.Root)
	return nil
}

func pathKey(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

// sameName compares file names the way the OS does: case-insensitively on
// Windows and macOS (same rule as lsp.SamePath, which filetree must not import).
func sameName(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
