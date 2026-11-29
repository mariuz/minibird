package main

import (
	"fmt"
	"net"
	"strings"
)

// Listen is where a database's server accepts connections.
type Listen struct {
	Bind   string // RemoteBindAddress: an IP address
	Remote bool   // reachable from other machines: wire encryption is required
}

// parseListen reads --listen (or minibird.json's "listen"): an IP address,
// with "" and "localhost" meaning 127.0.0.1.
func parseListen(s string) (Listen, error) {
	s = strings.Trim(strings.TrimSpace(s), "[]")
	if s == "" || strings.EqualFold(s, "localhost") {
		return Listen{Bind: "127.0.0.1"}, nil
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return Listen{}, fmt.Errorf("--listen %q: use an IP address, such as 0.0.0.0 (every interface) or 192.168.1.10", s)
	}
	return Listen{Bind: ip.String(), Remote: !ip.IsLoopback()}, nil
}

// LocalHost is the address this machine's own clients connect to.
func (l Listen) LocalHost() string {
	ip := net.ParseIP(l.Bind)
	switch {
	case ip == nil:
		return "127.0.0.1"
	case ip.IsUnspecified() && ip.To4() != nil:
		return "127.0.0.1"
	case ip.IsUnspecified():
		return "::1"
	}
	return l.Bind
}

// fbHost writes a host for a Firebird connection string ("host/port:db"),
// which needs brackets around an IPv6 address.
func fbHost(host string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

// remoteConf is added to minibird's settings when the server is reachable
// from other machines; the database's own firebird.conf can't change it.
// (AuthServer is already among minibird's settings.)
const remoteConf = `# The server listens beyond this machine: connections must be encrypted.
WireCrypt = Required
`
