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
	// The DLLs are found next to fbclient.dll.
	embeddedNeedsLibPath = false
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

// lockDir is where Firebird keeps a database's lock files: on Windows one
// directory for all databases on a Firebird runtime. Firebird names its
// shared memory there after the files alone, not their directory, so two
// engines with different lock directories (a server and an embedded
// connection to another database, say) clash: "Wrong file for memory
// mapping". The databases' own lock files differ by database.
func lockDir(rt, runDir string) string { return filepath.Join(rt, "lock") }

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

var procPostMessageW = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")

const wmClose = 0x0010

// disconnectBeforeStop: a Windows server asked to stop with clients still
// connected waits for a confirmation nobody gives (see askToStop), so Stop
// ends their connections first, as Firebird does itself on other systems.
const disconnectBeforeStop = true

// askToStop closes the server's main window. Run as an application (-a),
// Firebird's Windows server shuts down on WM_CLOSE to its "FB_Server" window
// (src/remote/server/os/win32/window.cpp); console events don't reach it.
// With connections still open it asks for confirmation in a dialog nobody
// answers: Stop ends them first (disconnectBeforeStop) and kills the server
// if it is still running after stopWait.
func askToStop(p *os.Process) {
	if n := closeServerWindows(uint32(p.Pid)); n == 0 {
		// No window (yet): Ctrl-Break, in case the server has a console.
		windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(p.Pid))
	}
}

// closeServerWindows posts WM_CLOSE to the FB_Server windows of process pid
// (not to its other, hidden IPC windows) and returns how many it found.
func closeServerWindows(pid uint32) int {
	found := 0
	cb := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var owner uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err != nil || owner != pid {
			return 1
		}
		var class [64]uint16
		n, err := windows.GetClassName(hwnd, &class[0], int32(len(class)))
		if err != nil || windows.UTF16ToString(class[:n]) != "FB_Server" {
			return 1
		}
		procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
		found++
		return 1
	})
	windows.EnumWindows(cb, nil)
	return found
}

// Servers end with minibird (job object): nothing is left to stop.
func stopStaleServer(pid int) {}

// startDetached starts cmd without a console, outside the caller's job
// where the job allows that, so closing the console minibird ran in
// doesn't stop it.
func startDetached(cmd *exec.Cmd) error {
	flags := uint32(windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags | windows.CREATE_BREAKAWAY_FROM_JOB}
	first := *cmd // an unstarted copy, for the second try
	if err := cmd.Start(); err == nil {
		return nil
	}
	*cmd = first
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	return cmd.Start()
}

// lockFileShared takes a shared lock: many holders, but no exclusive one.
func lockFileShared(f *os.File) error {
	var ol windows.Overlapped
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return errInUse
	}
	return err
}
