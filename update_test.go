package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.3.0", "v0.2.0", true},
		{"v0.10.0", "v0.9.9", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.3.0", "v0.3.0", false},
		{"v0.2.9", "v0.3.0", false},
		{"0.3.1", "v0.3.0", true},
		{"v0.3.0", "dev", false},
		{"dev", "v0.3.0", false},
		{"v0.3", "v0.2.0", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// fakeReleases serves a release tag whose binary for this platform is body.
func fakeReleases(t *testing.T, tag, body, sum string) {
	t.Helper()
	name := assetName()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
		case "/releases/download/" + tag + "/" + name:
			io.WriteString(w, body)
		case "/releases/download/" + tag + "/SHA256SUMS":
			if sum == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, "%s  minibird-other\n%s  %s\n", strings.Repeat("0", 64), sum, name)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MINIBIRD_RELEASES_URL", srv.URL+"/releases")
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// A shell script stands in for the downloaded binary.
const fakeBinary = "#!/bin/sh\necho \"minibird v9.9.9, Firebird 5.0.4\"\n"

func TestLatestTag(t *testing.T) {
	fakeReleases(t, "v9.9.9", fakeBinary, "")
	tag, err := latestTag(context.Background())
	if err != nil || tag != "v9.9.9" {
		t.Fatalf("latestTag = %q, %v", tag, err)
	}
}

func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	fakeReleases(t, "v9.9.9", fakeBinary, sha(fakeBinary))
	exe := filepath.Join(t.TempDir(), "minibird")
	os.WriteFile(exe, []byte("old"), 0o755)
	var log strings.Builder
	if err := install(context.Background(), "v9.9.9", exe, &log); err != nil {
		t.Fatalf("install: %v\n%s", err, log.String())
	}
	if data, _ := os.ReadFile(exe); string(data) != fakeBinary {
		t.Fatalf("exe not replaced: %q", data)
	}
	if !strings.Contains(log.String(), "Updated") {
		t.Errorf("log: %s", log.String())
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
		t.Errorf("left files behind: %v", entries)
	}
}

func TestInstallRejectsBadChecksum(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	fakeReleases(t, "v9.9.9", fakeBinary, sha("something else"))
	exe := filepath.Join(t.TempDir(), "minibird")
	os.WriteFile(exe, []byte("old"), 0o755)
	err := install(context.Background(), "v9.9.9", exe, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want a checksum mismatch, got %v", err)
	}
	if data, _ := os.ReadFile(exe); string(data) != "old" {
		t.Fatalf("exe changed: %q", data)
	}
}

func TestInstallRejectsWrongVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	fakeReleases(t, "v9.9.9", "#!/bin/sh\necho minibird v1.0.0\n", "")
	exe := filepath.Join(t.TempDir(), "minibird")
	os.WriteFile(exe, []byte("old"), 0o755)
	if err := install(context.Background(), "v9.9.9", exe, io.Discard); err == nil {
		t.Fatal("installed a binary that reports another version")
	}
}
