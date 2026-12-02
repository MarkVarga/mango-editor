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

// DefaultRoot is <user cache dir>/vsgo/servers.
func DefaultRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "vsgo", "servers"), nil
}

// New returns an Installer that runs real tools, logging their output to log.
func New(root string, log io.Writer) *Installer {
	return &Installer{
		Root:     root,
		HTTP:     &http.Client{Timeout: DownloadTimeout},
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, dir string, env []string, name string, args ...string) error {
			fmt.Fprintf(log, "> %s %s\n", name, strings.Join(args, " "))
			cmd := exec.CommandContext(ctx, name, args...)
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
	Bin     string `json:"bin"` // relative to the install folder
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
	dir := filepath.Join(in.Root, name)
	data, err := os.ReadFile(filepath.Join(dir, receiptName))
	if err != nil {
		return "", false
	}
	var rc receipt
	if json.Unmarshal(data, &rc) != nil || rc.Bin == "" {
		return "", false
	}
	bin := filepath.Join(dir, filepath.FromSlash(rc.Bin))
	if _, err := os.Stat(bin); err != nil {
		return "", false
	}
	return bin, true
}

// Install installs r and returns the path of its executable. The folder is
// replaced; on failure it is removed, and the receipt (which marks a
// finished install) is written last.
func (in *Installer) Install(ctx context.Context, r Recipe, log io.Writer) (bin string, err error) {
	dir := filepath.Join(in.Root, r.Name)
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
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
	data, _ := json.MarshalIndent(receipt{Name: r.Name, Kind: r.Kind, Version: r.Version, Bin: rel}, "", "  ")
	if err = os.WriteFile(filepath.Join(dir, receiptName), data, 0o644); err != nil {
		return "", err
	}
	return bin, nil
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

func (in *Installer) installPypi(ctx context.Context, dir string, r Recipe) (string, error) {
	python, err := in.tool("python", r.Name, "Python 3")
	if err != nil {
		return "", err
	}
	venv := filepath.Join(dir, "venv")
	if err := in.Run(ctx, dir, nil, python, "-m", "venv", venv); err != nil {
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
