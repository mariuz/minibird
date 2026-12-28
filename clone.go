package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/nakagami/firebirdsql"
)

// cmdClone copies a database into a new .fbdb directory, also while it's in
// use: a database nobody has open is copied as a file, under its lock; a
// served one is copied by its server, with Firebird's nbackup (a level-0
// backup through the service manager), which keeps the copy consistent
// while clients go on writing.
func cmdClone(args []string) (int, error) {
	if err := needArgs(args, 2, "clone <source.fbdb> <new.fbdb>"); err != nil {
		return 2, err
	}
	srcPath, dstPath := args[0], args[1]
	if fileExists(filepath.Join(dstPath, "minibird.json")) {
		return 1, fmt.Errorf("%s already exists", dstPath)
	}
	src, err := OpenDB(srcPath, false, true)
	if err != nil {
		return 1, err
	}
	if !fileExists(src.DataPath()) {
		return 1, fmt.Errorf("%s has no data to clone", srcPath)
	}
	if dst, err := realPath(dstPath); err == nil && dst == src.Dir {
		return 1, errors.New("the new database must be another directory")
	}
	start := time.Now()
	var si *ServerInfo
	switch err := src.Lock(); {
	case err == nil:
		defer src.Unlock()
	case errors.Is(err, errInUse):
		if si, err = src.RunningServer(); err != nil {
			return 1, err
		}
		if si == nil {
			if src.RunningEmbedded() != nil {
				return 1, fmt.Errorf("%s is open by \"minibird run --embedded\", which has no server to copy it through; clone it when that ends", srcPath)
			}
			return 1, err
		}
	default:
		return 1, err
	}

	// The copy's data is owned by the source's user, so the copy keeps that
	// user (with a new password), whatever FIREBIRD_USER says, and engine.
	dst, err := openDB(dstPath, true, false, &newDBSettings{
		User: src.Cfg.User, Charset: src.Cfg.Charset, PageSize: src.Cfg.PageSize, Engine: majorOf(src.fb)})
	if err != nil {
		return 1, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dst.Dir)
		}
	}()
	if err := dst.Lock(); err != nil {
		return 1, err
	}
	defer dst.Unlock()
	if err := dst.prepareRoot(0, Listen{}); err != nil {
		return 1, err
	}
	// The source's own Firebird settings come along; its port, listen
	// address, user and password don't.
	if data, err := os.ReadFile(src.userConf()); err == nil {
		if err := os.WriteFile(dst.userConf(), data, 0o644); err != nil {
			return 1, err
		}
	}

	how := "copied"
	if si == nil {
		if err := copyFile(src.DataPath(), dst.DataPath(), 0o600); err != nil {
			return 1, err
		}
	} else {
		how = "copied by its running server"
		if err := cloneLive(src, si, dst); err != nil {
			return 1, err
		}
	}
	// Opening it checks the copy is a database.
	if err := dst.isqlScript(dst.DataPath(), "select 1 from rdb$database;\n"); err != nil {
		return 1, fmt.Errorf("the copy doesn't open: %w", err)
	}
	ok = true
	size := int64(0)
	if info, err := os.Stat(dst.DataPath()); err == nil {
		size = info.Size()
	}
	fmt.Printf("Cloned %s to %s (%s, %s in %s)\n", srcPath, dstPath, humanSize(size), how,
		seconds(time.Since(start)))
	return 0, nil
}

// cloneLive has src's server write a level-0 nbackup of it into dst's run
// directory, through the service manager (Firebird's macOS package has no
// fbsvcmgr, so the Go driver asks): the database file as of the backup's
// start, with the "backup lock" mark that "nbackup -F" clears. The server
// keeps the source consistent meanwhile (its changes go to a delta file)
// and ends the backup state itself, also if this process is interrupted.
func cloneLive(src *DB, si *ServerInfo, dst *DB) error {
	nbk := filepath.Join(dst.runDir(), "clone.nbk")
	os.Remove(nbk)
	addr := net.JoinHostPort(si.ConnectHost(), strconv.Itoa(si.Port))
	nm, err := firebirdsql.NewNBackupManager(addr, src.Cfg.User, src.Cfg.Password,
		firebirdsql.GetDefaultServiceManagerOptions())
	if err == nil {
		err = nm.Backup(src.Alias(), nbk, firebirdsql.NewNBackupOptions(firebirdsql.WithLevel(0)), nil)
	}
	if err != nil {
		os.Remove(nbk)
		return fmt.Errorf("the server's nbackup: %w", err)
	}
	if err := os.Chmod(nbk, 0o600); err != nil {
		return err
	}
	if err := os.Rename(nbk, dst.DataPath()); err != nil {
		return err
	}
	if err := dst.Tool("nbackup", []string{"-F", dst.DataPath()}, nil, io.Discard, os.Stderr); err != nil {
		return fmt.Errorf("nbackup -F: %w", err)
	}
	return nil
}

// seconds formats a short duration for people: "0.2 s", "14 s", "2m5s".
func seconds(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1f s", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%.0f s", d.Seconds())
	}
	return shortDuration(d.Round(time.Second))
}
