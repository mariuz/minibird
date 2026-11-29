package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Server is a Firebird server this process started for its database.
type Server struct {
	db     *DB
	cmd    *exec.Cmd
	Port   int
	Listen Listen
	done   chan error
}

// StartServer starts the database's server. The caller holds the lock.
// port 0 takes the configured port, or a free one; listen "" takes the
// configured address, or 127.0.0.1.
func (db *DB) StartServer(port int, listen string) (*Server, error) {
	if db.lock == nil {
		return nil, errInUse
	}
	if listen == "" {
		listen = db.Cfg.Listen
	}
	l, err := parseListen(listen)
	if err != nil {
		return nil, err
	}
	if port == 0 {
		port = db.Cfg.Port
	}
	if port == 0 {
		if port, err = freePort(l.Bind); err != nil {
			return nil, err
		}
	}
	if err := db.prepareRoot(port, l); err != nil {
		return nil, err
	}
	logPath := filepath.Join(db.runDir(), "server.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer logFile.Close()
	cmd := exec.Command(db.bin("firebird"), serverArgs...)
	cmd.Env = db.Env()
	cmd.Stdout, cmd.Stderr = logFile, logFile
	// Own process group: Ctrl-C reaches minibird, which stops the server
	// after the program it runs; where the system allows, the server also
	// ends if minibird dies.
	configureServer(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if err := afterServerStart(cmd); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, err
	}
	s := &Server{db: db, cmd: cmd, Port: port, Listen: l, done: make(chan error, 1)}
	go func() { s.done <- cmd.Wait() }()

	addr := net.JoinHostPort(l.LocalHost(), strconv.Itoa(port))
	deadline := time.Now().Add(15 * time.Second)
	for {
		if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			c.Close()
			break
		}
		select {
		case err := <-s.done:
			return nil, fmt.Errorf("firebird server exited (%v):\n%s", err, tail(logPath, 20))
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			s.Stop()
			return nil, fmt.Errorf("firebird server did not listen on %s:\n%s", addr, tail(logPath, 20))
		}
	}
	data, _ := json.Marshal(ServerInfo{PID: cmd.Process.Pid, Port: port, Host: l.LocalHost()})
	if err := os.WriteFile(db.serverJSON(), data, 0o600); err != nil {
		s.Stop()
		return nil, err
	}
	return s, nil
}

// Stop shuts the server down and waits for it.
func (s *Server) Stop() error {
	os.Remove(s.db.serverJSON())
	askToStop(s.cmd.Process)
	select {
	case <-s.done:
		return nil
	case <-time.After(stopWait):
		s.cmd.Process.Kill()
		<-s.done
		return fmt.Errorf("firebird server did not stop in %v; killed", stopWait)
	}
}

// Done delivers the server's exit when it ends on its own.
func (s *Server) Done() <-chan error { return s.done }

func freePort(bind string) (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(bind, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func tail(path string, n int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// ClientEnv is the environment for an application using the server.
func (db *DB) ClientEnv(host string, port int) []string {
	env := withoutVars(os.Environ(), "ISC_USER", "ISC_PASSWORD", "FIREBIRD_HOST", "FIREBIRD_PORT",
		"FIREBIRD_DATABASE", "FIREBIRD_DSN", "DATABASE_URL", "MINIBIRD_CLIENT_LIB")
	alias := db.Alias()
	return append(env,
		"ISC_USER="+db.Cfg.User,
		"ISC_PASSWORD="+db.Cfg.Password,
		"FIREBIRD_HOST="+host,
		"FIREBIRD_PORT="+strconv.Itoa(port),
		"FIREBIRD_DATABASE="+alias,
		fmt.Sprintf("FIREBIRD_DSN=%s/%d:%s", fbHost(host), port, alias),
		fmt.Sprintf("DATABASE_URL=firebird://%s:%s@%s/%s", db.Cfg.User, db.Cfg.Password, net.JoinHostPort(host, strconv.Itoa(port)), alias),
		"MINIBIRD_CLIENT_LIB="+filepath.Join(db.rt, clientLib),
	)
}
