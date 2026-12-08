package install

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MarkVarga/mango-editor/internal/proc"
)

// DownloadTimeout bounds one server download.
const DownloadTimeout = 5 * time.Minute

// Runner runs an external tool (npm, go, python) in dir with extra env.
type Runner func(ctx context.Context, dir string, env []string, name string, args ...string) error

// Installer installs recipes into Root/<package name>/.
type Installer struct {
	Root     string
	HTTP     *http.Client
	Run      Runner
	LookPath func(string) (string, error)
	GOOS     string // decides .cmd/.exe names; defaults to runtime.GOOS
}

// DefaultRoot is <user cache dir>/mango/servers.
func DefaultRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "mango", "servers"), nil
}

// New returns an Installer that runs real tools, logging their output to log.
func New(root string, log io.Writer) *Installer {
	return &Installer{
		Root:     root,
		HTTP:     &http.Client{Timeout: DownloadTimeout},
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, dir string, env []string, name string, args ...string) error {
			fmt.Fprintf(log, "> %s %s\n", name, strings.Join(args, " "))
			cmd := proc.CommandContext(ctx, name, args...) // cancelling stops npm.cmd's node.exe too
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), env...)
			cmd.Stdout, cmd.Stderr = log, log
			return cmd.Run()
		},
	}
}

type receipt struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Dir     string `json:"dir"` // the install folder inside Root/<name>
	Bin     string `json:"bin"` // relative to Dir
}

const receiptName = "receipt.json"

func (in *Installer) goos() string {
	if in.GOOS != "" {
		return in.GOOS
	}
	return runtime.GOOS
}

// Installed returns the executable of a finished install of package name.
func (in *Installer) Installed(name string) (string, bool) {
	base := filepath.Join(in.Root, name)
	data, err := os.ReadFile(filepath.Join(base, receiptName))
	if err != nil {
		return "", false
	}
	var rc receipt
	if json.Unmarshal(data, &rc) != nil || rc.Bin == "" || !filepath.IsLocal(rc.Dir) {
		return "", false
	}
	bin := filepath.Join(base, rc.Dir, filepath.FromSlash(rc.Bin))
	if _, err := os.Stat(bin); err != nil {
		return "", false
	}
	return bin, true
}

// Install installs r into a new folder Root/<name>/<version>-<random>/ and
// returns the path of its executable. A failed install removes its folder.
// receipt.json, which marks the finished install, is replaced atomically, so
// a server running from an older folder keeps working and two Mango windows
// installing at once both end with a valid install. Previous folders are
// kept: a server may still run from one (on Windows a half-deleted folder
// breaks it), and reinstalls are rare.
func (in *Installer) Install(ctx context.Context, r Recipe, log io.Writer) (bin string, err error) {
	base := filepath.Join(in.Root, r.Name)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, folderSafe(r.Version)+"-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	var rel string
	switch r.Kind {
	case "npm":
		rel, err = in.installNpm(ctx, dir, r)
	case "golang":
		rel, err = in.installGolang(ctx, dir, r)
	case "pypi":
		rel, err = in.installPypi(ctx, dir, r)
	case "github":
		rel, err = in.installGithub(ctx, dir, r, log)
	default:
		err = fmt.Errorf("can't install %s packages yet", r.Kind)
	}
	if err != nil {
		return "", err
	}
	bin = filepath.Join(dir, filepath.FromSlash(rel))
	if _, err = os.Stat(bin); err != nil {
		return "", fmt.Errorf("%s installed but %s not found", r.Name, rel)
	}
	if r.Kind == "github" && in.goos() != "windows" {
		os.Chmod(bin, 0o755)
	}
	data, _ := json.MarshalIndent(receipt{Name: r.Name, Kind: r.Kind, Version: r.Version, Dir: filepath.Base(dir), Bin: rel}, "", "  ")
	if err = writeAtomic(filepath.Join(base, receiptName), data); err != nil {
		return "", err
	}
	return bin, nil
}

// writeAtomic replaces path via a temporary file and a rename.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	// On Windows the replace fails briefly while another process has the
	// target open (another Mango window reading or replacing it): retry.
	var renameErr error
	for i := 0; i < 20; i++ {
		if renameErr = os.Rename(tmp.Name(), path); renameErr == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Remove(tmp.Name())
	return renameErr
}

// folderSafe keeps a version string usable as part of a folder name.
func folderSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

func (in *Installer) tool(name, pkg, why string) (string, error) {
	p, err := in.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s needs %s (%s), which is not installed", pkg, name, why)
	}
	return p, nil
}

func (in *Installer) installNpm(ctx context.Context, dir string, r Recipe) (string, error) {
	npm, err := in.tool("npm", r.Name, "Node.js")
	if err != nil {
		return "", err
	}
	args := append([]string{"install", "--prefix", dir, r.Package + "@" + r.Version}, r.Extra...)
	if err := in.Run(ctx, dir, nil, npm, args...); err != nil {
		return "", fmt.Errorf("npm install %s: %w", r.Package, err)
	}
	bin := "node_modules/.bin/" + r.Bin
	if in.goos() == "windows" {
		bin += ".cmd"
	}
	return bin, nil
}

func (in *Installer) installGolang(ctx context.Context, dir string, r Recipe) (string, error) {
	gotool, err := in.tool("go", r.Name, "the Go toolchain")
	if err != nil {
		return "", err
	}
	env := []string{"GOBIN=" + filepath.Join(dir, "bin")}
	if err := in.Run(ctx, dir, env, gotool, "install", r.Package+"@"+r.Version); err != nil {
		return "", fmt.Errorf("go install %s: %w", r.Package, err)
	}
	return "bin/" + r.Bin + in.exe(), nil
}

func (in *Installer) exe() string {
	if in.goos() == "windows" {
		return ".exe"
	}
	return ""
}

func (in *Installer) installGithub(ctx context.Context, dir string, r Recipe, log io.Writer) (string, error) {
	fmt.Fprintf(log, "> GET %s\n", r.URL)
	archive := filepath.Join(dir, filepath.Base(r.File))
	if err := in.download(ctx, r.URL, archive); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, filepath.FromSlash(r.ExtractTo))
	extracted, err := extract(archive, dest)
	if err != nil {
		return "", fmt.Errorf("unpacking %s: %w", r.File, err)
	}
	if extracted {
		os.Remove(archive)
	}
	return r.Bin, nil
}

func (in *Installer) download(ctx context.Context, url, to string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := in.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return fmt.Errorf("download %s: %w", url, err)
	}
	return f.Close()
}

func (in *Installer) installPypi(ctx context.Context, dir string, r Recipe) (string, error) {
	python, pre, err := in.findPython(ctx, dir, r.Name)
	if err != nil {
		return "", err
	}
	venv := filepath.Join(dir, "venv")
	if err := in.Run(ctx, dir, nil, python, append(pre, "-m", "venv", venv)...); err != nil {
		return "", fmt.Errorf("python -m venv: %w", err)
	}
	scripts := "bin"
	if in.goos() == "windows" {
		scripts = "Scripts"
	}
	vpython := filepath.Join(venv, scripts, "python"+in.exe())
	if err := in.Run(ctx, dir, nil, vpython, "-m", "pip", "install", r.Package+"=="+r.Version); err != nil {
		return "", fmt.Errorf("pip install %s: %w", r.Package, err)
	}
	return "venv/" + scripts + "/" + r.Bin + in.exe(), nil
}

// findPython returns a Python 3 interpreter and the arguments that select
// it. Candidates are tried in the usual order per OS, and each must really
// run as Python 3: Windows ships a python.exe placeholder that only opens the
// Microsoft Store, and on some systems python is Python 2.
func (in *Installer) findPython(ctx context.Context, dir, pkg string) (string, []string, error) {
	candidates := [][]string{{"python3"}, {"python"}}
	if in.goos() == "windows" {
		candidates = [][]string{{"python"}, {"py", "-3"}, {"python3"}}
	}
	for _, c := range candidates {
		exe, err := in.LookPath(c[0])
		if err != nil {
			continue
		}
		pre := c[1:]
		check := append(append([]string(nil), pre...), "-c", "import sys; sys.exit(0 if sys.version_info[0] == 3 else 1)")
		if in.Run(ctx, dir, nil, exe, check...) == nil {
			return exe, pre, nil
		}
	}
	return "", nil, fmt.Errorf("%s needs python3 (Python 3), which is not installed", pkg)
}
