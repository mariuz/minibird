package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// An engine is a Firebird line minibird can run besides its built-in one:
// its runtime is a release of this repository (tag "firebird-<version>",
// one runtime-<platform>.tar.zst per platform and SHA256SUMS), downloaded
// into the cache the first time a database needs it.
type engine struct {
	Version   string   // full version, e.g. 4.0.6.3221
	Platforms []string // platforms Firebird released it for
}

// engines are the downloadable ones, by major version. Firebird 4 had no
// macOS or Linux arm64 release (its arm64 package is for Android). CI
// reads the versions from the lines below to pack and publish their
// runtimes: keep each on one line.
var engines = map[int]engine{
	4: {Version: "4.0.6.3221", Platforms: []string{"linux-x64", "windows-x64"}},
}

func (e engine) tag() string    { return "firebird-" + e.Version }
func (e engine) major() int     { return majorOf(e.Version) }
func (e engine) here() bool     { return slices.Contains(e.Platforms, platform()) }
func (e engine) String() string { return "Firebird " + e.Version }
func runtimeAsset() string      { return "runtime-" + platform() + ".tar.zst" }
func builtinMajor() int         { return majorOf(firebirdVersion) }

// platform is this system as release files name it: linux-x64,
// macos-arm64, windows-x64...
func platform() string {
	return strings.TrimSuffix(strings.TrimPrefix(assetName(), "minibird-"), ".exe")
}

// majorOf is the major version of a Firebird version ("" or junk: 0).
func majorOf(version string) int {
	n, _ := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	return n
}

// engineFor is the engine for Firebird major version major, built in
// (ok, builtin) or downloadable.
func engineFor(major int) (e engine, builtin bool, err error) {
	if major == 0 || major == builtinMajor() {
		return engine{Version: firebirdVersion}, true, nil
	}
	e, ok := engines[major]
	if !ok {
		return e, false, fmt.Errorf("this minibird has no Firebird %d: it has Firebird %s%s", major, firebirdVersion, otherEngines())
	}
	if !e.here() {
		return e, false, fmt.Errorf("%s has no release for %s (only %s)", e, platform(), strings.Join(e.Platforms, ", "))
	}
	return e, false, nil
}

// otherEngines is ", and can download Firebird 4" for messages.
func otherEngines() string {
	var majors []string
	for _, m := range engineMajors() {
		majors = append(majors, strconv.Itoa(m))
	}
	if len(majors) == 0 {
		return ""
	}
	return ", and can download Firebird " + strings.Join(majors, " or ")
}

func engineMajors() []int {
	var ms []int
	for m := range engines {
		ms = append(ms, m)
	}
	sort.Ints(ms)
	return ms
}

// engineRuntime returns the runtime directory and full version for a
// database made with Firebird version (minibird.json's "firebird"),
// downloading a missing engine (with a note on stderr). An existing
// database from a Firebird this minibird has no download for gets the
// built-in engine, whose ODS check then says what to do (upgrade-db, or a
// newer minibird); a known engine without a release here is an error, so a
// Firebird 4 file is never opened, and upgraded, by Firebird 5 unasked.
func engineRuntime(version string, existing bool) (dir, full string, err error) {
	major := majorOf(version)
	if _, known := engines[major]; existing && !known {
		major = 0
	}
	e, builtin, err := engineFor(major)
	if err != nil {
		return "", "", err
	}
	if builtin {
		dir, err := runtimeDir()
		return dir, firebirdVersion, err
	}
	if dir, ok := fetchedRuntime(e); ok {
		return dir, e.Version, nil
	}
	dir, err = fetchEngine(context.Background(), e, "", os.Stderr)
	return dir, e.Version, err
}

// fetchedRuntime is a complete runtime of e already in the cache (the
// newest, if a rebuilt release left several), now held.
func fetchedRuntime(e engine) (string, bool) {
	best := newestFetched(e)
	if best == "" {
		return "", false
	}
	holdRuntime(best)
	return best, fileExists(filepath.Join(best, ".complete"))
}

// newestFetched is the newest complete runtime of e in the cache, or "".
func newestFetched(e engine) string {
	base, err := cacheBase()
	if err != nil {
		return ""
	}
	dirs, _ := filepath.Glob(filepath.Join(base, e.Version+"-*"))
	var best string
	var bestTime int64
	for _, d := range dirs {
		info, err := os.Stat(filepath.Join(d, ".complete"))
		if err != nil || !runtimeDirName.MatchString(filepath.Base(d)) {
			continue
		}
		if t := info.ModTime().UnixNano(); best == "" || t > bestTime {
			best, bestTime = d, t
		}
	}
	return best
}

// fetchEngine puts e's runtime in the cache: from file if given (checked
// to be that version), else downloaded from its release and checked
// against the release's SHA256SUMS.
func fetchEngine(ctx context.Context, e engine, file string, log io.Writer) (string, error) {
	var data []byte
	if file != "" {
		var err error
		if data, err = os.ReadFile(file); err != nil {
			return "", err
		}
	} else {
		name := runtimeAsset()
		want, err := expectedSum(ctx, e.tag(), name)
		if err != nil {
			return "", fmt.Errorf("downloading %s: %w", e, err)
		}
		if want == "" {
			return "", fmt.Errorf("downloading %s: release %s has no SHA256SUMS", e, e.tag())
		}
		fmt.Fprintf(log, "Downloading %s for %s\n", e, platform())
		var buf bytes.Buffer
		err = fetch(ctx, releasesURL()+"/download/"+e.tag()+"/"+name, &buf)
		if errors.Is(err, errNotFound) {
			return "", fmt.Errorf("release %s has no %s", e.tag(), name)
		}
		if err != nil {
			return "", fmt.Errorf("downloading %s: %w", e, err)
		}
		data = buf.Bytes()
		if got := sha256Hex(data); got != want {
			return "", fmt.Errorf("checksum mismatch for %s: got %s, want %s", name, got, want)
		}
	}
	if v, err := archiveVersion(data); err != nil {
		return "", err
	} else if majorOf(v) != e.major() {
		return "", fmt.Errorf("the archive is Firebird %s, not %s", v, e)
	}
	dir, err := ensureRuntime(e.Version+"-"+sha256Hex(data)[:12], func() (io.Reader, error) { return bytes.NewReader(data), nil })
	if err != nil {
		return "", err
	}
	fmt.Fprintf(log, "%s is ready in %s\n", e, dir)
	return dir, nil
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// archiveVersion reads which Firebird major version a runtime archive
// holds, from the name of its security database (security4.fdb: "4"): the
// archive has no VERSION file.
func archiveVersion(data []byte) (string, error) {
	names, err := archiveNames(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("not a minibird runtime archive: %w", err)
	}
	for _, n := range names {
		b := strings.ToLower(filepath.Base(n))
		if strings.HasPrefix(b, "security") && strings.HasSuffix(b, ".fdb") {
			return strings.TrimSuffix(strings.TrimPrefix(b, "security"), ".fdb"), nil
		}
	}
	return "", errors.New("not a minibird runtime archive: no security database in it")
}

// cmdFetch: minibird fetch [--file archive] <major>
func cmdFetch(args []string) (int, error) {
	fs := flagSet("fetch")
	file := fs.String("file", "", "a runtime archive already downloaded (runtime-<platform>.tar.zst), instead of the release's")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "fetch [--file archive] <firebird major version, e.g. 4>"); err != nil {
		return 2, err
	}
	major, err := strconv.Atoi(args[0])
	if err != nil {
		return 2, fmt.Errorf("%q: give a Firebird major version, such as 4", args[0])
	}
	e, builtin, err := engineFor(major)
	if err != nil {
		return 1, err
	}
	if builtin {
		fmt.Printf("Firebird %s is built into this minibird: nothing to fetch\n", firebirdVersion)
		return 0, nil
	}
	if *file == "" {
		if dir, ok := fetchedRuntime(e); ok {
			fmt.Printf("%s is already in %s\n", e, dir)
			return 0, nil
		}
	}
	if _, err := fetchEngine(context.Background(), e, *file, os.Stdout); err != nil {
		return 1, err
	}
	return 0, nil
}

// cmdVersions lists the Firebird versions this minibird runs.
func cmdVersions(args []string) (int, error) {
	if err := needArgs(args, 0, "versions"); err != nil {
		return 2, err
	}
	fmt.Printf("Firebird %-12s built in (minibird init)\n", firebirdVersion)
	for _, m := range engineMajors() {
		e := engines[m]
		switch dir, ok := fetchedRuntime(e); {
		case !e.here():
			fmt.Printf("Firebird %-12s no release for %s\n", e.Version, platform())
		case ok:
			fmt.Printf("Firebird %-12s downloaded (minibird init --firebird %d), in %s\n", e.Version, m, dir)
		default:
			fmt.Printf("Firebird %-12s not downloaded yet (minibird fetch %d, or minibird init --firebird %d)\n", e.Version, m, m)
		}
	}
	return 0, nil
}

// keptEngines are the cache directories of the downloaded engines this
// minibird uses (the newest of each), which prune keeps.
func keptEngines() map[string]engine {
	kept := map[string]engine{}
	for _, e := range engines {
		if dir := newestFetched(e); dir != "" {
			kept[filepath.Base(dir)] = e
		}
	}
	return kept
}
