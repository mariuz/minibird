package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

// embeddedVarNames are the variables embeddedEnv sets on top of db.Env().
var embeddedVarNames = []string{"FIREBIRD_DSN", "FIREBIRD_DATABASE", "MINIBIRD_CLIENT_LIB", "MINIBIRD_EMBEDDED"}

// embeddedEnv is the environment for a program that opens the database
// itself: Firebird's client library, given a file name instead of
// host/port:database, loads the engine in the program's process. FIREBIRD
// points it at the database's own root (its firebird.conf, plugins and
// security database), FIREBIRD_LOCK at the lock files minibird's tools use.
// No server, so no DATABASE_URL, FIREBIRD_HOST or FIREBIRD_PORT.
func (db *DB) embeddedEnv() []string {
	// db.Env() sets FIREBIRD, the lock and temp directories, ISC_USER and
	// ISC_PASSWORD; a server's variables from the caller's environment go.
	env := withoutVars(db.Env(), append(serverVarNames, embeddedVarNames...)...)
	return append(env, db.embeddedOwnVars()...)
}

// serverVarNames are a server's connection variables, which embedded
// programs don't get.
var serverVarNames = []string{"DATABASE_URL", "FIREBIRD_HOST", "FIREBIRD_PORT"}

func (db *DB) embeddedOwnVars() []string {
	return []string{
		"FIREBIRD_DSN=" + db.DataPath(),
		"FIREBIRD_DATABASE=" + db.DataPath(),
		"MINIBIRD_CLIENT_LIB=" + filepath.Join(db.rt, clientLib),
		"MINIBIRD_EMBEDDED=1",
	}
}

// embeddedShellVars are what "env --embedded" prints: run --embedded's
// variables. The library search path, which would change every program
// started from that shell, only where Firebird needs it (macOS, for ICU);
// on Linux and Windows the libraries find each other.
func (db *DB) embeddedShellVars() []string {
	vars := append(db.firebirdVars(), db.embeddedOwnVars()...)
	if embeddedNeedsLibPath {
		lib := filepath.Join(db.rt, libDir)
		if old := os.Getenv(libPathVar); old != "" {
			lib += string(os.PathListSeparator) + old
		}
		vars = append(vars, libPathVar+"="+lib)
	}
	return vars
}

// envEmbedded prepares the database for programs that open it themselves
// and returns their variables, for "env --embedded". Unlike run --embedded,
// nothing holds the database afterwards: Firebird itself refuses a second
// process (a server, another program) while one has the file open.
func envEmbedded(path string) ([]string, error) {
	db, err := OpenDB(path, false, true)
	if err != nil {
		return nil, err
	}
	if err := db.Lock(); err != nil {
		if errors.Is(err, errInUse) {
			if si, _ := db.RunningServer(); si != nil {
				return nil, fmt.Errorf("%s has a running server: use \"minibird env %s\" for its connection settings", path, path)
			}
			return nil, fmt.Errorf("%s is in use by another minibird command: --embedded needs the database to itself", path)
		}
		return nil, err
	}
	defer db.Unlock()
	if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
		return nil, err
	}
	return db.embeddedShellVars(), nil
}

// EmbeddedInfo is run/embedded.json, written while "run --embedded" has the
// database: what status and stop report.
type EmbeddedInfo struct {
	Minibird int    `json:"minibird"`
	Started  string `json:"started"`
}

func (db *DB) embeddedJSON() string { return filepath.Join(db.runDir(), "embedded.json") }

// RunningEmbedded is the "run --embedded" that has the database, if any.
func (db *DB) RunningEmbedded() *EmbeddedInfo {
	data, err := os.ReadFile(db.embeddedJSON())
	if err != nil {
		return nil
	}
	var ei EmbeddedInfo
	if json.Unmarshal(data, &ei) != nil {
		return nil
	}
	return &ei
}

// runEmbedded runs a command that opens the database itself. minibird holds
// the database's lock meanwhile, so no server or other minibird command
// opens it at the same time: Firebird lets one process at a time open a
// database embedded.
func runEmbedded(path string, argv []string) (int, error) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	db, err := OpenDB(path, true, true)
	if err != nil {
		return 1, err
	}
	if err := db.Lock(); err != nil {
		if errors.Is(err, errInUse) {
			return 1, fmt.Errorf("%s is in use (a server, or another minibird command): --embedded needs the database to itself, so stop its server first, or use \"minibird run\" without --embedded", path)
		}
		return 1, err
	}
	defer db.Unlock()
	if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
		return 1, err
	}
	data, _ := json.Marshal(EmbeddedInfo{Minibird: os.Getpid(), Started: time.Now().Format(time.RFC3339)})
	if err := os.WriteFile(db.embeddedJSON(), data, 0o600); err != nil {
		return 1, err
	}
	defer os.Remove(db.embeddedJSON())
	childErr, err := runChild(argv, db.embeddedEnv(), sigs)
	if err != nil {
		return 1, err
	}
	return exitCode(childErr)
}
