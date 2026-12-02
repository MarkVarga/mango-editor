package lsp

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// PathToURI turns an absolute path into a file:// URI.
func PathToURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x -> /C:/x
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// URIToPath turns a file:// URI into a local path. Percent-encoded drive
// colons (file:///c%3A/...) are decoded.
func URIToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

// Canonical returns the absolute path with symlinks resolved and, on Windows,
// 8.3 short names (C:\Users\MARK~1.VAR) expanded to long names. Servers such
// as gopls only see long names, so every path sent to them goes through here.
// Paths that don't exist come back as plain absolute paths.
func Canonical(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// SamePath reports whether a and b name the same file (case-insensitive on
// Windows and macOS, whose default file systems ignore case).
func SamePath(a, b string) bool {
	return samePathRule(runtime.GOOS, Canonical(a), Canonical(b))
}

// PathKey is a map key for path: equal for every spelling SamePath accepts
// (canonical, and lower-cased where the file system ignores case). It costs a
// file system round trip, so callers canonicalize each distinct path once.
func PathKey(path string) string { return pathKeyRule(runtime.GOOS, Canonical(path)) }

func pathKeyRule(goos, canonical string) string {
	if goos == "windows" || goos == "darwin" {
		return strings.ToLower(canonical)
	}
	return canonical
}

func samePathRule(goos, a, b string) bool {
	if goos == "windows" || goos == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
