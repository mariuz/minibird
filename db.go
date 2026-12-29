package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Config is a database's minibird.json.
type Config struct {
	Firebird string `json:"firebird"` // version that created the database
	User     string `json:"user"`
	Password string `json:"password"`
	Port     int    `json:"port"`               // 0: a free port each time the server starts
	Listen   string `json:"listen,omitempty"`   // server address; "" is 127.0.0.1
	Security string `json:"security,omitempty"` // security database file; "" is security5.fdb
	Charset  string `json:"charset"`
	PageSize int    `json:"page_size,omitempty"` // chosen at creation; 0 is Firebird's default
}

// DB is an open .fbdb directory.
type DB struct {
	Dir  string // absolute
	Cfg  Config
	rt   string // extracted runtime of the database's engine
	fb   string // that engine's full version
	lock *os.File
	// skipODS: Lock doesn't check the files' ODS (upgrade-db's own use).
	skipODS bool
}

// ServerInfo is run/server.json, written while a server runs.
type ServerInfo struct {
	PID  int    `json:"pid"`
	Port int    `json:"port"`
	Host string `json:"host,omitempty"` // where local clients connect; "" is 127.0.0.1
	// The minibird process that started the server, and its command
	// ("serve" or "run"); empty in files from minibird 0.4.7 and older.
	Minibird int    `json:"minibird,omitempty"`
	Command  string `json:"command,omitempty"`
	Started  string `json:"started,omitempty"` // RFC 3339
}

// ConnectHost is where this machine's clients reach the server.
func (si *ServerInfo) ConnectHost() string {
	if si.Host == "" {
		return "127.0.0.1"
	}
	return si.Host
}

var errNotDB = errors.New("not a minibird database (no minibird.json)")

func (db *DB) cfgPath() string  { return filepath.Join(db.Dir, "minibird.json") }
func (db *DB) DataPath() string { return filepath.Join(db.Dir, "data.fdb") }
func (db *DB) secPath() string {
	name := db.Cfg.Security
	if name == "" {
		name = "security5.fdb" // databases made before minibird recorded it
	}
	return filepath.Join(db.Dir, name)
}
func (db *DB) userConf() string   { return filepath.Join(db.Dir, "firebird.conf") }
func (db *DB) runDir() string     { return filepath.Join(db.Dir, "run") }
func (db *DB) rootDir() string    { return filepath.Join(db.runDir(), "root") }
func (db *DB) serverJSON() string { return filepath.Join(db.runDir(), "server.json") }
func (db *DB) lockDir() string    { return lockDir(db.rt, db.runDir()) }
func (db *DB) bin(name string) string {
	return toolPath(db.rt, name)
}

// Alias is the name clients use for the database on the server.
func (db *DB) Alias() string {
	name := strings.TrimSuffix(filepath.Base(db.Dir), filepath.Ext(db.Dir))
	name = regexp.MustCompile(`[^A-Za-z0-9_]`).ReplaceAllString(name, "_")
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		name = "db_" + name
	}
	return name
}

// OpenDB opens the database at path. With create, a missing database is
// created (an empty database file unless withData is false, for restores),
// with the settings of firebirdEnv.
func OpenDB(path string, create, withData bool) (*DB, error) {
	return openDB(path, create, withData, nil)
}

// openDB is OpenDB; a new database takes settings, or with nil the
// environment's.
func openDB(path string, create, withData bool, settings *newDBSettings) (*DB, error) {
	db, err := openConfig(path)
	switch {
	case err == nil:
		// The engine that made it (Firebird 4 databases keep Firebird 4).
		if db.rt, db.fb, err = engineRuntime(db.Cfg.Firebird, true); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return db, nil
	case !errors.Is(err, errNotDB) || db == nil:
		return nil, err
	case !create:
		return nil, err
	}
	abs := db.Dir
	if entries, _ := os.ReadDir(abs); len(entries) > 0 {
		return nil, fmt.Errorf("%s: %w, and the directory is not empty", path, errNotDB)
	}
	var s newDBSettings
	if settings != nil {
		s = *settings
	} else if s, err = firebirdEnv(); err != nil {
		return nil, err
	}
	if db.rt, db.fb, err = engineRuntime(strconv.Itoa(s.Engine), false); err != nil {
		return nil, err
	}
	return db, db.initialize(withData, s)
}

// openConfig reads the database's minibird.json, without choosing its
// engine; when there is none, the error is errNotDB and db has only Dir.
func openConfig(path string) (*DB, error) {
	abs, err := realPath(path)
	if err != nil {
		return nil, err
	}
	db := &DB{Dir: abs}
	data, err := os.ReadFile(db.cfgPath())
	if errors.Is(err, os.ErrNotExist) {
		return db, fmt.Errorf("%s: %w", path, errNotDB)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &db.Cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", db.cfgPath(), err)
	}
	return db, nil
}

// useBuiltin switches db to this minibird's own engine (upgrade-db).
func (db *DB) useBuiltin() error {
	rt, err := runtimeDir()
	if err != nil {
		return err
	}
	db.rt, db.fb = rt, firebirdVersion
	return nil
}

// realPath is path made absolute with symbolic links resolved (also in the
// parent of a directory still to be created). Firebird resolves them in the
// paths of its config files, so ours must match: on macOS /tmp and /var are
// links to /private/...
func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil || runtime.GOOS == "windows" {
		return abs, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return abs, nil
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

func (db *DB) initialize(withData bool, s newDBSettings) error {
	s, err := s.resolve()
	if err != nil {
		return err
	}
	db.Cfg = Config{Firebird: db.fb, User: s.User, Password: s.Password, Charset: s.Charset, PageSize: s.PageSize}
	if err := os.MkdirAll(db.Dir, 0o700); err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(db.Dir)
		}
	}()
	sec, err := runtimeSecurity(db.rt)
	if err != nil {
		return err
	}
	db.Cfg.Security = sec
	if err := copyFile(filepath.Join(db.rt, sec), db.secPath(), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(db.userConf(), []byte(userConfTemplate), 0o644); err != nil {
		return err
	}
	if err := db.Lock(); err != nil {
		return err
	}
	defer db.Unlock()
	if err := db.prepareRoot(0, Listen{}); err != nil {
		return err
	}
	// The server's users, in this database's own security database:
	// embedded, as SYSDBA, who may create users.
	if err := db.isqlScript(db.secPath(), s.securityScript(), "-user", "SYSDBA"); err != nil {
		return fmt.Errorf("creating user: %w", err)
	}
	if withData {
		// Embedded as the database's user, who becomes its owner.
		if err := db.isqlScript("", createDatabaseSQL(db.DataPath(), db.Cfg.PageSize, db.Cfg.Charset)); err != nil {
			return fmt.Errorf("creating database: %w", err)
		}
	}
	if err := db.saveConfig(); err != nil {
		return err
	}
	ok = true
	return nil
}

const userConfTemplate = `# Firebird settings for this database, read by its server and by embedded
# connections. See https://firebirdsql.org/file/documentation/ for the list.
# minibird copies this file into the server's configuration at each start,
# after its own settings: RemoteServicePort, RemoteBindAddress,
# SecurityDatabase, DatabaseAccess, ServerMode, AuthServer, UserManager (and
# WireCrypt with --listen beyond this machine). Lines here setting those are
# left out; everything else applies.
# A relative "include" here is relative to run/root.
#
# DefaultDbCachePages = 2048
# TempCacheLimit = 64M
`

// newPassword makes a random password for the database's user.
func newPassword() (string, error) {
	pw := make([]byte, 10)
	if _, err := rand.Read(pw); err != nil {
		return "", err
	}
	return hex.EncodeToString(pw), nil
}

func (db *DB) saveConfig() error {
	data, err := json.MarshalIndent(db.Cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(db.cfgPath(), append(data, '\n'), 0o600)
}

// Lock takes the database's process lock without waiting. Its holder runs
// the server or uses the database embedded; others connect to the server.
func (db *DB) Lock() error {
	if !db.skipODS {
		if err := db.checkODS(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(db.runDir(), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(db.runDir(), "minibird.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return err
	}
	db.lock = f
	// A server.json now was left by a process that died; on systems where
	// its server can outlive it, stop that server.
	if si, _ := db.RunningServer(); si != nil {
		stopStaleServer(si.PID)
	}
	os.Remove(db.serverJSON())
	return nil
}

var errInUse = errors.New("database is in use by another minibird process")

func (db *DB) Unlock() {
	if db.lock != nil {
		db.lock.Close()
		db.lock = nil
	}
}

// RunningServer reports the server another minibird process runs for this
// database, if any.
func (db *DB) RunningServer() (*ServerInfo, error) {
	data, err := os.ReadFile(db.serverJSON())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var si ServerInfo
	if err := json.Unmarshal(data, &si); err != nil {
		return nil, err
	}
	return &si, nil
}

// prepareRoot writes run/root, the FIREBIRD directory of this database:
// links to the runtime and a generated firebird.conf / databases.conf.
// Only the lock holder calls it.
func (db *DB) prepareRoot(port int, listen Listen) error {
	if listen.Bind == "" {
		listen.Bind = "127.0.0.1"
	}
	root := db.rootDir()
	for _, d := range []string{root, db.lockDir(), filepath.Join(db.runDir(), "tmp")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	for _, name := range rootEntries {
		src := filepath.Join(db.rt, name)
		if name == "plugins" && realPluginsDir(db.fb) {
			if err := mirrorDir(src, filepath.Join(root, name)); err != nil {
				return fmt.Errorf("copying plugins: %w", err)
			}
			continue
		}
		// A mirrored plugins directory (from Firebird 4) before a link.
		if fileExists(filepath.Join(root, name, ".minibird-source")) {
			if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
				return err
			}
		}
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		if err := linkInto(src, filepath.Join(root, name), info.IsDir()); err != nil {
			return fmt.Errorf("linking %s: %w", name, err)
		}
	}
	if port == 0 {
		port = 3050
	}
	conf := fmt.Sprintf(`# Generated by minibird at each start: edit %[1]s instead.
RemoteServicePort = %[2]d
RemoteBindAddress = %[6]s
SecurityDatabase = %[3]s
DatabaseAccess = Restrict %[4]s
ServerMode = Super
AuthServer = Srp256, Srp
UserManager = Srp
%[5]s`, db.userConf(), port, db.secPath(), db.Dir, extraConf(db.Dir), listen.Bind)
	if listen.Remote {
		conf += remoteConf
	}
	// The database's own settings are copied in, not included: Firebird
	// finds an included file by listing each directory of its path, which
	// fails through symbolic links and on some file systems. Lines setting
	// what minibird set above are left out: which of two values Firebird
	// uses isn't reliable (the first on Linux, the last on Windows).
	user, err := os.ReadFile(db.userConf())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(user) > 0 {
		conf += fmt.Sprintf("\n# From %s:\n%s\n", db.userConf(), withoutSettings(string(user), confKeys(conf)))
	}
	if err := os.WriteFile(filepath.Join(root, "firebird.conf"), []byte(conf), 0o600); err != nil {
		return err
	}
	dbconf := fmt.Sprintf("%s = %s\n", db.Alias(), db.DataPath())
	return os.WriteFile(filepath.Join(root, "databases.conf"), []byte(dbconf), 0o600)
}

// confKeys lists the settings (lower case) a Firebird config sets.
func confKeys(conf string) map[string]bool {
	keys := map[string]bool{}
	for _, line := range strings.Split(conf, "\n") {
		if k, ok := confKey(line); ok {
			keys[k] = true
		}
	}
	return keys
}

// confKey is the setting a config line sets ("Name = value"), lower case.
func confKey(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", false
	}
	name, _, ok := strings.Cut(line, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" || strings.ContainsAny(name, " \t") {
		return "", false
	}
	return strings.ToLower(name), true
}

// withoutSettings comments out the lines of conf that set one of keys.
func withoutSettings(conf string, keys map[string]bool) string {
	lines := strings.Split(conf, "\n")
	for i, line := range lines {
		if k, ok := confKey(line); ok && keys[k] {
			lines[i] = "# (set by minibird, left out) " + strings.TrimSpace(line)
		}
	}
	return strings.Join(lines, "\n")
}

// Env is the environment for Firebird's own tools.
func (db *DB) Env() []string {
	env := withoutVars(os.Environ(), "FIREBIRD", "FIREBIRD_LOCK", "FIREBIRD_TMP", "ISC_USER", "ISC_PASSWORD", libPathVar)
	lib := filepath.Join(db.rt, libDir)
	if old := os.Getenv(libPathVar); old != "" {
		lib += string(os.PathListSeparator) + old
	}
	if runtime.GOOS != "windows" && !utf8Locale() {
		// isql's line reader drops non-ASCII bytes in the C locale.
		env = append(withoutVars(env, "LC_ALL", "LC_CTYPE"), "LC_CTYPE="+utf8LocaleName)
	}
	return append(append(env, libPathVar+"="+lib), db.firebirdVars()...)
}

// firebirdVars point Firebird's client library at this database's root,
// lock and temp directories, logged in as its user.
func (db *DB) firebirdVars() []string {
	return []string{
		"FIREBIRD=" + db.rootDir(),
		"FIREBIRD_LOCK=" + db.lockDir(),
		"FIREBIRD_TMP=" + filepath.Join(db.runDir(), "tmp"),
		"ISC_USER=" + db.Cfg.User,
		"ISC_PASSWORD=" + db.Cfg.Password,
	}
}

// utf8Locale reports whether the effective character type locale is UTF-8.
func utf8Locale() bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := os.Getenv(name); v != "" {
			v = strings.ToLower(v)
			return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
		}
	}
	return false
}

func withoutVars(env []string, names ...string) []string {
	out := env[:0:0]
outer:
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		for _, n := range names {
			// Windows variable names ignore case (Path, PATH).
			if name == n || (runtime.GOOS == "windows" && strings.EqualFold(name, n)) {
				continue outer
			}
		}
		out = append(out, kv)
	}
	return out
}

// Target is the connection string for Firebird's tools: the file itself when
// this process holds the lock (embedded), else the running server.
func (db *DB) Target() (string, error) {
	if db.lock != nil {
		return db.DataPath(), nil
	}
	si, err := db.RunningServer()
	if err != nil {
		return "", err
	}
	if si == nil {
		return "", errInUse
	}
	return fmt.Sprintf("%s/%d:%s", fbHost(si.ConnectHost()), si.Port, db.Alias()), nil
}

// Acquire makes the database usable by this process: it takes the lock
// (embedded use) or, when a server runs, leaves it to the server.
func (db *DB) Acquire() error {
	err := db.Lock()
	if err == nil {
		return db.prepareRoot(db.Cfg.Port, Listen{})
	}
	if errors.Is(err, errInUse) {
		if si, _ := db.RunningServer(); si != nil {
			return nil
		}
	}
	return err
}

// Tool runs one of Firebird's programs with this database's environment.
func (db *DB) Tool(name string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.Command(db.bin(name), args...)
	cmd.Env = db.Env()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// isqlScript runs an SQL script in embedded isql, connected to target if
// it isn't empty; extra goes before the target (such as "-user", "SYSDBA").
func (db *DB) isqlScript(target, script string, extra ...string) error {
	args := append([]string{"-q", "-b", "-ch", "UTF8"}, extra...)
	if target != "" {
		args = append(args, target)
	}
	var out bytes.Buffer
	if err := db.Tool("isql", args, strings.NewReader(script), &out, &out); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// realPluginsDir: Firebird 4 refuses an engine plugin whose resolved path
// isn't in $FIREBIRD/plugins ("Actual module name does not match
// requested"), so its root gets a real plugins directory, not a link.
func realPluginsDir(fbVersion string) bool { return majorOf(fbVersion) == 4 }

// mirrorDir makes dst a directory with src's files, hard-linked where the
// file system allows (no space used) and copied otherwise. A marker file
// naming src skips the work when dst already mirrors it.
func mirrorDir(src, dst string) error {
	marker := filepath.Join(dst, ".minibird-source")
	if data, err := os.ReadFile(marker); err == nil && string(data) == src {
		return nil
	}
	// A link (a junction on Windows) from before goes as a link, never
	// through to the runtime it points to; a real directory is ours.
	if info, err := os.Lstat(dst); err == nil {
		if info.Mode().IsDir() {
			err = os.RemoveAll(dst)
		} else {
			err = os.Remove(dst)
		}
		if err != nil {
			return err
		}
	}
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		case d.Type()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		}
		if os.Link(path, to) == nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(path, to, info.Mode().Perm())
	})
	if err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(src), 0o644)
}
