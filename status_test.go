package main

import (
	"testing"
	"time"
)

func TestBaseName(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/python3":                   "python3",
		`C:\Program Files\Python\python.exe`: "python.exe",
		"isql":                               "isql",
		"":                                   "",
	} {
		if got := baseName(in); got != want {
			t.Errorf("baseName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientString(t *testing.T) {
	c := client{Process: "isql", PID: 12, Address: "127.0.0.1/5000", User: "SYSDBA",
		Since: time.Now().Add(-65 * time.Second)}
	if got, want := c.String(), "isql (pid 12) from 127.0.0.1/5000 as SYSDBA, for 1m5s"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := (client{}).String(), "a client"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
