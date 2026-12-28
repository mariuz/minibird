package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// runtimeDirName matches the cache's runtime directories:
// <Firebird version>-<12 hex digits of the archive's checksum>.
var runtimeDirName = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+-[0-9a-f]{12}$`)

// leftoverAge is how old an unfinished extraction (.extract-*) or removal
// (.prune-*) must be before prune deletes it: a younger one may still be
// going on.
const leftoverAge = time.Hour

func cmdPrune(args []string) (int, error) {
	flags := flagSet("prune")
	dryRun := flags.Bool("dry-run", false, "only say what would be removed")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if len(flags.Args()) > 0 {
		return 2, errors.New("usage: minibird prune [--dry-run]")
	}
	base, err := cacheBase()
	if err != nil {
		return 1, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return 1, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	verb := "Removed"
	if *dryRun {
		verb = "Would remove"
	}
	var freed int64
	removed := 0
	kept := keptEngines()
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(base, name)
		if !e.IsDir() {
			continue
		}
		switch {
		case name == runtimeName():
			fmt.Printf("Kept    %s (this minibird's Firebird)\n", name)
			continue
		case kept[name].Version != "":
			fmt.Printf("Kept    %s (%s, downloaded for its databases)\n", name, kept[name])
			continue
		case strings.HasPrefix(name, ".extract-"), strings.HasPrefix(name, ".prune-"):
			info, err := e.Info()
			if err != nil || time.Since(info.ModTime()) < leftoverAge {
				continue
			}
		case runtimeDirName.MatchString(name):
		default:
			continue // not minibird's
		}
		size := dirSize(path)
		if *dryRun {
			if inUse(path) {
				fmt.Printf("Kept    %s (in use by a running minibird)\n", name)
				continue
			}
		} else if err := removeRuntime(base, path); err != nil {
			if errors.Is(err, errInUse) {
				fmt.Printf("Kept    %s (in use by a running minibird)\n", name)
			} else {
				fmt.Printf("Kept    %s (%v)\n", name, err)
			}
			continue
		}
		fmt.Printf("%s %s (%s)\n", verb, name, humanSize(size))
		freed += size
		removed++
	}
	switch {
	case removed == 0:
		fmt.Printf("Nothing to remove in %s\n", base)
	case *dryRun:
		fmt.Printf("Would free %s in %s\n", humanSize(freed), base)
	default:
		fmt.Printf("Freed %s in %s\n", humanSize(freed), base)
	}
	return 0, nil
}

// inUse says whether a running minibird holds the runtime's in-use lock.
// Runtimes of minibird 0.4.9 and older have no in-use file: nothing tells.
func inUse(dir string) bool {
	f, err := os.OpenFile(filepath.Join(dir, inUseFile), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(lockFile(f), errInUse)
}

// removeRuntime deletes a runtime nobody uses: with its in-use lock taken,
// it renames the directory aside, so no minibird starts on a half-deleted
// one (a minibird waiting for the lock finds it gone and extracts its
// runtime again), then deletes it. Windows can't rename a directory with
// open files, so there the lock is let go first and a failed rename means
// the runtime is in use, by a minibird or a Firebird server.
func removeRuntime(base, dir string) error {
	var lock *os.File
	if f, err := os.OpenFile(filepath.Join(dir, inUseFile), os.O_RDWR, 0); err == nil {
		if err := lockFile(f); err != nil {
			f.Close()
			return err
		}
		lock = f
	}
	closeLock := func() {
		if lock != nil {
			lock.Close()
			lock = nil
		}
	}
	defer closeLock()
	aside := dir
	if !strings.HasPrefix(filepath.Base(dir), ".") {
		if runtime.GOOS == "windows" {
			closeLock()
		}
		aside = filepath.Join(base, fmt.Sprintf(".prune-%s-%d", filepath.Base(dir), time.Now().UnixNano()))
		if err := os.Rename(dir, aside); err != nil {
			if runtime.GOOS == "windows" {
				return errInUse
			}
			return err
		}
	}
	closeLock()
	return os.RemoveAll(aside)
}

func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}
