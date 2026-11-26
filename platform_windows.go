package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	libPathVar     = "PATH"
	libDir         = "" // the DLLs are next to the programs
	clientLib      = "fbclient.dll"
	utf8LocaleName = ""
)

// rootEntries are linked (directories, as junctions) or copied (files) from
// the runtime into a database's FIREBIRD root. The programs and DLLs stay in
// the runtime: Windows finds DLLs next to the program.
var rootEntries = []string{"plugins", "intl", "tzdata", "firebird.msg", "plugins.conf"}

// -a: run as an application, not a service.
var serverArgs = []string{"-a"}

const stopWait = 5 * time.Second

func toolPath(rt, name string) string { return filepath.Join(rt, name+".exe") }

func lockFile(f *os.File) error {
	var ol windows.Overlapped
	err := windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return errInUse
	}
	return err
}

// linkInto makes dst a junction to the directory src (no privileges needed,
// unlike symbolic links) or a copy of the file src.
func linkInto(src, dst string, isDir bool) error {
	if !isDir {
		if a, err := os.Stat(src); err == nil {
			if b, err := os.Stat(dst); err == nil && a.Size() == b.Size() && !b.ModTime().Before(a.ModTime()) {
				return nil
			}
		}
		return copyOver(src, dst)
	}
	if target, err := os.Readlink(dst); err == nil && strings.EqualFold(filepath.Clean(target), filepath.Clean(src)) {
		return nil
	}
	os.Remove(dst)
	out, err := exec.Command("cmd", "/c", "mklink", "/J", dst, src).CombinedOutput()
	if err != nil {
		return fmt.Errorf("mklink /J: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func copyOver(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// extraConf gives each database's server its own names for local (XNET) and
// named-pipe connections, so several servers, or an installed Firebird, don't
// clash.
func extraConf(dir string) string {
	h := sha256.Sum256([]byte(strings.ToLower(dir)))
	name := "minibird_" + hex.EncodeToString(h[:6])
	return fmt.Sprintf("IpcName = %s\nRemotePipeName = %s\n", name, name)
}

func configureServer(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
}

var (
	jobOnce sync.Once
	job     windows.Handle
	jobErr  error
)

// afterServerStart puts the server in a job object that ends it when
// minibird exits, however it exits.
func afterServerStart(cmd *exec.Cmd) error {
	jobOnce.Do(func() {
		job, jobErr = windows.CreateJobObject(nil, nil)
		if jobErr != nil {
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		_, jobErr = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	})
	if jobErr != nil {
		return fmt.Errorf("job object: %w", jobErr)
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.AssignProcessToJobObject(job, h)
}

// askToStop sends Ctrl-Break to the server's process group; Stop kills the
// server if it is still running after stopWait.
func askToStop(p *os.Process) {
	windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(p.Pid))
}

// Servers end with minibird (job object): nothing is left to stop.
func stopStaleServer(pid int) {}
