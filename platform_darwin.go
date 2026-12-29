package main

import (
	"os/exec"
	"syscall"
)

const (
	libPathVar     = "DYLD_LIBRARY_PATH"
	clientLib      = "lib/libfbclient.dylib"
	utf8LocaleName = "en_US.UTF-8"
	// Firebird's engine loads ICU by name, which dyld finds only through
	// DYLD_LIBRARY_PATH: env --embedded must print it.
	embeddedNeedsLibPath = true
)

// macOS has no parent-death signal: a server left by a minibird that died is
// stopped by the next minibird that takes the database's lock.
func configureServer(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
