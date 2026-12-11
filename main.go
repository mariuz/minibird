// Command minibird is Firebird SQL as a single executable: a .fbdb directory
// is a database, used embedded or through a server minibird starts for it.
package main

import (
	"errors"
	"flag"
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

var version = "dev"

const usage = `minibird: Firebird SQL as a single executable

Usage:
  minibird <db.fbdb> [isql options]        open an SQL shell (creates the database)
  minibird init <db.fbdb>                  create a database
  minibird serve [--port N] [--listen ADDR] [--idle DURATION] <db.fbdb>
                                          run a server until Ctrl-C (or until it
                                          has had no client for DURATION, e.g. 10m)
  minibird run [--port N] [--listen ADDR] <db.fbdb> -- <command> [args]
                                          run a command with a server and its
                                          connection settings in the environment
  minibird sql <db.fbdb> [isql options]    open an SQL shell
  minibird schema <db.fbdb>                print the database's DDL
  minibird dump [--schema-only | --data-only] [--table T]... [-o file] <db.fbdb>
                                          print the schema and data as SQL
  minibird csv [--no-header] [-o file] <db.fbdb> <table | "SELECT ...">
                                          print a table or query as CSV
  minibird backup <db.fbdb> <file.fbk>     back up with gbak
  minibird restore [--replace] <file.fbk | file.sql | -> <db.fbdb>
                                          restore a gbak backup, or load an SQL
                                          script ("dump" output; "-" = stdin)
  minibird tool <db.fbdb> <program> [args] run gbak, gfix, gstat, nbackup, isql,
                                          fbsvcmgr or fbtracemgr; "@db" in args
                                          is replaced by the database
  minibird status <db.fbdb>                show whether a server is running
  minibird url <db.fbdb>                   print the running server's DATABASE_URL
  minibird env [--format sh|powershell|cmd|dotenv] <db.fbdb>
                                          print the running server's connection
                                          settings: eval "$(minibird env app.fbdb)"
  minibird passwd [--stdin] <db.fbdb>      give the database's user a new password
                                          (random, or read from standard input)
  minibird upgrade-db [--check] [--force] [--from old-minibird] <db.fbdb>
                                          bring a database to this minibird's
                                          Firebird on-disk structure
  minibird version                         show versions
  minibird update [--check] [--force] [vX.Y.Z]
                                          replace this binary with the latest
                                          (or the given) release

A database is a directory: minibird.json (settings and the SYSDBA password),
data.fdb, its own security database and firebird.conf (your server settings).
Without a server, commands open data.fdb directly (Firebird embedded). While
"serve" or "run" holds the database, other minibird commands use its server.

Servers listen on 127.0.0.1. --listen (or "listen" in minibird.json) takes
another IP address, such as 0.0.0.0 for every interface; a server reachable
from other machines requires encrypted connections (WireCrypt = Required).

Once a day minibird checks for a newer release in the background and says
so; MINIBIRD_AUTO_UPDATE=1 installs it instead, MINIBIRD_NO_UPDATE_CHECK=1
turns the check off.

Environment for "run" (and printed by "env"): DATABASE_URL, FIREBIRD_DSN, FIREBIRD_HOST,
FIREBIRD_PORT, FIREBIRD_DATABASE, ISC_USER, ISC_PASSWORD, MINIBIRD_CLIENT_LIB.
`

func main() {
	first := ""
	if len(os.Args) > 1 {
		first = os.Args[1]
	}
	finishCheck := startUpdateCheck(first)
	code, err := runMain(os.Args[1:])
	finishCheck()
	if err != nil {
		// A program minibird ran has already said why it failed; anything
		// else, including a wrapped program failure, is reported here.
		if _, plain := err.(*exec.ExitError); !plain {
			fmt.Fprintln(os.Stderr, "minibird:", err)
		}
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func runMain(args []string) (int, error) {
	if len(args) == 0 {
		fmt.Print(usage)
		return 2, nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Print(usage)
		return 0, nil
	case "version", "--version":
		fmt.Printf("minibird %s, Firebird %s\n", version, firebirdVersion)
		return 0, nil
	case "update":
		return cmdUpdate(rest)
	case "init":
		return cmdInit(rest)
	case "sql":
		return cmdSQL(rest)
	case "serve":
		return cmdServe(rest)
	case "run":
		return cmdRun(rest)
	case "schema":
		return cmdSchema(rest)
	case "backup":
		return cmdBackup(rest)
	case "restore":
		return cmdRestore(rest)
	case "tool":
		return cmdTool(rest)
	case "status":
		return cmdStatus(rest)
	case "url":
		return cmdURL(rest)
	case "env":
		return cmdEnv(rest)
	case "dump":
		return cmdDump(rest)
	case "csv":
		return cmdCSV(rest)
	case "passwd":
		return cmdPasswd(rest)
	case "upgrade-db":
		return cmdUpgradeDB(rest)
	}
	// The short form: "minibird app.fbdb". Anything else is a mistyped
	// command, not a new database.
	if strings.HasSuffix(cmd, ".fbdb") || fileExists(filepath.Join(cmd, "minibird.json")) {
		return cmdSQL(args)
	}
	return 2, fmt.Errorf("unknown command %q (a database name ends in .fbdb; see \"minibird help\")", cmd)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func needArgs(args []string, n int, what string) error {
	if len(args) < n {
		return fmt.Errorf("usage: minibird %s", what)
	}
	return nil
}

func cmdInit(args []string) (int, error) {
	if err := needArgs(args, 1, "init <db.fbdb>"); err != nil {
		return 2, err
	}
	if _, err := os.Stat(filepath.Join(args[0], "minibird.json")); err == nil {
		return 1, fmt.Errorf("%s already exists", args[0])
	}
	if _, err := OpenDB(args[0], true, true); err != nil {
		return 1, err
	}
	fmt.Printf("Created %s (Firebird %s)\n", args[0], firebirdVersion)
	return 0, nil
}

// openAcquired opens a database for a short command: embedded, or through
// the server another minibird process runs.
func openAcquired(path string, create bool) (*DB, string, error) {
	db, err := OpenDB(path, create, true)
	if err != nil {
		return nil, "", err
	}
	if err := db.Acquire(); err != nil {
		return nil, "", err
	}
	target, err := db.Target()
	return db, target, err
}

func cmdSQL(args []string) (int, error) {
	if err := needArgs(args, 1, "sql <db.fbdb> [isql options]"); err != nil {
		return 2, err
	}
	db, target, err := openAcquired(args[0], true)
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	isqlArgs := append([]string{"-ch", "UTF8", target}, args[1:]...)
	return exitCode(db.Tool("isql", isqlArgs, os.Stdin, os.Stdout, os.Stderr))
}

func cmdSchema(args []string) (int, error) {
	if err := needArgs(args, 1, "schema <db.fbdb>"); err != nil {
		return 2, err
	}
	db, target, err := openAcquired(args[0], false)
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	return exitCode(db.Tool("isql", []string{"-ch", "UTF8", "-x", target}, nil, os.Stdout, os.Stderr))
}

func cmdBackup(args []string) (int, error) {
	if err := needArgs(args, 2, "backup <db.fbdb> <file.fbk>"); err != nil {
		return 2, err
	}
	out, err := filepath.Abs(args[1])
	if err != nil {
		return 1, err
	}
	db, target, err := openAcquired(args[0], false)
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	return exitCode(db.Tool("gbak", []string{"-b", "-g", target, out}, nil, os.Stdout, os.Stderr))
}

func cmdRestore(args []string) (int, error) {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	replace := fs.Bool("replace", false, "replace the database's existing data")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 2, "restore [--replace] <file.fbk | file.sql | -> <db.fbdb>"); err != nil {
		return 2, err
	}
	in := args[0]
	script := in == "-" || strings.EqualFold(filepath.Ext(in), ".sql")
	if in != "-" {
		var err error
		if in, err = filepath.Abs(in); err != nil {
			return 1, err
		}
		if _, err := os.Stat(in); err != nil {
			return 1, err
		}
	}
	db, err := OpenDB(args[1], true, false)
	if err != nil {
		return 1, err
	}
	if err := db.Lock(); err != nil {
		return 1, fmt.Errorf("%w (stop its server first)", err)
	}
	defer db.Unlock()
	if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
		return 1, err
	}
	exists := fileExists(db.DataPath())
	if exists && !*replace {
		return 1, fmt.Errorf("%s has data; use --replace", args[1])
	}
	if script {
		return loadScript(db, in)
	}
	mode := "-c"
	if exists {
		mode = "-rep"
	}
	return exitCode(db.Tool("gbak", []string{mode, in, db.DataPath()}, nil, os.Stdout, os.Stderr))
}

// loadScript builds the database from an SQL script ("-" = standard input):
// a new, empty database next to data.fdb runs it, stopping at the first
// error, and replaces data.fdb only if it all succeeded.
func loadScript(db *DB, in string) (int, error) {
	src := io.Reader(os.Stdin)
	if in != "-" {
		f, err := os.Open(in)
		if err != nil {
			return 1, err
		}
		defer f.Close()
		src = f
	}
	tmp := filepath.Join(db.runDir(), "restore.fdb")
	os.Remove(tmp)
	defer os.Remove(tmp)
	create := fmt.Sprintf("create database '%s' default character set %s;\ncommit;\n",
		strings.ReplaceAll(tmp, "'", "''"), db.Cfg.Charset)
	if err := db.isqlScript("", create); err != nil {
		return 1, fmt.Errorf("creating the database: %w", err)
	}
	// -b: stop at the first error; isql's own messages go to the terminal.
	if err := db.Tool("isql", []string{"-q", "-b", "-ch", "UTF8", tmp}, src, os.Stdout, os.Stderr); err != nil {
		code, _ := exitCode(err)
		return code, fmt.Errorf("loading the script stopped at an error; %s is unchanged", db.Dir)
	}
	if err := os.Rename(tmp, db.DataPath()); err != nil {
		return 1, err
	}
	return 0, nil
}

var tools = map[string]bool{"gbak": true, "gfix": true, "gstat": true, "nbackup": true,
	"isql": true, "fbsvcmgr": true, "fbtracemgr": true}

func cmdTool(args []string) (int, error) {
	if err := needArgs(args, 2, "tool <db.fbdb> <program> [args]"); err != nil {
		return 2, err
	}
	if !tools[args[1]] {
		return 2, fmt.Errorf("unknown program %q", args[1])
	}
	db, target, err := openAcquired(args[0], false)
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	toolArgs := make([]string, 0, len(args)-2)
	for _, a := range args[2:] {
		if a == "@db" {
			a = target
		}
		toolArgs = append(toolArgs, a)
	}
	return exitCode(db.Tool(args[1], toolArgs, os.Stdin, os.Stdout, os.Stderr))
}

func cmdStatus(args []string) (int, error) {
	if err := needArgs(args, 1, "status <db.fbdb>"); err != nil {
		return 2, err
	}
	db, err := OpenDB(args[0], false, true)
	if err != nil {
		return 1, err
	}
	if err := db.Lock(); err == nil {
		db.Unlock()
		fmt.Printf("%s: no server (opened embedded by commands)\n", args[0])
		return 0, nil
	}
	si, err := db.RunningServer()
	if err != nil {
		return 1, err
	}
	if si == nil {
		fmt.Printf("%s: in use by another minibird process\n", args[0])
		return 0, nil
	}
	fmt.Printf("%s: server pid %d on %s, database alias %q\n", args[0], si.PID,
		net.JoinHostPort(si.ConnectHost(), strconv.Itoa(si.Port)), db.Alias())
	return 0, nil
}

// serverFlags reads serve's and run's --port and --listen, and serve's
// --idle (withIdle).
func serverFlags(name string, args []string, withIdle bool) (port int, listen string, idle time.Duration, rest []string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	p := fs.Int("port", 0, "TCP port (default: minibird.json's, else a free one)")
	l := fs.String("listen", "", "IP address to listen on (default: minibird.json's, else 127.0.0.1)")
	var i *string
	if withIdle {
		i = fs.String("idle", "", "stop after this long without clients, e.g. 30s, 10m or 1h")
	}
	if err := fs.Parse(args); err != nil {
		return 0, "", 0, nil, err
	}
	if *l != "" {
		if _, err := parseListen(*l); err != nil {
			return 0, "", 0, nil, err
		}
	}
	if i != nil && *i != "" {
		if idle, err = time.ParseDuration(*i); err != nil || idle <= 0 {
			return 0, "", 0, nil, fmt.Errorf("--idle %q: give a duration such as 30s, 10m or 1h", *i)
		}
	}
	return *p, *l, idle, fs.Args(), nil
}

func startFor(path string, port int, listen string) (*DB, *Server, error) {
	db, err := OpenDB(path, true, true)
	if err != nil {
		return nil, nil, err
	}
	if err := db.Lock(); err != nil {
		return nil, nil, err
	}
	s, err := db.StartServer(port, listen)
	if err != nil {
		db.Unlock()
		return nil, nil, err
	}
	return db, s, nil
}

func cmdServe(args []string) (int, error) {
	port, listen, idle, args, err := serverFlags("serve", args, true)
	if err != nil {
		return 2, err
	}
	if err := needArgs(args, 1, "serve [--port N] [--listen ADDR] [--idle DURATION] <db.fbdb>"); err != nil {
		return 2, err
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	db, s, err := startFor(args[0], port, listen)
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	host := s.Listen.LocalHost()
	fmt.Printf("Firebird %s serving %s on %s\n", firebirdVersion, args[0], net.JoinHostPort(s.Listen.Bind, strconv.Itoa(s.Port)))
	fmt.Printf("  isql:         isql -user %s -password %s %s/%d:%s\n", db.Cfg.User, db.Cfg.Password, fbHost(host), s.Port, db.Alias())
	fmt.Printf("  DATABASE_URL: firebird://%s:%s@%s/%s\n", db.Cfg.User, db.Cfg.Password, net.JoinHostPort(host, strconv.Itoa(s.Port)), db.Alias())
	if s.Listen.Remote {
		fmt.Println("  Reachable from other machines (use this machine's address); connections must be")
		fmt.Println("  encrypted (WireCrypt = Required), which Firebird 3+ clients do by default.")
		fmt.Println("  Anyone who can reach the port can try the password: change it with \"minibird passwd\".")
	}
	var quiet <-chan time.Duration
	if idle > 0 {
		quiet = db.watchIdle(s, idle)
		fmt.Printf("Ctrl-C stops it, and so do %s without clients.\n", idle)
	} else {
		fmt.Println("Ctrl-C stops it.")
	}
	select {
	case <-sigs:
		fmt.Println("Stopping")
		return 0, s.Stop()
	case quietFor := <-quiet:
		fmt.Println(idleMessage(quietFor))
		return 0, s.Stop()
	case err := <-s.Done():
		return 1, fmt.Errorf("firebird server exited: %v", err)
	}
}

func cmdRun(args []string) (int, error) {
	port, listen, _, args, err := serverFlags("run", args, false)
	if err != nil {
		return 2, err
	}
	if len(args) >= 2 && args[1] == "--" {
		args = append(args[:1], args[2:]...)
	}
	if err := needArgs(args, 2, "run [--port N] [--listen ADDR] <db.fbdb> -- <command> [args]"); err != nil {
		return 2, err
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	db, s, err := startFor(args[0], port, listen)
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	child := exec.Command(args[1], args[2:]...)
	child.Env = db.ClientEnv(s.Listen.LocalHost(), s.Port)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		s.Stop()
		return 1, err
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	var childErr error
wait:
	for {
		select {
		case sig := <-sigs:
			// The terminal sends Ctrl-C to the child itself; pass on others.
			if sig != os.Interrupt {
				child.Process.Signal(sig)
			}
		case childErr = <-done:
			break wait
		}
	}
	if err := s.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, "minibird:", err)
	}
	return exitCode(childErr)
}

func exitCode(err error) (int, error) {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), err
		}
		return exit.ExitCode(), err
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}
