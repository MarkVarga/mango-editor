package install

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// extract unpacks archive into dest by its extension (.zip, .tar.gz/.tgz,
// .gz). It reports false for a file that isn't an archive (a raw binary),
// which stays where it was downloaded.
func extract(archive, dest string) (bool, error) {
	name := strings.ToLower(archive)
	switch {
	case strings.HasSuffix(name, ".zip"):
		return true, extractZip(archive, dest)
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return true, extractTarGz(archive, dest)
	case strings.HasSuffix(name, ".gz"):
		return true, gunzip(archive, filepath.Join(dest, strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))))
	case strings.HasSuffix(name, ".tar.xz"), strings.HasSuffix(name, ".tar.bz2"), strings.HasSuffix(name, ".7z"):
		return false, fmt.Errorf("%s archives are not supported yet", filepath.Ext(name))
	}
	return false, nil
}

// safeJoin joins an archive entry name to dest and refuses names that would
// land outside it (zip-slip).
func safeJoin(dest, name string) (string, error) {
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return "", fmt.Errorf("archive entry %q has an absolute path", name)
	}
	// IsLocal also rejects Windows device names (CON, NUL, COM1...).
	clean := strings.TrimSuffix(filepath.FromSlash(name), string(filepath.Separator))
	if clean != "" && !filepath.IsLocal(clean) {
		return "", fmt.Errorf("archive entry %q is not a plain relative path", name)
	}
	if runtime.GOOS == "windows" {
		for _, seg := range strings.Split(filepath.ToSlash(clean), "/") {
			if isWindowsReservedName(seg) {
				return "", fmt.Errorf("archive entry %q uses a Windows reserved device name", name)
			}
		}
	}
	target := filepath.Join(dest, filepath.FromSlash(name))
	rel, err := filepath.Rel(dest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q points outside the install folder", name)
	}
	return target, nil
}

func isWindowsReservedName(seg string) bool {
	if seg == "" {
		return false
	}
	base := seg
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func writeFile(target string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func extractZip(archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File { // validate every name before writing anything
		if _, err := safeJoin(dest, f.Name); err != nil {
			return err
		}
	}
	for _, f := range zr.File {
		target, _ := safeJoin(dest, f.Name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue // links could point anywhere; servers don't need them to start
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeFile(target, rc, f.Mode().Perm())
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractTarGz(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(dest, h.Name)
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeFile(target, tr, os.FileMode(h.Mode).Perm()); err != nil {
				return err
			}
		}
		// symlinks and other entry types are skipped
	}
}

func gunzip(archive, target string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	return writeFile(target, gz, 0o755)
}
