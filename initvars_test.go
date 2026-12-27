package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for _, name := range []string{envUser, envPassword, envRootPassword, envPageSize, envCharset} {
		for _, n := range []string{name, name + "_FILE"} {
			t.Setenv(n, "")
			os.Unsetenv(n)
		}
	}
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestFirebirdEnv(t *testing.T) {
	setEnv(t, map[string]string{envUser: "alice", envPassword: "p'w", envRootPassword: "root",
		envPageSize: "16384", envCharset: "win1252"})
	s, err := firebirdEnv()
	if err != nil {
		t.Fatal(err)
	}
	if s.User != "ALICE" || s.Password != "p'w" || s.RootPassword != "root" || s.PageSize != 16384 || s.Charset != "WIN1252" {
		t.Errorf("got %+v", s)
	}
	script := s.securityScript()
	for _, want := range []string{"create user ALICE password 'p''w' grant admin role", "create user SYSDBA password 'root'"} {
		if !strings.Contains(script, want) {
			t.Errorf("security script lacks %q:\n%s", want, script)
		}
	}
	if got, want := createDatabaseSQL("/d/it's.fdb", 16384, "WIN1252"),
		"create database '/d/it''s.fdb' page_size 16384 default character set WIN1252;\ncommit;\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFirebirdEnvErrors(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{envUser: "alice"}, "needs FIREBIRD_PASSWORD"},
		{map[string]string{envPassword: "x"}, "needs FIREBIRD_USER"},
		{map[string]string{envUser: "dba.backend", envPassword: "x"}, "need no quotes"},
		{map[string]string{envPageSize: "1000"}, "4096, 8192"},
		{map[string]string{envCharset: "utf-8"}, "not a character set"},
		{map[string]string{envPassword: "x", envPassword + "_FILE": "/nonexistent"}, "both set"},
	} {
		setEnv(t, c.env)
		if _, err := firebirdEnv(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want an error with %q", c.env, err, c.want)
		}
	}
}

func TestFirebirdEnvFileAndDefaults(t *testing.T) {
	f := filepath.Join(t.TempDir(), "pw")
	os.WriteFile(f, []byte("from-file\n"), 0o600)
	setEnv(t, map[string]string{envRootPassword + "_FILE": f})
	s, err := firebirdEnv()
	if err != nil {
		t.Fatal(err)
	}
	if s, err = s.resolve(); err != nil {
		t.Fatal(err)
	}
	// No FIREBIRD_USER: SYSDBA is the user, with the root password.
	if s.User != "SYSDBA" || s.Password != "from-file" || s.RootPassword != "" || s.Charset != "UTF8" {
		t.Errorf("got %+v", s)
	}
	if got := s.securityScript(); got != "create user SYSDBA password 'from-file' using plugin Srp;\ncommit;\n" {
		t.Errorf("got %q", got)
	}
	setEnv(t, nil)
	s, _ = firebirdEnv()
	if s, _ = s.resolve(); s.User != "SYSDBA" || len(s.Password) != 20 {
		t.Errorf("defaults: got %+v", s)
	}
}
