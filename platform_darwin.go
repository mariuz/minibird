package main

import (
	"os/exec"
	"syscall"
)

const (
	libPathVar     = "DYLD_LIBRARY_PATH"
	clientLib      = "lib/libfbclient.dylib"
	utf8LocaleName = "en_US.UTF-8"
)

// macOS has no parent-death signal: a server left by a minibird that died is
// stopped by the next minibird that takes the database's lock.
func configureServer(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
