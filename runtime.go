package main

import (
	"archive/tar"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
)

//go:embed runtime/runtime.tar.zst
var runtimeArchive []byte

//go:embed runtime/runtime.tar.zst.sha256
var runtimeSum string

//go:embed runtime/VERSION
var firebirdVersion string

func init() {
	runtimeSum = strings.TrimSpace(runtimeSum)
	firebirdVersion = strings.TrimSpace(firebirdVersion)
}

// cacheBase is minibird's cache directory (MINIBIRD_CACHE, or "minibird" in
// the user cache directory), created if needed.
func cacheBase() (string, error) {
	base := os.Getenv("MINIBIRD_CACHE")
	if base == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(cache, "minibird")
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	return realPath(base)
}

// runtimeDir returns the directory holding the extracted Firebird files,
// extracting the embedded archive on first use. Each archive gets its own
// directory, so binaries of different versions don't share one.
func runtimeDir() (string, error) {
	base, err := cacheBase()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, firebirdVersion+"-"+runtimeSum[:12])
	if _, err := os.Stat(filepath.Join(dir, ".complete")); err == nil {
		return dir, nil
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(base, ".extract-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := extract(tmp); err != nil {
		return "", fmt.Errorf("extracting Firebird runtime: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".complete"), nil, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		// Another process may have finished first.
		if _, statErr := os.Stat(filepath.Join(dir, ".complete")); statErr == nil {
			return dir, nil
		}
		return "", err
	}
	return dir, nil
}

func extract(dst string) error {
	zr, err := zstd.NewReader(bytes.NewReader(runtimeArchive))
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(hdr.Name)
		if filepath.IsAbs(name) || strings.HasPrefix(name, "..") {
			return fmt.Errorf("bad path in archive: %s", hdr.Name)
		}
		path := filepath.Join(dst, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.Symlink(hdr.Linkname, path); err != nil {
				return err
			}
		case tar.TypeReg:
			f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}
