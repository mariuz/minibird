package main

import "testing"

func TestRuntimeDirName(t *testing.T) {
	for name, want := range map[string]bool{
		runtimeName():             true,
		"5.0.3.1683-0123456789ab": true,
		"6.0.0.1-bbbbbbbbbbbb":    true,
		"5.0.3.1683-0123456789":   false,
		"5.0.3.1683-0123456789AB": false,
		"update-check.json":       false,
		".extract-123":            false,
		"backups":                 false,
		"5-0123456789ab":          false,
	} {
		if got := runtimeDirName.MatchString(name); got != want {
			t.Errorf("%q: got %v, want %v", name, got, want)
		}
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 bytes", 2048: "2 KB", 2000000: "2 MB", 3 << 30: "3.0 GB",
	} {
		if got := humanSize(n); got != want {
			t.Errorf("%d: got %q, want %q", n, got, want)
		}
	}
}
