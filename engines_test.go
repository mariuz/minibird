package main

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// fakeRuntime is a runtime archive with the given files (name: contents).
func fakeRuntime(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		io.WriteString(tw, body)
	}
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

// fakeEngineRelease serves release firebird-<version> with archive as this
// platform's runtime and sums as its SHA256SUMS.
func fakeEngineRelease(t *testing.T, e engine, archive []byte, sums string) {
	t.Helper()
	prefix := "/download/" + e.tag() + "/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case prefix + "SHA256SUMS":
			io.WriteString(w, sums)
		case prefix + runtimeAsset():
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MINIBIRD_RELEASES_URL", srv.URL)
	t.Setenv("MINIBIRD_CACHE", t.TempDir())
}

func TestFetchEngine(t *testing.T) {
	e := engine{Version: "4.0.6.3221", Platforms: []string{platform()}}
	archive := fakeRuntime(t, map[string]string{"security4.fdb": "x", "bin/isql": "#!"})
	fakeEngineRelease(t, e, archive, sha256Hex(archive)+"  "+runtimeAsset()+"\n")
	var log strings.Builder
	dir, err := fetchEngine(context.Background(), e, "", &log)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseRuntime(dir)
	if want := e.Version + "-" + sha256Hex(archive)[:12]; filepath.Base(dir) != want {
		t.Errorf("dir %s, want %s", dir, want)
	}
	if !fileExists(filepath.Join(dir, "bin", "isql")) || !strings.Contains(log.String(), "Downloading Firebird 4.0.6.3221") {
		t.Errorf("not extracted, or no note: %s", log.String())
	}
	if got := newestFetched(e); got != dir {
		t.Errorf("newestFetched = %q, want %q", got, dir)
	}
	if kept := keptEngines(); kept[filepath.Base(dir)].Version != e.Version {
		t.Errorf("prune would not keep %s: %v", dir, kept)
	}
}

func TestFetchEngineRefuses(t *testing.T) {
	e := engine{Version: "4.0.6.3221", Platforms: []string{platform()}}
	good := fakeRuntime(t, map[string]string{"security4.fdb": "x"})
	five := fakeRuntime(t, map[string]string{"security5.fdb": "x"})
	for _, c := range []struct {
		name, sums string
		archive    []byte
		want       string
	}{
		{"checksum", strings.Repeat("0", 64) + "  " + runtimeAsset(), good, "checksum mismatch"},
		{"no sums entry", strings.Repeat("0", 64) + "  other.tar.zst", good, "has no " + runtimeAsset()},
		{"wrong engine", sha256Hex(five) + "  " + runtimeAsset(), five, "is Firebird 5, not Firebird 4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeEngineRelease(t, e, c.archive, c.sums)
			_, err := fetchEngine(context.Background(), e, "", io.Discard)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error with %q", err, c.want)
			}
			if newestFetched(e) != "" {
				t.Error("a refused archive was kept")
			}
		})
	}
}

func TestEngineFor(t *testing.T) {
	if _, builtin, err := engineFor(0); !builtin || err != nil {
		t.Errorf("0: builtin %v, %v", builtin, err)
	}
	if _, builtin, err := engineFor(builtinMajor()); !builtin || err != nil {
		t.Errorf("%d: builtin %v, %v", builtinMajor(), builtin, err)
	}
	if _, _, err := engineFor(3); err == nil || !strings.Contains(err.Error(), "can download Firebird 4") {
		t.Errorf("3: %v", err)
	}
	e, _, err := engineFor(4)
	if e.here() && err != nil || !e.here() && (err == nil || !strings.Contains(err.Error(), "no release for")) {
		t.Errorf("4 on %s: %v", platform(), err)
	}
}

func TestMirrorDir(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "plugins")
	os.MkdirAll(filepath.Join(src, "udr"), 0o755)
	os.WriteFile(filepath.Join(src, "libEngine13.so"), []byte("engine"), 0o755)
	os.WriteFile(filepath.Join(src, "udr", "x.so"), []byte("udr"), 0o644)
	// Over a link to src (the layout before): src must survive.
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.Symlink(src, dst); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	for i := 0; i < 2; i++ {
		if err := mirrorDir(src, dst); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Lstat(dst)
	if err != nil || !info.IsDir() {
		t.Fatalf("%s is not a real directory: %v", dst, err)
	}
	if !fileExists(filepath.Join(src, "libEngine13.so")) {
		t.Fatal("replacing the link deleted the files it pointed to")
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "udr", "x.so")); string(b) != "udr" {
		t.Errorf("udr/x.so = %q", b)
	}
}

func TestEngineRuntimeExisting(t *testing.T) {
	t.Setenv("MINIBIRD_CACHE", t.TempDir())
	// Before the cache is removed: Windows can't delete a locked file.
	t.Cleanup(func() {
		for dir := range heldRuntimes {
			releaseRuntime(dir)
		}
	})
	// A database from a Firebird with no download (Firebird 5 under a
	// Firebird 6 minibird, or a newer one): the built-in engine, so the ODS
	// check can ask for upgrade-db.
	for _, v := range []string{"3.0.12.33787", "99.0.0.1"} {
		_, full, err := engineRuntime(v, true)
		if err != nil || full != firebirdVersion {
			t.Errorf("existing %s: %s, %v; want the built-in engine", v, full, err)
		}
		if _, _, err := engineRuntime(v, false); err == nil {
			t.Errorf("new %s: no error", v)
		}
	}
	// A known engine with no release here stays an error.
	saved := engines[4]
	defer func() { engines[4] = saved }()
	engines[4] = engine{Version: saved.Version, Platforms: []string{"nowhere"}}
	if _, _, err := engineRuntime(saved.Version, true); err == nil || !strings.Contains(err.Error(), "no release for") {
		t.Errorf("Firebird 4 here without a release: %v", err)
	}
}
