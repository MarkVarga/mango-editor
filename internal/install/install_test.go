package install

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type call struct {
	dir, name string
	args      []string
	env       []string
}

// fakeInstaller returns an Installer whose commands are recorded; create
// lists files (relative to the install dir) the fake tools "produce".
func fakeInstaller(t *testing.T, create ...string) (*Installer, *[]call) {
	t.Helper()
	root := t.TempDir()
	var calls []call
	in := &Installer{
		Root: root,
		GOOS: "windows",
		LookPath: func(name string) (string, error) {
			return filepath.Join("C:/tools", name+".exe"), nil
		},
		Run: func(ctx context.Context, dir string, env []string, name string, args ...string) error {
			calls = append(calls, call{dir, name, args, env})
			for _, f := range create {
				p := filepath.Join(root, filepath.FromSlash(f))
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte("bin"), 0o755)
			}
			return nil
		},
	}
	return in, &calls
}

func TestInstallNpm(t *testing.T) {
	in, calls := fakeInstaller(t, "tsls/node_modules/.bin/typescript-language-server.cmd")
	r := Recipe{Kind: "npm", Name: "tsls", Package: "typescript-language-server", Version: "6.1.0", Extra: []string{"typescript@6.0.3"}, Bin: "typescript-language-server"}
	bin, err := in.Install(context.Background(), r, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(in.Root, "tsls")
	c := (*calls)[0]
	if !strings.HasSuffix(c.name, "npm.exe") || strings.Join(c.args, " ") != "install --prefix "+dir+" typescript-language-server@6.1.0 typescript@6.0.3" {
		t.Fatalf("npm call: %+v", c)
	}
	if bin != filepath.Join(dir, "node_modules", ".bin", "typescript-language-server.cmd") {
		t.Fatalf("bin = %s", bin)
	}
	if got, ok := in.Installed("tsls"); !ok || got != bin {
		t.Fatalf("Installed = %s %v", got, ok)
	}
}

func TestInstallGolang(t *testing.T) {
	in, calls := fakeInstaller(t, "gopls/bin/gopls.exe")
	r := Recipe{Kind: "golang", Name: "gopls", Package: "golang.org/x/tools/gopls", Version: "v0.24.0", Bin: "gopls"}
	bin, err := in.Install(context.Background(), r, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	c := (*calls)[0]
	gobin := "GOBIN=" + filepath.Join(in.Root, "gopls", "bin")
	if strings.Join(c.args, " ") != "install golang.org/x/tools/gopls@v0.24.0" || !contains(c.env, gobin) {
		t.Fatalf("go call: %+v (want env %s)", c, gobin)
	}
	if bin != filepath.Join(in.Root, "gopls", "bin", "gopls.exe") {
		t.Fatalf("bin = %s", bin)
	}
}

func TestInstallPypi(t *testing.T) {
	in, calls := fakeInstaller(t, "pylsp/venv/Scripts/pylsp.exe")
	r := Recipe{Kind: "pypi", Name: "pylsp", Package: "python-lsp-server", Version: "1.12.0", Bin: "pylsp"}
	bin, err := in.Install(context.Background(), r, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	venv := filepath.Join(in.Root, "pylsp", "venv")
	if len(*calls) != 2 ||
		strings.Join((*calls)[0].args, " ") != "-m venv "+venv ||
		(*calls)[1].name != filepath.Join(venv, "Scripts", "python.exe") ||
		strings.Join((*calls)[1].args, " ") != "-m pip install python-lsp-server==1.12.0" {
		t.Fatalf("pip calls: %+v", *calls)
	}
	if bin != filepath.Join(venv, "Scripts", "pylsp.exe") {
		t.Fatalf("bin = %s", bin)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	zw.Close()
	return buf.Bytes()
}

func tarGzBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg})
		tw.Write([]byte(content))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func gzBytes(content string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Write([]byte(content))
	gz.Close()
	return buf.Bytes()
}

func serve(t *testing.T, files map[string][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallGithubArchives(t *testing.T) {
	srv := serve(t, map[string][]byte{
		"/a.zip":    zipBytes(t, map[string]string{"bin/srv.exe": "zip-bin"}),
		"/b.tar.gz": tarGzBytes(t, map[string]string{"pkg/bin/srv": "tar-bin"}),
		"/c.gz":     gzBytes("gz-bin"),
		"/d.exe":    []byte("raw-bin"),
	})
	cases := []struct {
		name, file, extractTo, bin, want string
	}{
		{"zipsrv", "a.zip", "", "bin/srv.exe", "zip-bin"},
		{"tarsrv", "b.tar.gz", "libexec/", "libexec/pkg/bin/srv", "tar-bin"},
		{"gzsrv", "c.gz", "", "c", "gz-bin"},
		{"rawsrv", "d.exe", "", "d.exe", "raw-bin"},
	}
	for _, c := range cases {
		in, _ := fakeInstaller(t)
		in.HTTP = srv.Client()
		r := Recipe{Kind: "github", Name: c.name, Version: "1", URL: srv.URL + "/" + c.file, File: c.file, ExtractTo: c.extractTo, Bin: c.bin}
		bin, err := in.Install(context.Background(), r, &bytes.Buffer{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got, _ := os.ReadFile(bin); string(got) != c.want {
			t.Fatalf("%s: bin %s has %q", c.name, bin, got)
		}
		if c.file != "d.exe" {
			if _, err := os.Stat(filepath.Join(in.Root, c.name, c.file)); err == nil {
				t.Fatalf("%s: downloaded archive was not removed", c.name)
			}
		}
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	srv := serve(t, map[string][]byte{"/evil.zip": zipBytes(t, map[string]string{"../evil.txt": "x", "ok.exe": "y"})})
	in, _ := fakeInstaller(t)
	in.HTTP = srv.Client()
	r := Recipe{Kind: "github", Name: "evil", Version: "1", URL: srv.URL + "/evil.zip", File: "evil.zip", Bin: "ok.exe"}
	if _, err := in.Install(context.Background(), r, &bytes.Buffer{}); err == nil {
		t.Fatal("archive with ../ accepted")
	}
	if _, err := os.Stat(filepath.Join(in.Root, "evil.txt")); err == nil {
		t.Fatal("file written outside the install folder")
	}
	if _, ok := in.Installed("evil"); ok {
		t.Fatal("receipt written for a failed install")
	}
}

func TestFailedInstallLeavesNoReceipt(t *testing.T) {
	in, _ := fakeInstaller(t)
	in.Run = func(context.Context, string, []string, string, ...string) error { return errors.New("npm ERR! 404") }
	r := Recipe{Kind: "npm", Name: "x", Package: "x", Version: "1", Bin: "x"}
	if _, err := in.Install(context.Background(), r, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(in.Root, "x")); err == nil {
		t.Fatal("partial install folder left behind")
	}
}

func TestBinMissingAfterInstall(t *testing.T) {
	in, _ := fakeInstaller(t) // the fake npm creates nothing
	r := Recipe{Kind: "npm", Name: "x", Package: "x", Version: "1", Bin: "x"}
	if _, err := in.Install(context.Background(), r, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := in.Installed("x"); ok {
		t.Fatal("receipt written without a binary")
	}
}

func TestMissingPrerequisite(t *testing.T) {
	in, _ := fakeInstaller(t)
	in.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	for kind, tool := range map[string]string{"npm": "npm", "golang": "go", "pypi": "python"} {
		r := Recipe{Kind: kind, Name: "x", Package: "x", Version: "1", Bin: "x"}
		if _, err := in.Install(context.Background(), r, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tool) {
			t.Fatalf("%s: err = %v, want it to name %s", kind, err, tool)
		}
	}
}

func TestExtractRejectsReservedNamesOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("reserved device names exist only on Windows")
	}
	for _, name := range []string{"CON", "bin/NUL", "aux.txt"} {
		if _, err := safeJoin(t.TempDir(), name); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}
