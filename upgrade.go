package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// olderEngines names, for each ODS major an older Firebird writes, a
// minibird release with that Firebird: upgrade-db downloads it to back
// up a database this minibird's engine can't open. Keep it at the newest
// release of each line when minibird moves to a new Firebird major.
var olderEngines = map[int]string{
	13: "v0.4.5", // Firebird 5
}

func cmdUpgradeDB(args []string) (int, error) {
	fs := flagSet("upgrade-db")
	check := fs.Bool("check", false, "only say what would be done")
	force := fs.Bool("force", false, "rebuild through a backup and restore even if the files are current")
	from := fs.String("from", "", "an older minibird whose Firebird can open the database, for the backup")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "upgrade-db [--check] [--force] [--from old-minibird] <db.fbdb>"); err != nil {
		return 2, err
	}
	db, err := openConfig(args[0])
	if err != nil {
		return 1, err
	}
	db.skipODS = true
	// Always to this minibird's own engine (a Firebird 4 database too).
	if err := db.useBuiltin(); err != nil {
		return 1, err
	}
	eng, err := db.engineODS()
	if err != nil {
		return 1, err
	}
	dataODS, err := readODS(db.DataPath())
	if err != nil {
		return 1, err
	}
	secODS, err := readODS(db.secPath())
	if err != nil {
		return 1, err
	}
	fmt.Printf("%s: data.fdb ODS %s (%s), %s ODS %s; this minibird: Firebird %s (ODS %s)\n",
		args[0], dataODS, dataODS.Firebird(), filepath.Base(db.secPath()), secODS, firebirdVersion, eng)

	oldest := dataODS
	if secODS.Less(oldest) {
		oldest = secODS
	}
	for _, o := range []ODS{dataODS, secODS} {
		if o.Major > eng.Major {
			return 1, fmt.Errorf("the database is from %s, newer than this minibird's: use a newer minibird", o.Firebird())
		}
	}
	switch {
	case oldest.Major < eng.Major:
		return upgradeMajor(db, oldest, *from, *check)
	case oldest.Less(eng) && !*force:
		return upgradeMinor(db, eng, *check)
	case *force:
		return upgradeMajor(db, oldest, *from, *check)
	}
	fmt.Println("Up to date: nothing to do")
	return 0, nil
}

// upgradeMinor brings files of an older minor (13.0 from Firebird 4) to
// this engine's with gfix -upgrade, in place, after copying them aside.
func upgradeMinor(db *DB, eng ODS, check bool) (int, error) {
	if check {
		fmt.Printf("Would upgrade in place to ODS %s (gfix -upgrade), keeping copies of the files\n", eng)
		return 0, nil
	}
	if err := db.Lock(); err != nil {
		return 1, fmt.Errorf("%w (stop its server first)", err)
	}
	defer db.Unlock()
	if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
		return 1, err
	}
	keep, err := keepDir(db, "pre-upgrade")
	if err != nil {
		return 1, err
	}
	for _, path := range []string{db.DataPath(), db.secPath()} {
		ods, err := readODS(path)
		if err != nil {
			return 1, err
		}
		if !ods.Less(eng) {
			continue
		}
		if err := copyFile(path, filepath.Join(keep, filepath.Base(path)), 0o600); err != nil {
			return 1, err
		}
		var out strings.Builder
		if err := db.Tool("gfix", []string{"-upgrade", path}, nil, &out, &out); err != nil {
			return 1, fmt.Errorf("gfix -upgrade %s: %w: %s", filepath.Base(path), err, strings.TrimSpace(out.String()))
		}
		now, err := readODS(path)
		if err != nil {
			return 1, err
		}
		fmt.Printf("%s: ODS %s -> %s\n", filepath.Base(path), ods, now)
	}
	db.Cfg.Firebird = firebirdVersion
	if err := db.saveConfig(); err != nil {
		return 1, err
	}
	fmt.Printf("Done. The files as they were are in %s: delete it once you're happy.\n", keep)
	return 0, nil
}

// upgradeMajor rebuilds the database for this engine: a backup with an
// engine that can open it (an older minibird, or this one with --force),
// a restore with this one, then the new files in place and the old ones
// kept aside. The originals stay untouched until the new files are ready.
func upgradeMajor(db *DB, oldest ODS, from string, check bool) (int, error) {
	eng, err := db.engineODS()
	if err != nil {
		return 1, err
	}
	needOld := oldest.Major < eng.Major
	old := from
	if needOld && old == "" {
		tag, ok := olderEngines[oldest.Major]
		if !ok {
			return 1, fmt.Errorf("no minibird release has %s: back the database up with that Firebird's gbak, then \"minibird restore\" the .fbk into a new database", oldest.Firebird())
		}
		old = "minibird " + tag + " (downloaded)"
		if check {
			fmt.Printf("Would back up with %s and restore with Firebird %s (ODS %s), keeping the old files\n", old, firebirdVersion, eng)
			return 0, nil
		}
	}
	if check {
		with := "this minibird"
		if old != "" {
			with = old
		}
		fmt.Printf("Would back up with %s and restore with Firebird %s (ODS %s), keeping the old files\n", with, firebirdVersion, eng)
		return 0, nil
	}
	if !needOld && from != "" {
		needOld = true // back up with the given minibird anyway
	}

	work := filepath.Join(db.runDir(), "upgrade")
	os.RemoveAll(work)
	if err := os.MkdirAll(work, 0o700); err != nil {
		return 1, err
	}
	defer os.RemoveAll(work)
	dataFbk := filepath.Join(work, "data.fbk")
	secFbk := filepath.Join(work, "security.fbk")

	// 1. Back up: with the older minibird (its own lock and runtime), or
	// with this engine.
	if needOld {
		if from == "" {
			tag := olderEngines[oldest.Major]
			exe := filepath.Join(work, "minibird-"+tag)
			if runtime.GOOS == "windows" {
				exe += ".exe"
			}
			fmt.Printf("Downloading minibird %s (%s) for the backup\n", tag, oldest.Firebird())
			// install's own messages are about self-updates: not shown.
			if err := install(context.Background(), tag, exe, io.Discard); err != nil {
				return 1, err
			}
			from = exe
		}
		fmt.Printf("Backing up with %s\n", from)
		if err := runOld(from, "backup", db.Dir, dataFbk); err != nil {
			return 1, fmt.Errorf("backing up with %s: %w", from, err)
		}
		if err := runOld(from, "tool", db.Dir, "gbak", "-b", "-g", db.secPath(), secFbk); err != nil {
			return 1, fmt.Errorf("backing up the security database with %s: %w", from, err)
		}
	} else {
		if err := db.Lock(); err != nil {
			return 1, fmt.Errorf("%w (stop its server first)", err)
		}
		err := db.prepareRoot(db.Cfg.Port, Listen{})
		if err == nil {
			fmt.Println("Backing up")
			err = gbak(db, "-b", "-g", db.DataPath(), dataFbk)
		}
		if err == nil {
			err = gbak(db, "-b", "-g", db.secPath(), secFbk)
		}
		db.Unlock()
		if err != nil {
			return 1, err
		}
	}

	// 2. Restore with this engine, next to the old files.
	if err := db.Lock(); err != nil {
		return 1, fmt.Errorf("%w (stop its server first)", err)
	}
	defer db.Unlock()
	if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
		return 1, err
	}
	newSec, err := runtimeSecurity(db.rt)
	if err != nil {
		return 1, err
	}
	newData := filepath.Join(work, "data.fdb")
	newSecPath := filepath.Join(work, newSec)
	fmt.Printf("Restoring with Firebird %s\n", firebirdVersion)
	if err := gbak(db, "-c", dataFbk, newData); err != nil {
		return 1, err
	}
	if err := gbak(db, "-c", secFbk, newSecPath); err != nil {
		return 1, err
	}

	// 3. The old files aside, the new ones in place.
	keep, err := keepDir(db, "pre-upgrade")
	if err != nil {
		return 1, err
	}
	oldSec := db.secPath()
	if err := os.Rename(db.DataPath(), filepath.Join(keep, "data.fdb")); err != nil {
		return 1, err
	}
	if err := os.Rename(oldSec, filepath.Join(keep, filepath.Base(oldSec))); err != nil {
		return 1, err
	}
	if err := os.Rename(newData, db.DataPath()); err != nil {
		return 1, err
	}
	db.Cfg.Security = newSec
	if err := os.Rename(newSecPath, db.secPath()); err != nil {
		return 1, err
	}
	db.Cfg.Firebird = firebirdVersion
	if err := db.saveConfig(); err != nil {
		return 1, err
	}
	// The generated config names the security database.
	if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
		return 1, err
	}
	now, _ := readODS(db.DataPath())
	fmt.Printf("Done: data.fdb ODS %s -> %s. The old files are in %s: delete it once you're happy.\n", oldest, now, keep)
	return 0, nil
}

// runOld runs an older minibird on the database, with the same cache.
func runOld(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Env = append(withoutVars(os.Environ(), "MINIBIRD_AUTO_UPDATE"), "MINIBIRD_NO_UPDATE_CHECK=1")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

func gbak(db *DB, args ...string) error {
	var out strings.Builder
	if err := db.Tool("gbak", args, nil, &out, &out); err != nil {
		return fmt.Errorf("gbak %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}

// keepDir makes a new directory in the database for the files an upgrade
// replaces: pre-upgrade, or pre-upgrade-2, -3... if that exists.
func keepDir(db *DB, base string) (string, error) {
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		dir := filepath.Join(db.Dir, name)
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
}
