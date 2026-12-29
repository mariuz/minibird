package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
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

func TestShortDuration(t *testing.T) {
	cases := map[string]string{"10m": "10m", "1h": "1h", "1h30m": "1h30m", "90s": "1m30s", "30s": "30s", "2h0m30s": "2h0m30s"}
	for in, want := range cases {
		d, _ := time.ParseDuration(in)
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestLastLines(t *testing.T) {
	if got := lastLines("a\r\nb\nc\n\n", 2); got != "b\nc\n" {
		t.Errorf("lastLines = %q", got)
	}
	if got := lastLines("\n", 5); got != "" {
		t.Errorf("lastLines of nothing = %q", got)
	}
}

func TestWriteUnset(t *testing.T) {
	cases := map[string]string{
		"sh":         "unset A\n",
		"powershell": "Remove-Item Env:A -ErrorAction SilentlyContinue\n",
		"cmd":        "set \"A=\"\n",
		"dotenv":     "",
	}
	for format, want := range cases {
		var b strings.Builder
		if err := writeUnset(&b, format, []string{"A"}); err != nil || b.String() != want {
			t.Errorf("writeUnset(%s) = %q, %v; want %q", format, b.String(), err, want)
		}
	}
}
