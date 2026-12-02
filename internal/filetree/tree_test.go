package filetree

import (
	"os"
	"path/filepath"
	"testing"
)

func mk(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(root, filepath.FromSlash(p))
		if p[len(p)-1] == '/' {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func names(nodes []*Node) []string {
	var out []string
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSortsDirsFirstCaseInsensitive(t *testing.T) {
	root := t.TempDir()
	mk(t, root, "b.go", "A.go", "zdir/", "Cdir/")
	tr, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Cdir", "zdir", "A.go", "b.go"}
	if got := names(tr.Visible()); !equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestHidesDotGit(t *testing.T) {
	root := t.TempDir()
	mk(t, root, ".git/", ".github/")
	tr, _ := New(root)
	if got := names(tr.Visible()); !equal(got, []string{".github"}) {
		t.Fatalf("got %v", got)
	}
}

func TestToggleExpandsLazily(t *testing.T) {
	root := t.TempDir()
	mk(t, root, "sub/x.go")
	tr, _ := New(root)
	vis := tr.Visible()
	if len(vis) != 1 || vis[0].Children != nil {
		t.Fatalf("expected one unloaded node, got %v", names(vis))
	}
	if err := tr.Toggle(vis[0]); err != nil {
		t.Fatal(err)
	}
	vis = tr.Visible()
	if !equal(names(vis), []string{"sub", "x.go"}) || vis[1].Depth != 1 {
		t.Fatalf("after expand: %v depth=%d", names(vis), vis[len(vis)-1].Depth)
	}
	tr.Toggle(vis[0])
	if len(tr.Visible()) != 1 {
		t.Fatal("collapse failed")
	}
}

func TestToggleUnreadableDirReturnsError(t *testing.T) {
	root := t.TempDir()
	mk(t, root, "gone/")
	tr, _ := New(root)
	os.RemoveAll(filepath.Join(root, "gone"))
	n := tr.Visible()[0]
	if err := tr.Toggle(n); err == nil {
		t.Fatal("expected error")
	}
	if n.Expanded || len(tr.Visible()) != 1 {
		t.Fatal("tree changed")
	}
}

func TestToggleFileIsNoop(t *testing.T) {
	root := t.TempDir()
	mk(t, root, "a.go")
	tr, _ := New(root)
	if err := tr.Toggle(tr.Visible()[0]); err != nil || tr.Visible()[0].Expanded {
		t.Fatal("file toggle should be a no-op")
	}
}
