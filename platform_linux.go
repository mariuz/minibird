package main

import (
	"os/exec"
	"syscall"
)

const (
	libPathVar     = "LD_LIBRARY_PATH"
	clientLib      = "lib/libfbclient.so.2"
	utf8LocaleName = "C.UTF-8"
)

func configureServer(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}
