package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// detachIdle is how long a server started with --detach waits without
// clients before it stops, unless --idle says otherwise.
const detachIdle = 10 * time.Minute

// detachedVar marks the background minibird that "serve --detach" starts.
const detachedVar = "MINIBIRD_DETACHED"

func (db *DB) stopRequest() string { return filepath.Join(db.runDir(), "stop") }
func (db *DB) serveLog() string    { return filepath.Join(db.runDir(), "serve.log") }

func cmdServe(args []string) (int, error) {
	o, args, err := serverFlags("serve", args, true)
	if err != nil {
		return 2, err
	}
	if err := needArgs(args, 1, "serve [--port N] [--listen ADDR] [--idle DURATION] [--detach] <db.fbdb>"); err != nil {
		return 2, err
	}
	if o.detach {
		if !o.idleSet {
			o.idle = detachIdle
		}
		return serveDetached(args[0], o)
	}
	detached := os.Getenv(detachedVar) == "1"
	// say prints serve's messages; in the background, with the time, since
	// they go to run/serve.log.
	say := func(format string, a ...any) {
		if detached {
			format = time.Now().Format("2006-01-02 15:04:05 ") + format
		}
		fmt.Printf(format+"\n", a...)
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	db, s, err := startFor(args[0], o.port, o.listen, "serve")
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	os.Remove(db.stopRequest())
	host := s.Listen.LocalHost()
	say("Firebird %s serving %s on %s", firebirdVersion, args[0], net.JoinHostPort(s.Listen.Bind, strconv.Itoa(s.Port)))
	if !detached {
		printConnection(db, host, s.Port, s.Listen.Remote)
	}
	var quiet <-chan time.Duration
	stops := "\"minibird stop\" stops it"
	if !detached {
		stops = "Ctrl-C or " + stops
	}
	if o.idle > 0 {
		quiet = db.watchIdle(s, o.idle)
		say("%s, and so do %s without clients.", stops, shortDuration(o.idle))
	} else {
		say("%s.", stops)
	}
	stopAsked := db.watchStopRequest()
	select {
	case <-sigs:
		say("Stopping")
	case <-stopAsked:
		say("Stopping (minibird stop)")
	case quietFor := <-quiet:
		say("%s", idleMessage(quietFor))
	case err := <-s.Done():
		return 1, fmt.Errorf("firebird server exited: %v", err)
	}
	err = s.Stop()
	os.Remove(db.stopRequest())
	if err == nil {
		say("Stopped")
	}
	return 0, err
}

// printConnection shows how to reach the server.
func printConnection(db *DB, host string, port int, remote bool) {
	fmt.Printf("  isql:         isql -user %s -password %s %s/%d:%s\n", db.Cfg.User, db.Cfg.Password, fbHost(host), port, db.Alias())
	fmt.Printf("  DATABASE_URL: %s\n", db.databaseURL(host, port))
	if remote {
		fmt.Println("  Reachable from other machines (use this machine's address); connections must be")
		fmt.Println("  encrypted (WireCrypt = Required), which Firebird 3+ clients do by default.")
		fmt.Println("  Anyone who can reach the port can try the password: change it with \"minibird passwd\".")
	}
}

// watchStopRequest reports when "minibird stop" asks this server to stop,
// by creating run/stop: a file works the same on every system, where
// signals between unrelated processes don't (Windows).
func (db *DB) watchStopRequest() <-chan struct{} {
	asked := make(chan struct{})
	go func() {
		for {
			time.Sleep(250 * time.Millisecond)
			if fileExists(db.stopRequest()) {
				close(asked)
				return
			}
		}
	}()
	return asked
}

// serveDetached starts "minibird serve" in the background, its output in
// run/serve.log, and returns once its server is listening.
func serveDetached(path string, o serverOpts) (int, error) {
	db, err := OpenDB(path, true, true)
	if err != nil {
		return 1, err
	}
	if err := db.Lock(); err != nil {
		if errors.Is(err, errInUse) {
			if si, _ := db.RunningServer(); si != nil {
				return 1, fmt.Errorf("%s already has a server on port %d (\"minibird status %s\")", path, si.Port, path)
			}
		}
		return 1, err
	}
	db.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return 1, err
	}
	idle := "off"
	if o.idle > 0 {
		idle = shortDuration(o.idle)
	}
	args := []string{"serve", "--idle", idle}
	if o.port != 0 {
		args = append(args, "--port", strconv.Itoa(o.port))
	}
	if o.listen != "" {
		args = append(args, "--listen", o.listen)
	}
	args = append(args, db.Dir)
	if err := os.MkdirAll(db.runDir(), 0o700); err != nil {
		return 1, err
	}
	log, err := openServeLog(db.serveLog())
	if err != nil {
		return 1, err
	}
	defer log.Close()
	cmd := exec.Command(exe, args...)
	cmd.Env = append(withoutVars(os.Environ(), detachedVar), detachedVar+"=1", "MINIBIRD_NO_UPDATE_CHECK=1")
	cmd.Stdout, cmd.Stderr = log, log
	cmd.Dir = db.Dir
	if err := startDetached(cmd); err != nil {
		return 1, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case err := <-exited:
			return 1, fmt.Errorf("the background server exited (%v):\n%s", err, tail(db.serveLog(), 20))
		case <-time.After(100 * time.Millisecond):
		}
		if si, _ := db.RunningServer(); si != nil && si.Minibird == cmd.Process.Pid {
			fmt.Printf("Firebird %s serving %s in the background (pid %d)\n", firebirdVersion, path, cmd.Process.Pid)
			printConnection(db, si.ConnectHost(), si.Port, o.listen != "" && listenRemote(o.listen))
			when := "\"minibird stop " + path + "\" stops it"
			if o.idle > 0 {
				when += fmt.Sprintf(", and so do %s without clients", shortDuration(o.idle))
			}
			fmt.Printf("%s; \"minibird logs %s\" shows its log.\n", when, path)
			return 0, nil
		}
		if time.Now().After(deadline) {
			return 1, fmt.Errorf("the background server didn't start in 30s:\n%s", tail(db.serveLog(), 20))
		}
	}
}

func listenRemote(listen string) bool {
	l, err := parseListen(listen)
	return err == nil && l.Remote
}

// openServeLog opens run/serve.log for appending, starting it afresh once
// it passes 1 MB.
func openServeLog(path string) (*os.File, error) {
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o600)
}

func cmdStop(args []string) (int, error) {
	if err := needArgs(args, 1, "stop <db.fbdb>"); err != nil {
		return 2, err
	}
	path := args[0]
	db, err := OpenDB(path, false, true)
	if err != nil {
		return 1, err
	}
	if err := db.Lock(); err == nil {
		db.Unlock()
		fmt.Printf("%s: no server is running\n", path)
		return 0, nil
	} else if !errors.Is(err, errInUse) {
		return 1, err
	}
	si, err := db.RunningServer()
	if err != nil {
		return 1, err
	}
	switch {
	case si == nil:
		if ei := db.RunningEmbedded(); ei != nil {
			return 1, fmt.Errorf("%s is open embedded by \"minibird run --embedded\" (pid %d), with no server: it's free when its command ends", path, ei.Minibird)
		}
		return 1, fmt.Errorf("%s is open in another minibird command, not a server", path)
	case si.Command == "run":
		return 1, fmt.Errorf("%s's server belongs to \"minibird run\" (pid %d): it stops when its command ends", path, si.Minibird)
	case si.Command == "dump":
		return 1, fmt.Errorf("%s's server is a \"minibird dump\"'s (pid %d): it stops when the dump ends", path, si.Minibird)
	}
	if err := os.WriteFile(db.stopRequest(), nil, 0o600); err != nil {
		return 1, err
	}
	// The server stops (up to stopWait), then serve exits and frees the lock.
	deadline := time.Now().Add(stopWait + 10*time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		if err := db.Lock(); err == nil {
			db.Unlock()
			os.Remove(db.stopRequest())
			fmt.Printf("Stopped %s's server\n", path)
			return 0, nil
		}
	}
	os.Remove(db.stopRequest())
	if si.Command == "" {
		return 1, fmt.Errorf("%s's server didn't stop: it was started by a minibird older than 0.4.8, which only Ctrl-C (or ending its process, pid %d) stops", path, si.PID)
	}
	return 1, fmt.Errorf("%s's server didn't stop in %s; see \"minibird logs %s\"", path, stopWait+10*time.Second, path)
}

func cmdLogs(args []string) (int, error) {
	fs := flagSet("logs")
	follow := fs.Bool("f", false, "keep printing new lines (Ctrl-C ends)")
	lines := fs.Int("n", 40, "lines of each log to show")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "logs [-f] [-n LINES] <db.fbdb>"); err != nil {
		return 2, err
	}
	db, err := OpenDB(args[0], false, true)
	if err != nil {
		return 1, err
	}
	logs := []string{db.serveLog(), filepath.Join(db.runDir(), "server.log"), filepath.Join(db.rootDir(), "firebird.log")}
	l := &logFollower{w: os.Stdout, dir: db.Dir, offsets: map[string]int64{}}
	shown := 0
	for _, path := range logs {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return 1, err
		}
		l.offsets[path] = int64(len(data))
		if text := lastLines(string(data), *lines); text != "" {
			l.header(path)
			fmt.Fprint(l.w, text)
			shown++
		}
	}
	if shown == 0 && !*follow {
		fmt.Printf("%s: no log yet\n", args[0])
	}
	if !*follow {
		return 0, nil
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	for {
		select {
		case <-sigs:
			return 0, nil
		case <-time.After(500 * time.Millisecond):
		}
		for _, path := range logs {
			if err := l.poll(path); err != nil {
				return 1, err
			}
		}
	}
}

// logFollower prints what was appended to several logs, with a header
// ("==> path <==", as tail does) whenever it moves to another file.
type logFollower struct {
	w       io.Writer
	dir     string // headers name the logs relative to it
	offsets map[string]int64
	last    string
}

func (l *logFollower) header(path string) {
	if l.last != "" {
		fmt.Fprintln(l.w)
	}
	name := path
	if rel, err := filepath.Rel(l.dir, path); err == nil {
		name = rel
	}
	fmt.Fprintf(l.w, "==> %s <==\n", name)
	l.last = path
}

func (l *logFollower) poll(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		l.offsets[path] = 0
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	off := l.offsets[path]
	if info.Size() < off { // started afresh
		off = 0
	}
	if info.Size() == off {
		return nil
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	l.offsets[path] = off + int64(len(data))
	if l.last != path {
		l.header(path)
	}
	_, err = l.w.Write(data)
	return err
}

// lastLines is the last n lines of text, ending with a newline.
func lastLines(text string, n int) string {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" || n <= 0 {
		return ""
	}
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n") + "\n"
}

// shortDuration writes 10m rather than 10m0s.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
