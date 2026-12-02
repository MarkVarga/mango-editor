package install

import (
	"encoding/json"
	"strings"
	"testing"
)

func embedded(t *testing.T) map[string]Package {
	t.Helper()
	pkgs, err := parseRegistryZip(embeddedRegistry)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Package{}
	for _, p := range pkgs {
		byName[p.Name] = p
	}
	return byName
}

func version(p Package) string { return p.Source.ID[strings.LastIndex(p.Source.ID, "@")+1:] }

func TestRecipeGolang(t *testing.T) {
	p := embedded(t)["gopls"]
	r, err := ResolveRecipe(p, "gopls", "windows", "amd64")
	if err != nil || r.Kind != "golang" || r.Package != "golang.org/x/tools/gopls" || r.Version != version(p) || r.Bin != "gopls" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestRecipeNpmWithExtraPackages(t *testing.T) {
	p := embedded(t)["typescript-language-server"]
	r, err := ResolveRecipe(p, "typescript-language-server", "windows", "amd64")
	if err != nil || r.Kind != "npm" || r.Package != "typescript-language-server" || len(r.Extra) != 1 || !strings.HasPrefix(r.Extra[0], "typescript@") {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = ResolveRecipe(embedded(t)["pyright"], "pyright-langserver", "windows", "amd64")
	if err != nil || r.Bin != "pyright-langserver" {
		t.Fatalf("pyright: %+v %v", r, err)
	}
}

func TestRecipeGithubZipWindows(t *testing.T) {
	p := embedded(t)["rust-analyzer"]
	r, err := ResolveRecipe(p, "rust-analyzer", "windows", "amd64")
	want := "https://github.com/rust-lang/rust-analyzer/releases/download/" + version(p) + "/rust-analyzer-x86_64-pc-windows-msvc.zip"
	if err != nil || r.Kind != "github" || r.URL != want || r.Bin != "rust-analyzer.exe" || r.ExtractTo != "" {
		t.Fatalf("%+v %v\nwant URL %s", r, err, want)
	}
}

func TestRecipeGithubTemplatesSubstituted(t *testing.T) {
	p := embedded(t)["lua-language-server"]
	r, err := ResolveRecipe(p, "lua-language-server", "windows", "amd64")
	if err != nil || strings.Contains(r.URL, "{{") || !strings.Contains(r.URL, version(p)) || r.Bin != "bin/lua-language-server.exe" {
		t.Fatalf("lua: %+v %v", r, err)
	}
	p = embedded(t)["clangd"]
	r, err = ResolveRecipe(p, "clangd", "windows", "amd64")
	if err != nil || r.Bin != "clangd_"+version(p)+"/bin/clangd.exe" {
		t.Fatalf("clangd: %+v %v", r, err)
	}
}

func TestRecipeGithubExtractToAndLinuxTarget(t *testing.T) {
	r, err := ResolveRecipe(embedded(t)["lua-language-server"], "lua-language-server", "linux", "amd64")
	if err != nil || r.ExtractTo != "libexec/" || r.Bin != "libexec/bin/lua-language-server" || strings.Contains(r.File, ":") {
		t.Fatalf("lua linux: %+v %v", r, err)
	}
	r, err = ResolveRecipe(embedded(t)["rust-analyzer"], "rust-analyzer", "linux", "amd64")
	if err != nil || !strings.HasSuffix(r.URL, "x86_64-unknown-linux-gnu.gz") {
		t.Fatalf("rust-analyzer linux: %+v %v", r, err)
	}
}

func TestRecipeUnsupportedKind(t *testing.T) {
	for _, p := range embedded(t) {
		if strings.HasPrefix(p.Source.ID, "pkg:cargo/") {
			var bin string
			for b := range p.Bin {
				bin = b
			}
			if _, err := ResolveRecipe(p, bin, "windows", "amd64"); err == nil || !strings.Contains(err.Error(), "cargo") {
				t.Fatalf("%s: err %v, want an error naming cargo", p.Name, err)
			}
			return
		}
	}
	t.Skip("no cargo package in the snapshot")
}

func TestUnsupportedTemplateRefused(t *testing.T) {
	var p Package
	json.Unmarshal([]byte(`{"name":"x","source":{"id":"pkg:github/o/r@v1.2","asset":[{"target":"win_x64","file":"x-{{ version | weird }}.zip","bin":"x.exe"}]},"bin":{"x":"{{source.asset.bin}}"}}`), &p)
	if _, err := ResolveRecipe(p, "x", "windows", "amd64"); err == nil {
		t.Fatal("unknown template filter must be refused")
	}
	json.Unmarshal([]byte(`{"name":"x","source":{"id":"pkg:github/o/r@v1.2","asset":[{"target":"win_x64","file":"x-{{ version | strip_prefix \"v\" }}.zip","bin":"x.exe"}]},"bin":{"x":"{{source.asset.bin}}"}}`), &p)
	r, err := ResolveRecipe(p, "x", "windows", "amd64")
	if err != nil || !strings.HasSuffix(r.URL, "/v1.2/x-1.2.zip") {
		t.Fatalf("strip_prefix: %+v %v", r, err)
	}
}

func TestRecipeErrors(t *testing.T) {
	if _, err := ResolveRecipe(embedded(t)["gopls"], "not-a-bin", "windows", "amd64"); err == nil {
		t.Fatal("unknown bin must fail")
	}
	if _, err := ResolveRecipe(embedded(t)["rust-analyzer"], "rust-analyzer", "plan9", "386"); err == nil {
		t.Fatal("platform without an asset must fail")
	}
}

// Some single-file downloads name the binary after the downloaded file.
func TestAssetFileTemplateInBin(t *testing.T) {
	var p Package
	json.Unmarshal([]byte(`{"name":"x","source":{"id":"pkg:github/o/r@v2","asset":[{"target":"win_x64","file":"x-windows.exe","bin":"{{source.asset.file}}"}]},"bin":{"x":"{{source.asset.bin}}"}}`), &p)
	r, err := ResolveRecipe(p, "x", "windows", "amd64")
	if err != nil || r.Bin != "x-windows.exe" {
		t.Fatalf("%+v %v", r, err)
	}
}

// Paths that come from the registry must stay inside the install folder.
func TestRecipeRefusesPathsOutsideTheFolder(t *testing.T) {
	for _, tc := range []struct{ file, bin string }{
		{`x.zip:../../elsewhere/`, "x.exe"},
		{`x.zip`, "../outside.exe"},
		{`x.zip`, "/abs/x"},
	} {
		var p Package
		raw := `{"name":"x","source":{"id":"pkg:github/o/r@v1","asset":[{"target":"win_x64","file":` + strconvQuote(tc.file) + `,"bin":` + strconvQuote(tc.bin) + `}]},"bin":{"x":"{{source.asset.bin}}"}}`
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		if r, err := ResolveRecipe(p, "x", "windows", "amd64"); err == nil {
			t.Errorf("file %q bin %q accepted: %+v", tc.file, tc.bin, r)
		}
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }
