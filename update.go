package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Releases are GitHub releases: <releasesURL>/latest redirects to the
// newest one's tag, and <releasesURL>/download/<tag>/<file> are its files.
const defaultReleasesURL = "https://github.com/mariuz/minibird/releases"

const checkInterval = 24 * time.Hour

func releasesURL() string {
	if u := os.Getenv("MINIBIRD_RELEASES_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return defaultReleasesURL
}

// assetName is this platform's file in a release.
func assetName() string {
	osName := runtime.GOOS
	if osName == "darwin" {
		osName = "macos"
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	name := "minibird-" + osName + "-" + arch
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// parseVersion reads "v1.2.3" (or "1.2.3"); ok is false for anything else,
// such as "dev".
func parseVersion(v string) (parts [3]int, ok bool) {
	fields := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// newer reports whether version a is newer than b.
func newer(a, b string) bool {
	pa, okA := parseVersion(a)
	pb, okB := parseVersion(b)
	if !okA || !okB {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// latestTag asks GitHub which release is the latest, from the redirect of
// <releases>/latest (no API token or rate-limited API call needed).
func latestTag(ctx context.Context) (string, error) {
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL()+"/latest", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	i := strings.LastIndex(loc, "/tag/")
	if i < 0 {
		return "", fmt.Errorf("no latest release found (%s)", resp.Status)
	}
	tag := loc[i+len("/tag/"):]
	if _, ok := parseVersion(tag); !ok {
		return "", fmt.Errorf("latest release has an unexpected tag %q", tag)
	}
	return tag, nil
}

// fetch downloads url to w; a 404 is errNotFound.
func fetch(ctx context.Context, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

var errNotFound = errors.New("not found")

// expectedSum reads the checksum of name from a release's SHA256SUMS
// ("" when the release has none).
func expectedSum(ctx context.Context, tag, name string) (string, error) {
	var buf strings.Builder
	err := fetch(ctx, releasesURL()+"/download/"+tag+"/SHA256SUMS", &buf)
	if errors.Is(err, errNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sc := bufio.NewScanner(strings.NewReader(buf.String()))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS of %s has no %s", tag, name)
}

// selfPath is the running executable, links resolved.
func selfPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// homebrew reports whether this binary was installed by Homebrew, which
// keeps it in its Cellar and upgrades it itself ("brew upgrade minibird").
func homebrew() bool {
	exe, err := selfPath()
	return err == nil && strings.Contains(filepath.ToSlash(exe), "/Cellar/minibird/")
}

// upgradeHint is the command that installs a newer release.
func upgradeHint() string {
	if homebrew() {
		return "brew upgrade minibird"
	}
	return "minibird update"
}

var errHomebrew = errors.New(`this minibird was installed with Homebrew: run "brew upgrade minibird"`)

// installSelf replaces the running executable with release tag.
func installSelf(ctx context.Context, tag string, log io.Writer) error {
	if homebrew() {
		return errHomebrew
	}
	exe, err := selfPath()
	if err != nil {
		return err
	}
	return install(ctx, tag, exe, log)
}

// install downloads release tag and puts it at exe, after checking its
// checksum and that it runs.
func install(ctx context.Context, tag, exe string, log io.Writer) error {
	name := assetName()
	want, err := expectedSum(ctx, tag, name)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".minibird-update-*")
	if err != nil {
		return fmt.Errorf("can't write next to %s (%w); reinstall it, or run the update with the rights to change it", exe, err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	fmt.Fprintf(log, "Downloading minibird %s (%s)\n", tag, name)
	h := sha256.New()
	err = fetch(ctx, releasesURL()+"/download/"+tag+"/"+name, io.MultiWriter(tmp, h))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, errNotFound) {
		return fmt.Errorf("release %s has no %s", tag, name)
	}
	if err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	switch {
	case want == "":
		fmt.Fprintf(log, "Release %s has no SHA256SUMS: not checked\n", tag)
	case got != want:
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", name, got, want)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, tmpPath, "version").Output()
	if err != nil || !strings.Contains(string(out), tag) {
		return fmt.Errorf("the downloaded binary doesn't run as %s (%v): %s", tag, err, strings.TrimSpace(string(out)))
	}
	if err := replaceExecutable(exe, tmpPath); err != nil {
		return err
	}
	fmt.Fprintf(log, "Updated %s to %s\n", exe, strings.TrimSpace(string(out)))
	return nil
}

// replaceExecutable puts the file next over exe. A running program can be
// renamed but not overwritten on Windows, so the old one is moved aside
// first (and removed by the next run).
func replaceExecutable(exe, next string) error {
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(next, exe); err != nil {
			os.Rename(old, exe)
			return err
		}
		return nil
	}
	return os.Rename(next, exe)
}

func cmdUpdate(args []string) (int, error) {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	check := fs.Bool("check", false, "only report whether a newer release exists")
	force := fs.Bool("force", false, "install the release even if it isn't newer")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	ctx := context.Background()
	tag := fs.Arg(0)
	if tag == "" {
		var err error
		if tag, err = latestTag(ctx); err != nil {
			return 1, err
		}
		saveCheck(tag)
	} else if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	isNewer := newer(tag, version)
	if *check {
		if isNewer {
			fmt.Printf("minibird %s is available (this is %s): run \"%s\"\n", tag, version, upgradeHint())
		} else {
			fmt.Printf("minibird %s is up to date (latest release %s)\n", version, tag)
		}
		return 0, nil
	}
	if !isNewer && !*force && fs.Arg(0) == "" {
		fmt.Printf("minibird %s is up to date\n", version)
		return 0, nil
	}
	if err := installSelf(ctx, tag, os.Stdout); err != nil {
		return 1, err
	}
	return 0, nil
}

// The daily update check: its result is kept in the cache directory, so
// the notice comes from the last check and never waits for the network.

type updateCheck struct {
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"`
}

func checkPath() string {
	base, err := cacheBase()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "update-check.json")
}

func loadCheck() updateCheck {
	var c updateCheck
	if p := checkPath(); p != "" {
		if data, err := os.ReadFile(p); err == nil {
			json.Unmarshal(data, &c)
		}
	}
	return c
}

func saveCheck(latest string) {
	p := checkPath()
	if p == "" {
		return
	}
	data, _ := json.Marshal(updateCheck{Checked: time.Now(), Latest: latest})
	tmp := p + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		os.Rename(tmp, p)
	}
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func envOn(name string) bool {
	v := strings.ToLower(os.Getenv(name))
	return v != "" && v != "0" && v != "false" && v != "no"
}

// startUpdateCheck runs before a command. It tells about (or, with
// MINIBIRD_AUTO_UPDATE, installs) a newer release found by an earlier check,
// and starts a new check when the last is a day old. The returned function
// gives that check a moment to finish when the command is done.
func startUpdateCheck(cmd string) (finish func()) {
	finish = func() {}
	if _, ok := parseVersion(version); !ok || envOn("MINIBIRD_NO_UPDATE_CHECK") {
		return
	}
	switch cmd {
	case "update", "version", "--version", "help", "-h", "--help":
		return
	}
	if runtime.GOOS == "windows" {
		if exe, err := selfPath(); err == nil {
			os.Remove(exe + ".old") // left by an update
		}
	}
	last := loadCheck()
	if newer(last.Latest, version) {
		if envOn("MINIBIRD_AUTO_UPDATE") && !homebrew() {
			if err := installSelf(context.Background(), last.Latest, os.Stderr); err != nil {
				fmt.Fprintln(os.Stderr, "minibird: automatic update failed:", err)
			} else {
				fmt.Fprintln(os.Stderr, "minibird: the update applies from the next command")
			}
		} else if isTerminal(os.Stderr) {
			fmt.Fprintf(os.Stderr, "minibird %s is available (this is %s): run \"%s\"\n", last.Latest, version, upgradeHint())
		}
	}
	if time.Since(last.Checked) < checkInterval {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A failed check counts too (keeping what the last one found), so
		// an offline machine checks once a day, not on every command.
		tag, err := latestTag(ctx)
		if err != nil {
			tag = last.Latest
		}
		saveCheck(tag)
	}()
	return func() {
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
		cancel()
	}
}
