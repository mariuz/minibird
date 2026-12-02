package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseListen(t *testing.T) {
	cases := []struct {
		in           string
		bind, local  string
		remote, fail bool
	}{
		{in: "", bind: "127.0.0.1", local: "127.0.0.1"},
		{in: "localhost", bind: "127.0.0.1", local: "127.0.0.1"},
		{in: "127.0.0.1", bind: "127.0.0.1", local: "127.0.0.1"},
		{in: "::1", bind: "::1", local: "::1"},
		{in: "0.0.0.0", bind: "0.0.0.0", local: "127.0.0.1", remote: true},
		{in: "::", bind: "::", local: "::1", remote: true},
		{in: "[::]", bind: "::", local: "::1", remote: true},
		{in: "192.168.1.10", bind: "192.168.1.10", local: "192.168.1.10", remote: true},
		{in: "example.com", fail: true},
		{in: "0.0.0.0:3050", fail: true},
	}
	for _, c := range cases {
		l, err := parseListen(c.in)
		if c.fail {
			if err == nil {
				t.Errorf("parseListen(%q) accepted %+v", c.in, l)
			}
			continue
		}
		if err != nil || l.Bind != c.bind || l.Remote != c.remote || l.LocalHost() != c.local {
			t.Errorf("parseListen(%q) = %+v (local %s), %v; want bind %s local %s remote %v",
				c.in, l, l.LocalHost(), err, c.bind, c.local, c.remote)
		}
	}
}

func TestFbHost(t *testing.T) {
	if got := fbHost("127.0.0.1"); got != "127.0.0.1" {
		t.Errorf("fbHost(IPv4) = %s", got)
	}
	if got := fbHost("::1"); got != "[::1]" {
		t.Errorf("fbHost(IPv6) = %s", got)
	}
}

func TestReadPassword(t *testing.T) {
	good := map[string]string{
		"secret\n":       "secret",
		"secret\r\n":     "secret",
		"no newline":     "no newline",
		"it's ok, ünï\n": "it's ok, ünï",
	}
	for in, want := range good {
		if got, err := readPassword(strings.NewReader(in)); err != nil || got != want {
			t.Errorf("readPassword(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "\n", "tab\there\n", strings.Repeat("x", 256)} {
		if got, err := readPassword(strings.NewReader(in)); err == nil {
			t.Errorf("readPassword(%q) accepted %q", in, got)
		}
	}
}

func TestWithoutSettings(t *testing.T) {
	ours := "RemoteServicePort = 3050\nWireCrypt = Required\n# Comment = no\n"
	user := "wirecrypt=Disabled\n  RemoteServicePort = 4000\nDefaultDbCachePages = 1234\n# WireCrypt = Disabled\nnot a setting\n"
	got := withoutSettings(user, confKeys(ours))
	want := "# (set by minibird, left out) wirecrypt=Disabled\n" +
		"# (set by minibird, left out) RemoteServicePort = 4000\n" +
		"DefaultDbCachePages = 1234\n# WireCrypt = Disabled\nnot a setting\n"
	if got != want {
		t.Errorf("withoutSettings:\n%s\nwant:\n%s", got, want)
	}
	if keys := confKeys(ours); len(keys) != 2 || !keys["wirecrypt"] || !keys["remoteserviceport"] {
		t.Errorf("confKeys = %v", keys)
	}
}

func TestIdlePoll(t *testing.T) {
	cases := map[time.Duration]time.Duration{
		time.Second:      time.Second,
		3 * time.Second:  time.Second,
		30 * time.Second: 10 * time.Second,
		10 * time.Minute: 30 * time.Second,
	}
	for idle, want := range cases {
		if got := idlePoll(idle); got != want {
			t.Errorf("idlePoll(%v) = %v, want %v", idle, got, want)
		}
	}
}
