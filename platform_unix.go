//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const libDir = "lib"

// rootEntries are linked from the runtime into a database's FIREBIRD root.
var rootEntries = []string{"bin", "lib", "plugins", "intl", "tzdata", "firebird.msg", "plugins.conf"}

var serverArgs []string

const stopWait = 15 * time.Second

func toolPath(rt, name string) string { return filepath.Join(rt, "bin", name) }

func lockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errInUse
	}
	return err
}

func linkInto(src, dst string, isDir bool) error {
	if target, err := os.Readlink(dst); err == nil && target == src {
		return nil
	}
	os.Remove(dst)
	return os.Symlink(src, dst)
}

func extraConf(dir string) string { return "" }

// disconnectBeforeStop: Firebird ends its clients' connections itself when
// asked to stop (SIGTERM).
const disconnectBeforeStop = false

// lockDir is where Firebird keeps a database's lock files: its own run/lock.
func lockDir(rt, runDir string) string { return filepath.Join(runDir, "lock") }

func askToStop(p *os.Process) { p.Signal(syscall.SIGTERM) }

func afterServerStart(cmd *exec.Cmd) error { return nil }

// stopStaleServer stops a server whose minibird process died, if that pid
// is still a Firebird server.
func stopStaleServer(pid int) {
	if pid <= 0 {
		return
	}
	out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
	if err != nil || !strings.Contains(string(out), "firebird") {
		return
	}
	syscall.Kill(pid, syscall.SIGTERM)
	for i := 0; i < 100; i++ {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	syscall.Kill(pid, syscall.SIGKILL)
}

// startDetached starts cmd in its own session: no terminal, so closing the
// one minibird ran in doesn't stop it.
func startDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// lockFileShared takes a shared lock: many holders, but no exclusive one.
func lockFileShared(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errInUse
	}
	return err
}
