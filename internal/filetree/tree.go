// Package filetree models a lazily loaded directory tree.
package filetree

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Node is a file or directory. Children is nil until a directory is loaded.
type Node struct {
	Name, Path string
	IsDir      bool
	Expanded   bool
	Depth      int
	Children   []*Node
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
