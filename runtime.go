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
	"time"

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
	dir := filepath.Join(base, runtimeName())
	complete := filepath.Join(dir, ".complete")
	if fileExists(complete) {
		holdRuntime(dir)
		// "prune" may have removed it meanwhile; then extract it again.
		if fileExists(complete) {
			return dir, nil
		}
		releaseRuntime()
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
			holdRuntime(dir)
			return dir, nil
		}
		return "", err
	}
	holdRuntime(dir)
	return dir, nil
}

// runtimeName is this binary's directory in the cache: the Firebird version
// and the start of the archive's checksum.
func runtimeName() string { return firebirdVersion + "-" + runtimeSum[:12] }

// inUseFile, in a runtime directory, carries a shared lock from every
// minibird process using that runtime (servers included, as serve and run
// live as long as their server), so "prune" can tell it's in use.
const inUseFile = ".inuse"

var heldRuntime *os.File

// holdRuntime takes the shared lock on dir's in-use file for the rest of
// this process, waiting up to 10 s while a "prune" holds it. It's best
// effort: a cache minibird can't write to still works, it just can't be
// guarded.
func holdRuntime(dir string) {
	if heldRuntime != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, inUseFile), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		err = lockFileShared(f)
		if !errors.Is(err, errInUse) || time.Now().After(deadline) {
			break
		}
	}
	if err != nil {
		f.Close()
		return
	}
	heldRuntime = f
}

func releaseRuntime() {
	if heldRuntime != nil {
		heldRuntime.Close()
		heldRuntime = nil
	}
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
