package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestReadODS(t *testing.T) {
	header := func(major, minor uint16, minorAt int) []byte {
		h := make([]byte, 8192)
		h[0] = 1 // header page
		binary.LittleEndian.PutUint16(h[16:], 8192)
		binary.LittleEndian.PutUint16(h[18:], major|0x8000)
		binary.LittleEndian.PutUint16(h[minorAt:], minor)
		return h
	}
	dir := t.TempDir()
	cases := []struct {
		name string
		page []byte
		want ODS
	}{
		{"fb5", header(13, 1, 64), ODS{13, 1}},
		{"fb4", header(13, 0, 64), ODS{13, 0}},
		{"fb6", header(14, 0, 20), ODS{14, 0}},
	}
	for _, c := range cases {
		// ODS 14 has other data at 64: it must not be read as the minor.
		if c.want.Major == 14 {
			binary.LittleEndian.PutUint16(c.page[64:], 24)
		}
		path := filepath.Join(dir, c.name)
		os.WriteFile(path, c.page, 0o600)
		got, err := readODS(path)
		if err != nil || got != c.want {
			t.Errorf("%s: readODS = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	bad := filepath.Join(dir, "bad")
	os.WriteFile(bad, make([]byte, 100), 0o600)
	if _, err := readODS(bad); err == nil {
		t.Error("readODS accepted a file without a Firebird header")
	}
	if (ODS{13, 0}).Firebird() != "Firebird 4" || (ODS{13, 1}).Firebird() != "Firebird 5" || (ODS{14, 0}).Firebird() != "Firebird 6" {
		t.Error("ODS names")
	}
	if !(ODS{13, 1}).Less(ODS{14, 0}) || (ODS{14, 0}).Less(ODS{13, 1}) || !(ODS{13, 0}).Less(ODS{13, 1}) {
		t.Error("ODS order")
	}
}
