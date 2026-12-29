// Command minibird is Firebird SQL as a single executable: a .fbdb directory
// is a database, used embedded or through a server minibird starts for it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

const usage = `minibird: Firebird SQL as a single executable

Usage:
  minibird <db.fbdb> [isql options]        open an SQL shell (creates the database)
  minibird init [--firebird 4] <db.fbdb>   create a database (with Firebird 4:
                                          downloaded once, see "versions")
  minibird serve [--port N] [--listen ADDR] [--idle DURATION] [--detach] <db.fbdb>
                                          run a server until Ctrl-C (or until it
                                          has had no client for DURATION, e.g. 10m);
                                          --detach: in the background, idle 10m
  minibird stop <db.fbdb>                  stop the database's server
  minibird logs [-f] [-n LINES] <db.fbdb>  show (or follow) the server's logs
  minibird run [--port N] [--listen ADDR] [--embedded] <db.fbdb> -- <command> [args]
                                          run a command with a server and its
                                          connection settings in the environment;
                                          --embedded: no server, the command opens
                                          the database itself (drivers that load
                                          Firebird's client library)
  minibird sql <db.fbdb> [isql options]    open an SQL shell
  minibird schema <db.fbdb>                print the database's DDL
  minibird dump [--schema-only | --data-only] [--table T]... [-o file] <db.fbdb>
                                          print the schema and data as SQL
  minibird csv [--no-header] [-o file] <db.fbdb> <table | "SELECT ...">
                                          print a table or query as CSV
  minibird clone <db.fbdb> <new.fbdb>      copy a database, also while it runs
  minibird backup <db.fbdb> <file.fbk>     back up with gbak
  minibird restore [--replace] <file.fbk | file.sql | -> <db.fbdb>
                                          restore a gbak backup, or load an SQL
                                          script ("dump" output; "-" = stdin)
  minibird tool <db.fbdb> <program> [args] run gbak, gfix, gstat, nbackup, isql,
                                          fbsvcmgr or fbtracemgr; "@db" in args
                                          is replaced by the database
  minibird status <db.fbdb>                show whether a server is running, and
                                          its clients (exit 0; 3: no server)
  minibird url <db.fbdb>                   print the running server's DATABASE_URL
  minibird env [--embedded] [--format sh|powershell|cmd|dotenv] <db.fbdb>
                                          print the running server's connection
                                          settings: eval "$(minibird env app.fbdb)";
                                          --embedded: run --embedded's, for
                                          programs that open the database themselves
  minibird passwd [--stdin] <db.fbdb>      give the database's user a new password
                                          (random, or read from standard input)
  minibird upgrade-db [--check] [--force] [--from old-minibird] <db.fbdb>
                                          bring a database to this minibird's
                                          Firebird on-disk structure
  minibird version                         show versions
  minibird versions                        list the Firebird versions minibird runs
  minibird fetch [--file archive] <4>      download Firebird 4 for its databases
  minibird prune [--dry-run]               delete Firebird runtimes of other
                                          minibird versions from the cache
  minibird update [--check] [--force] [vX.Y.Z]
                                          replace this binary with the latest
                                          (or the given) release

A database is a directory: minibird.json (settings, user and password),
data.fdb, its own security database and firebird.conf (your server settings).
Without a server, commands open data.fdb directly (Firebird embedded). While
"serve" or "run" holds the database, other minibird commands use its server.

A new database's user is SYSDBA with a random password. As in Firebird's
Docker image, FIREBIRD_USER and FIREBIRD_PASSWORD make another user its owner,
FIREBIRD_ROOT_PASSWORD sets SYSDBA's password, FIREBIRD_DATABASE_PAGE_SIZE
and FIREBIRD_DATABASE_DEFAULT_CHARSET (default UTF8) shape the file; each
can also be read from the file that <name>_FILE names.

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
	case "stop":
		return cmdStop(rest)
	case "logs":
		return cmdLogs(rest)
	case "prune":
		return cmdPrune(rest)
	case "versions":
		return cmdVersions(rest)
	case "fetch":
		return cmdFetch(rest)
	case "clone":
		return cmdClone(rest)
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
	fs := flagSet("init")
	major := fs.Int("firebird", 0, "the Firebird major version (4, or the built-in one)")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "init [--firebird 4] <db.fbdb>"); err != nil {
		return 2, err
	}
	if _, err := os.Stat(filepath.Join(args[0], "minibird.json")); err == nil {
		return 1, fmt.Errorf("%s already exists", args[0])
	}
	if *major != 0 {
		if _, _, err := engineFor(*major); err != nil {
			return 1, err
		}
	}
	s, err := firebirdEnv()
	if err != nil {
		return 1, err
	}
	s.Engine = *major
	db, err := openDB(args[0], true, true, &s)
	if err != nil {
		return 1, err
	}
	if db.Cfg.User == "SYSDBA" {
		fmt.Printf("Created %s (Firebird %s)\n", args[0], db.fb)
	} else {
		fmt.Printf("Created %s (Firebird %s, owned by %s)\n", args[0], db.fb, db.Cfg.User)
	}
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
	if err := db.isqlScript("", createDatabaseSQL(tmp, db.Cfg.PageSize, db.Cfg.Charset)); err != nil {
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

// serverOpts are serve's and run's flags.
type serverOpts struct {
	port     int
	listen   string
	idle     time.Duration // 0: none
	detach   bool
	idleSet  bool // --idle given (for --detach's default)
	embedded bool // run --embedded
}

// serverFlags reads serve's and run's --port and --listen, and serve's
// --idle and --detach (forServe).
func serverFlags(name string, args []string, forServe bool) (o serverOpts, rest []string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	p := fs.Int("port", 0, "TCP port (default: minibird.json's, else a free one)")
	l := fs.String("listen", "", "IP address to listen on (default: minibird.json's, else 127.0.0.1)")
	var i *string
	var d, e *bool
	if !forServe {
		e = fs.Bool("embedded", false, "no server: the command opens data.fdb itself, through Firebird's client library")
	}
	if forServe {
		i = fs.String("idle", "", "stop after this long without clients, e.g. 30s, 10m or 1h; 0 or off: never")
		d = fs.Bool("detach", false, "run in the background (stopping after "+detachIdle.String()+" without clients unless --idle says otherwise)")
	}
	if err := fs.Parse(args); err != nil {
		return o, nil, err
	}
	o.port, o.listen = *p, *l
	if *l != "" {
		if _, err := parseListen(*l); err != nil {
			return o, nil, err
		}
	}
	if d != nil {
		o.detach = *d
	}
	if e != nil {
		o.embedded = *e
	}
	if i != nil && *i != "" {
		o.idleSet = true
		if *i != "0" && *i != "off" {
			if o.idle, err = time.ParseDuration(*i); err != nil || o.idle <= 0 {
				return o, nil, fmt.Errorf("--idle %q: give a duration such as 30s, 10m or 1h, or off", *i)
			}
		}
	}
	return o, fs.Args(), nil
}

func startFor(path string, port int, listen, command string) (*DB, *Server, error) {
	db, err := OpenDB(path, true, true)
	if err != nil {
		return nil, nil, err
	}
	if err := db.Lock(); err != nil {
		return nil, nil, err
	}
	s, err := db.StartServer(port, listen, command)
	if err != nil {
		db.Unlock()
		return nil, nil, err
	}
	return db, s, nil
}

func cmdRun(args []string) (int, error) {
	o, args, err := serverFlags("run", args, false)
	if err != nil {
		return 2, err
	}
	if len(args) >= 2 && args[1] == "--" {
		args = append(args[:1], args[2:]...)
	}
	if err := needArgs(args, 2, "run [--port N] [--listen ADDR] [--embedded] <db.fbdb> -- <command> [args]"); err != nil {
		return 2, err
	}
	if o.embedded {
		if o.port != 0 || o.listen != "" {
			return 2, errors.New("--embedded starts no server: leave out --port and --listen")
		}
		return runEmbedded(args[0], args[1:])
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	db, s, err := startFor(args[0], o.port, o.listen, "run")
	if err != nil {
		return 1, err
	}
	defer db.Unlock()
	childErr, err := runChild(args[1:], db.ClientEnv(s.Listen.LocalHost(), s.Port), sigs)
	if err := s.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, "minibird:", err)
	}
	if err != nil {
		return 1, err
	}
	return exitCode(childErr)
}

// runChild runs a command to its end, passing on the signals minibird gets
// (but Ctrl-C, which the terminal sends the command itself). err is a
// failure to start it; childErr is how it ended.
func runChild(argv, env []string, sigs <-chan os.Signal) (childErr, err error) {
	child := exec.Command(argv[0], argv[1:]...)
	child.Env = env
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	for {
		select {
		case sig := <-sigs:
			if sig != os.Interrupt {
				child.Process.Signal(sig)
			}
		case childErr = <-done:
			return childErr, nil
		}
	}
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
