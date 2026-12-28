package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// newDBSettings are the choices made when a database is created. They come
// from the variables of Firebird's official Docker image (firebirdEnv), or
// from the source database for clone.
type newDBSettings struct {
	User     string // the database's owner, whom minibird logs in as ("" = SYSDBA)
	Password string // its password ("" = a random one)
	// RootPassword is SYSDBA's password when User isn't SYSDBA; "" leaves
	// SYSDBA out of the security database (embedded tools still work).
	RootPassword string
	PageSize     int    // 0 = Firebird's default
	Charset      string // "" = UTF8
	Engine       int    // Firebird major version; 0 = the built-in one
}

// The variables, as in https://github.com/FirebirdSQL/firebird-docker: each
// also readable from a file named by <name>_FILE.
const (
	envUser         = "FIREBIRD_USER"
	envPassword     = "FIREBIRD_PASSWORD"
	envRootPassword = "FIREBIRD_ROOT_PASSWORD"
	envPageSize     = "FIREBIRD_DATABASE_PAGE_SIZE"
	envCharset      = "FIREBIRD_DATABASE_DEFAULT_CHARSET"
)

// regularIdent is a Firebird identifier that needs no quotes (stored in
// upper case, matched without regard to case).
var regularIdent = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_$]{0,62}$`)

// firebirdEnv reads the new database's settings from the environment.
func firebirdEnv() (newDBSettings, error) {
	var s newDBSettings
	var err error
	get := func(name string) string {
		if err != nil {
			return ""
		}
		var v string
		v, err = envOrFile(name)
		return v
	}
	s.User = get(envUser)
	s.Password = get(envPassword)
	s.RootPassword = get(envRootPassword)
	pageSize := get(envPageSize)
	s.Charset = get(envCharset)
	if err != nil {
		return s, err
	}
	switch {
	case s.User != "" && !regularIdent.MatchString(s.User):
		return s, fmt.Errorf("%s=%q: use letters, digits, _ and $, starting with a letter (Firebird's names that need no quotes)", envUser, s.User)
	case s.User != "" && s.Password == "":
		return s, fmt.Errorf("%s needs %s", envUser, envPassword)
	case s.User == "" && s.Password != "":
		return s, fmt.Errorf("%s needs %s; %s sets SYSDBA's password", envPassword, envUser, envRootPassword)
	}
	s.User = strings.ToUpper(s.User)
	if s.User == "SYSDBA" && s.RootPassword != "" && s.RootPassword != s.Password {
		return s, fmt.Errorf("%s=SYSDBA with a %s other than %s", envUser, envPassword, envRootPassword)
	}
	if pageSize != "" {
		n, perr := strconv.Atoi(pageSize)
		if perr != nil || (n != 4096 && n != 8192 && n != 16384 && n != 32768) {
			return s, fmt.Errorf("%s=%q: use 4096, 8192, 16384 or 32768", envPageSize, pageSize)
		}
		s.PageSize = n
	}
	if s.Charset != "" && !regularIdent.MatchString(s.Charset) {
		return s, fmt.Errorf("%s=%q is not a character set name", envCharset, s.Charset)
	}
	s.Charset = strings.ToUpper(s.Charset)
	return s, nil
}

// envOrFile is the variable name, or the contents of the file that
// name_FILE names (without a final line break); both set is an error.
func envOrFile(name string) (string, error) {
	v, set := os.LookupEnv(name)
	file := os.Getenv(name + "_FILE")
	if file == "" {
		return v, nil
	}
	if set {
		return "", fmt.Errorf("%s and %s_FILE are both set; use one", name, name)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("%s_FILE: %w", name, err)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

// resolve fills in the defaults: SYSDBA, a random password, UTF8.
func (s newDBSettings) resolve() (newDBSettings, error) {
	if s.User == "" {
		s.User = "SYSDBA"
		if s.Password == "" {
			s.Password = s.RootPassword
		}
	}
	if s.User == "SYSDBA" {
		s.RootPassword = ""
	}
	if s.Password == "" {
		pw, err := newPassword()
		if err != nil {
			return s, err
		}
		s.Password = pw
	}
	if s.Charset == "" {
		s.Charset = "UTF8"
	}
	if strings.ContainsAny(s.Password+s.RootPassword, "\x00\r\n") {
		return s, errors.New("a password can't hold line breaks")
	}
	return s, nil
}

// securityScript creates the database's users in its security database:
// the owner (with the admin role, which lets it manage users, as in the
// Docker image) and SYSDBA when it has a password of its own.
func (s newDBSettings) securityScript() string {
	var b strings.Builder
	if s.User == "SYSDBA" {
		fmt.Fprintf(&b, "create user SYSDBA password '%s' using plugin Srp;\n", sqlString(s.Password))
	} else {
		fmt.Fprintf(&b, "create user %s password '%s' grant admin role using plugin Srp;\n", s.User, sqlString(s.Password))
		if s.RootPassword != "" {
			fmt.Fprintf(&b, "create user SYSDBA password '%s' using plugin Srp;\n", sqlString(s.RootPassword))
		}
	}
	b.WriteString("commit;\n")
	return b.String()
}

// createDatabaseSQL creates the database file path, owned by the user that
// runs it (embedded isql logs in as ISC_USER).
func createDatabaseSQL(path string, pageSize int, charset string) string {
	sql := fmt.Sprintf("create database '%s'", sqlString(path))
	if pageSize != 0 {
		sql += fmt.Sprintf(" page_size %d", pageSize)
	}
	return sql + fmt.Sprintf(" default character set %s;\ncommit;\n", charset)
}

func sqlString(s string) string { return strings.ReplaceAll(s, "'", "''") }
