package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// clientVarNames are the variables clientVars sets, in its order.
var clientVarNames = []string{"DATABASE_URL", "FIREBIRD_DSN", "FIREBIRD_HOST", "FIREBIRD_PORT",
	"FIREBIRD_DATABASE", "ISC_USER", "ISC_PASSWORD", "MINIBIRD_CLIENT_LIB"}

// clientVars are the connection settings of the server at host:port, as
// NAME=value: what "run" gives its command and "env" prints.
func (db *DB) clientVars(host string, port int) []string {
	alias := db.Alias()
	return []string{
		"DATABASE_URL=" + db.databaseURL(host, port),
		fmt.Sprintf("FIREBIRD_DSN=%s/%d:%s", fbHost(host), port, alias),
		"FIREBIRD_HOST=" + host,
		"FIREBIRD_PORT=" + strconv.Itoa(port),
		"FIREBIRD_DATABASE=" + alias,
		"ISC_USER=" + db.Cfg.User,
		"ISC_PASSWORD=" + db.Cfg.Password,
		"MINIBIRD_CLIENT_LIB=" + filepath.Join(db.rt, clientLib),
	}
}

// databaseURL is firebird://user:password@host:port/alias, with the user
// and password escaped as a URL needs (a password from "passwd --stdin"
// can hold any character).
func (db *DB) databaseURL(host string, port int) string {
	u := url.URL{
		Scheme: "firebird",
		User:   url.UserPassword(db.Cfg.User, db.Cfg.Password),
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		Path:   "/" + db.Alias(),
	}
	return u.String()
}

// ClientEnv is the environment for an application using the server.
func (db *DB) ClientEnv(host string, port int) []string {
	return append(withoutVars(os.Environ(), clientVarNames...), db.clientVars(host, port)...)
}

var errNoServer = errors.New("no server is running")

// runningServer opens a database and finds its running server, with what to
// do when there is none.
func runningServer(path string) (*DB, *ServerInfo, error) {
	db, err := OpenDB(path, false, true)
	if err != nil {
		return nil, nil, err
	}
	if err := db.Lock(); err == nil {
		db.Unlock()
		return nil, nil, fmt.Errorf("%w for %s: start one with \"minibird serve %s\", or use \"minibird run %s -- <command>\"",
			errNoServer, path, path, path)
	} else if !errors.Is(err, errInUse) {
		return nil, nil, err
	}
	si, err := db.RunningServer()
	if err != nil {
		return nil, nil, err
	}
	if si == nil {
		return nil, nil, fmt.Errorf("%w for %s: another minibird command has it open", errNoServer, path)
	}
	return db, si, nil
}

func cmdURL(args []string) (int, error) {
	if err := needArgs(args, 1, "url <db.fbdb>"); err != nil {
		return 2, err
	}
	db, si, err := runningServer(args[0])
	if err != nil {
		return 1, err
	}
	fmt.Println(db.databaseURL(si.ConnectHost(), si.Port))
	return 0, nil
}

func cmdEnv(args []string) (int, error) {
	fs := flagSet("env")
	def := "sh"
	if runtime.GOOS == "windows" {
		def = "powershell"
	}
	format := fs.String("format", def, "sh, powershell, cmd or dotenv")
	embedded := fs.Bool("embedded", false, "the variables of run --embedded: programs open the database themselves, without a server")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "env [--embedded] [--format sh|powershell|cmd|dotenv] <db.fbdb>"); err != nil {
		return 2, err
	}
	switch *format {
	case "sh", "powershell", "cmd", "dotenv":
	default:
		return 2, fmt.Errorf("unknown --format %q: sh, powershell, cmd or dotenv", *format)
	}
	if *embedded {
		vars, err := envEmbedded(args[0])
		if err != nil {
			return 1, err
		}
		// A server's variables from an earlier "minibird env" would send
		// programs to a server that isn't there.
		if err := writeUnset(os.Stdout, *format, serverVarNames); err != nil {
			return 1, err
		}
		if err := writeEnv(os.Stdout, *format, vars); err != nil {
			return 1, err
		}
		return 0, nil
	}
	db, si, err := runningServer(args[0])
	if err != nil {
		return 1, err
	}
	if err := writeEnv(os.Stdout, *format, db.clientVars(si.ConnectHost(), si.Port)); err != nil {
		return 1, err
	}
	return 0, nil
}

// writeUnset prints how the given shell removes variables (dotenv files
// can't: nothing).
func writeUnset(w io.Writer, format string, names []string) error {
	for _, name := range names {
		var line string
		switch format {
		case "sh":
			line = "unset " + name
		case "powershell":
			line = "Remove-Item Env:" + name + " -ErrorAction SilentlyContinue"
		case "cmd":
			line = `set "` + name + `="`
		default:
			continue
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// writeEnv prints NAME=value pairs as the given shell sets them.
func writeEnv(w io.Writer, format string, vars []string) error {
	for _, kv := range vars {
		name, value, _ := strings.Cut(kv, "=")
		var line string
		switch format {
		case "sh":
			line = "export " + name + "=" + shQuote(value)
		case "powershell":
			line = "$env:" + name + " = '" + strings.ReplaceAll(value, "'", "''") + "'"
		case "cmd":
			// set "NAME=value" takes everything up to the last quote; cmd
			// still expands %VAR% and, in some settings, !VAR!.
			if strings.ContainsAny(value, "%!\"") {
				return fmt.Errorf("%s has a character cmd can't take (%%, ! or \"): use --format powershell", name)
			}
			line = `set "` + name + "=" + value + `"`
		case "dotenv":
			line = name + "=" + dotenvQuote(value)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// shQuote quotes a value for POSIX shells.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// dotenvQuote quotes a value for .env files: single quotes, which dotenv
// readers take literally, or double quotes when the value has a single quote.
func dotenvQuote(s string) string {
	if !strings.Contains(s, "'") {
		return "'" + s + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`)
	return `"` + r.Replace(s) + `"`
}
