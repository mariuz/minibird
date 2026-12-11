package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestDatabaseURL(t *testing.T) {
	db := &DB{Dir: "/x/app.fbdb", Cfg: Config{User: "SYSDBA", Password: "p@ss:w/rd?#%"}}
	got := db.databaseURL("::1", 3050)
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("databaseURL = %s: %v", got, err)
	}
	pw, _ := u.User.Password()
	if u.Scheme != "firebird" || u.User.Username() != "SYSDBA" || pw != db.Cfg.Password ||
		u.Host != "[::1]:3050" || u.Path != "/"+db.Alias() {
		t.Errorf("databaseURL = %s: parsed back as %+v, password %q", got, u, pw)
	}
}

func TestWriteEnv(t *testing.T) {
	vars := []string{"A=plain", "B=it's $x"}
	cases := map[string]string{
		"sh":         "export A='plain'\nexport B='it'\\''s $x'\n",
		"powershell": "$env:A = 'plain'\n$env:B = 'it''s $x'\n",
		"dotenv":     "A='plain'\nB=\"it's \\$x\"\n",
	}
	for format, want := range cases {
		var b strings.Builder
		if err := writeEnv(&b, format, vars); err != nil || b.String() != want {
			t.Errorf("writeEnv(%s) = %q, %v; want %q", format, b.String(), err, want)
		}
	}
	var b strings.Builder
	if err := writeEnv(&b, "cmd", []string{"A=plain"}); err != nil || b.String() != "set \"A=plain\"\n" {
		t.Errorf("writeEnv(cmd) = %q, %v", b.String(), err)
	}
	if err := writeEnv(&b, "cmd", []string{"A=100%"}); err == nil {
		t.Error("writeEnv(cmd) took a %")
	}
}
