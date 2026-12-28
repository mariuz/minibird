package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// ODS is a database file's on-disk structure version. A Firebird engine
// opens files of its own major version (and older minors); another major
// needs a backup with the old engine and a restore with the new one.
type ODS struct{ Major, Minor int }

func (o ODS) String() string { return fmt.Sprintf("%d.%d", o.Major, o.Minor) }

func (o ODS) Less(p ODS) bool { return o.Major < p.Major || (o.Major == p.Major && o.Minor < p.Minor) }

// Firebird names the Firebird release that writes this ODS.
func (o ODS) Firebird() string {
	switch {
	case o.Major == 12:
		return "Firebird 3"
	case o.Major == 13 && o.Minor == 0:
		return "Firebird 4"
	case o.Major == 13:
		return "Firebird 5"
	case o.Major == 14:
		return "Firebird 6"
	}
	return "Firebird (ODS " + o.String() + ")"
}

// readODS reads the ODS from a database file's header page
// (src/jrd/ods.h): the page type at 0 (1 = header), the ODS major at 18
// with the Firebird flag 0x8000 (the same in every version, so any engine
// can tell), and the minor at 64 up to ODS 13, at 20 from ODS 14
// (Firebird 6 reordered the header); little-endian, as on every platform
// minibird runs on.
func readODS(path string) (ODS, error) {
	f, err := os.Open(path)
	if err != nil {
		return ODS{}, err
	}
	defer f.Close()
	var h [66]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return ODS{}, fmt.Errorf("%s: not a Firebird database (%v)", path, err)
	}
	major := binary.LittleEndian.Uint16(h[18:])
	if h[0] != 1 || major&0x8000 == 0 {
		return ODS{}, fmt.Errorf("%s: not a Firebird database", path)
	}
	ods := ODS{Major: int(major & 0x7fff)}
	minorAt := 64
	if ods.Major >= 14 {
		minorAt = 20
	}
	ods.Minor = int(binary.LittleEndian.Uint16(h[minorAt:]))
	return ods, nil
}

// runtimeSecurity is the name of the runtime's security database
// (security5.fdb, security6.fdb...): new databases get a copy.
func runtimeSecurity(rt string) (string, error) {
	files, _ := filepath.Glob(filepath.Join(rt, "security[0-9]*.fdb"))
	if len(files) == 0 {
		return "", fmt.Errorf("no security database in %s", rt)
	}
	sort.Strings(files)
	return filepath.Base(files[len(files)-1]), nil
}

// engineODS is the ODS this minibird's Firebird writes: that of the
// runtime's own security database, which the same engine made.
func (db *DB) engineODS() (ODS, error) {
	name, err := runtimeSecurity(db.rt)
	if err != nil {
		return ODS{}, err
	}
	return readODS(filepath.Join(db.rt, name))
}

var errODS = errors.New("on-disk structure")

// checkODS refuses a database whose files this engine can't open, with
// what to do instead of Firebird's "unsupported on-disk structure".
func (db *DB) checkODS() error {
	eng, err := db.engineODS()
	if err != nil {
		return err
	}
	for _, path := range []string{db.DataPath(), db.secPath()} {
		ods, err := readODS(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		switch {
		case ods.Major < eng.Major:
			return fmt.Errorf("%w: %s is from %s (ODS %s) and this minibird has Firebird %s (ODS %s): run \"minibird upgrade-db %s\"",
				errODS, filepath.Base(path), ods.Firebird(), ods, db.fb, eng, db.Dir)
		case ods.Major > eng.Major:
			return fmt.Errorf("%w: %s is from %s (ODS %s), newer than this minibird's Firebird %s (ODS %s): use a newer minibird",
				errODS, filepath.Base(path), ods.Firebird(), ods, db.fb, eng)
		case eng.Less(ods):
			// Firebird 4 (ODS 13.0) can't open Firebird 5's files (13.1).
			return fmt.Errorf("%w: %s has ODS %s, newer than Firebird %s's (ODS %s), the engine minibird.json names",
				errODS, filepath.Base(path), ods, db.fb, eng)
		}
	}
	return nil
}
