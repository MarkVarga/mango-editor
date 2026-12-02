package install

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// Recipe is a package's install recipe resolved for one platform.
type Recipe struct {
	Kind    string   // "npm", "golang", "pypi" or "github"
	Name    string   // mason package name (install folder name)
	Package string   // npm package, Go module path, PyPI project or GitHub owner/repo
	Version string   // exact version from the registry
	Extra   []string // extra npm packages, e.g. typescript@6.0.3

	URL       string // github: download URL
	File      string // github: downloaded file name
	ExtractTo string // github: subfolder to extract into ("" = install root)

	// Bin is the executable: a command name for npm/golang/pypi, or a path
	// relative to the install folder for github.
	Bin string
}

type purl struct{ kind, path, version, subpath string }

func parsePURL(id string) (purl, error) {
	rest, ok := strings.CutPrefix(id, "pkg:")
	if !ok {
		return purl{}, fmt.Errorf("not a package URL: %q", id)
	}
	var p purl
	if i := strings.Index(rest, "#"); i >= 0 {
		rest, p.subpath = rest[:i], rest[i+1:]
	}
	if i := strings.Index(rest, "?"); i >= 0 {
		rest = rest[:i] // qualifiers are not used
	}
	kind, rest, ok := strings.Cut(rest, "/")
	if !ok {
		return purl{}, fmt.Errorf("bad package URL: %q", id)
	}
	at := strings.LastIndex(rest, "@")
	if at <= 0 {
		return purl{}, fmt.Errorf("package URL without version: %q", id)
	}
	path, err := url.PathUnescape(rest[:at])
	if err != nil {
		return purl{}, err
	}
	p.kind, p.path, p.version = kind, path, rest[at+1:]
	return p, nil
}

// ResolveRecipe turns a registry package into the recipe for goos/goarch,
// installing the executable named binName (a key of Package.Bin).
func ResolveRecipe(p Package, binName, goos, goarch string) (Recipe, error) {
	src, err := parsePURL(p.Source.ID)
	if err != nil {
		return Recipe{}, err
	}
	binSpec, ok := p.Bin[binName]
	if !ok {
		return Recipe{}, fmt.Errorf("%s has no executable named %s", p.Name, binName)
	}
	r := Recipe{Kind: src.kind, Name: p.Name, Package: src.path, Version: src.version}
	switch src.kind {
	case "npm", "golang", "pypi":
		name, ok := strings.CutPrefix(binSpec, src.kind+":")
		if !ok {
			return Recipe{}, fmt.Errorf("%s: unsupported executable %q", p.Name, binSpec)
		}
		r.Bin = name
		if src.kind == "npm" {
			r.Extra = p.Source.ExtraPackages
		}
		if src.kind == "golang" && src.subpath != "" {
			r.Package += "/" + src.subpath
		}
		return r, nil
	case "github":
		return resolveGithub(r, p, binSpec, goos, goarch)
	default:
		return Recipe{}, fmt.Errorf("can't install %s packages yet", src.kind)
	}
}

type asset struct {
	Target json.RawMessage `json:"target"`
	File   json.RawMessage `json:"file"`
	Bin    string          `json:"bin"`
}

func (a asset) targets() []string {
	var one string
	if json.Unmarshal(a.Target, &one) == nil {
		return []string{one}
	}
	var many []string
	json.Unmarshal(a.Target, &many)
	return many
}

// platformTargets lists mason target names for a platform, most specific first.
func platformTargets(goos, goarch string) []string {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64", "386": "x86"}[goarch]
	switch goos {
	case "windows":
		return []string{"win_" + arch, "win"}
	case "linux":
		return []string{"linux_" + arch + "_gnu", "linux_" + arch, "linux", "unix"}
	case "darwin":
		return []string{"darwin_" + arch, "darwin", "unix"}
	}
	return nil
}

func pickAsset(raw json.RawMessage, goos, goarch string) (asset, bool) {
	var assets []asset
	if json.Unmarshal(raw, &assets) != nil {
		var one asset
		if json.Unmarshal(raw, &one) != nil {
			return asset{}, false
		}
		assets = []asset{one}
	}
	for _, want := range platformTargets(goos, goarch) {
		for _, a := range assets {
			for _, t := range a.targets() {
				if t == want {
					return a, true
				}
			}
		}
	}
	return asset{}, false
}

func resolveGithub(r Recipe, p Package, binSpec, goos, goarch string) (Recipe, error) {
	a, ok := pickAsset(p.Source.Asset, goos, goarch)
	if !ok {
		return Recipe{}, fmt.Errorf("%s has no download for %s/%s", p.Name, goos, goarch)
	}
	var file string
	if json.Unmarshal(a.File, &file) != nil {
		return Recipe{}, fmt.Errorf("%s: multi-file downloads are not supported yet", p.Name)
	}
	file, err := render(file, r.Version, "")
	if err != nil {
		return Recipe{}, fmt.Errorf("%s: %w", p.Name, err)
	}
	if name, dest, ok := strings.Cut(file, ":"); ok {
		file, r.ExtractTo = name, dest
	}
	r.File = file
	r.URL = "https://github.com/" + r.Package + "/releases/download/" + r.Version + "/" + file

	if binSpec == "{{source.asset.bin}}" {
		binSpec = a.Bin // which may itself carry a prefix such as exec:
	}
	switch {
	case strings.HasPrefix(binSpec, "exec:"):
		r.Bin = strings.TrimPrefix(binSpec, "exec:")
	case regexp.MustCompile(`^[a-z-]+:`).MatchString(binSpec):
		return Recipe{}, fmt.Errorf("%s: unsupported executable %q", p.Name, binSpec)
	default:
		r.Bin = binSpec
	}
	if r.Bin, err = render(r.Bin, r.Version, r.File); err != nil {
		return Recipe{}, fmt.Errorf("%s: %w", p.Name, err)
	}
	if r.Bin == "" {
		return Recipe{}, fmt.Errorf("%s: no executable path for %s/%s", p.Name, goos, goarch)
	}
	// Registry paths must stay inside the install folder.
	if !filepath.IsLocal(filepath.FromSlash(r.Bin)) {
		return Recipe{}, fmt.Errorf("%s: executable path %q leaves the install folder", p.Name, r.Bin)
	}
	if d := strings.TrimSuffix(r.ExtractTo, "/"); d != "" && !filepath.IsLocal(filepath.FromSlash(d)) {
		return Recipe{}, fmt.Errorf("%s: unpack folder %q leaves the install folder", p.Name, r.ExtractTo)
	}
	return r, nil
}

var templateExpr = regexp.MustCompile(`\{\{\s*(.*?)\s*\}\}`)

// render substitutes {{version}}, {{ version | strip_prefix "v" }} and (when
// assetFile is known) {{source.asset.file}}. Any
// other template is an error: a guessed URL could download the wrong thing.
func render(s, version, assetFile string) (string, error) {
	var bad error
	out := templateExpr.ReplaceAllStringFunc(s, func(m string) string {
		expr := templateExpr.FindStringSubmatch(m)[1]
		switch {
		case expr == "version":
			return version
		case expr == "source.asset.file" && assetFile != "":
			return assetFile
		case regexp.MustCompile(`^version\s*\|\s*strip_prefix\s+"v"$`).MatchString(expr):
			return strings.TrimPrefix(version, "v")
		}
		bad = fmt.Errorf("unsupported template %q", m)
		return m
	})
	return out, bad
}
