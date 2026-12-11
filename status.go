package main

import (
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Status exit codes, as pg_ctl's (and minipg's): scripts can test
// "minibird status app.fbdb" for a running server.
const (
	statusRunning = 0
	statusStopped = 3 // no server (also while a command has it embedded)
	statusNoDB    = 4 // not a minibird database
)

// maxClientsListed is how many clients status lists one by one.
const maxClientsListed = 10

func cmdStatus(args []string) (int, error) {
	if err := needArgs(args, 1, "status <db.fbdb>"); err != nil {
		return 2, err
	}
	db, err := OpenDB(args[0], false, true)
	if err != nil {
		return statusNoDB, err
	}
	if err := db.Lock(); err == nil {
		db.Unlock()
		fmt.Printf("%s: no server (opened embedded by commands)\n", args[0])
		return statusStopped, nil
	}
	si, err := db.RunningServer()
	if err != nil {
		return 1, err
	}
	if si == nil {
		if ei := db.RunningEmbedded(); ei != nil {
			fmt.Printf("%s: open embedded by \"minibird run --embedded\" (pid %d), no server\n", args[0], ei.Minibird)
			return statusStopped, nil
		}
		fmt.Printf("%s: in use by another minibird process, no server\n", args[0])
		return statusStopped, nil
	}
	fmt.Printf("%s: server pid %d on %s, database alias %q\n", args[0], si.PID,
		net.JoinHostPort(si.ConnectHost(), strconv.Itoa(si.Port)), db.Alias())
	if si.Command != "" {
		owner := fmt.Sprintf("  started by \"minibird %s\" (pid %d)", si.Command, si.Minibird)
		if t, err := time.Parse(time.RFC3339, si.Started); err == nil {
			owner += fmt.Sprintf(", up %s", time.Since(t).Round(time.Second))
		}
		fmt.Println(owner)
	}
	clients, err := db.listClients(si)
	if err != nil {
		fmt.Printf("  clients: unknown (%v)\n", firstLine(err.Error()))
		return statusRunning, nil
	}
	switch len(clients) {
	case 0:
		fmt.Println("  no clients connected")
	case 1:
		fmt.Println("  1 client connected:")
	default:
		fmt.Printf("  %d clients connected:\n", len(clients))
	}
	for i, c := range clients {
		if i == maxClientsListed {
			fmt.Printf("    and %d more\n", len(clients)-i)
			break
		}
		fmt.Println("    " + c.String())
	}
	return statusRunning, nil
}

// client is one connection to a server, from MON$ATTACHMENTS.
type client struct {
	Process string // the program, without its directory
	PID     int
	Address string // remote address; "" for local (XNET) connections
	User    string
	Since   time.Time
}

func (c client) String() string {
	var b strings.Builder
	if c.Process != "" {
		b.WriteString(c.Process)
	} else {
		b.WriteString("a client")
	}
	if c.PID != 0 {
		fmt.Fprintf(&b, " (pid %d)", c.PID)
	}
	if c.Address != "" {
		b.WriteString(" from " + c.Address)
	}
	if c.User != "" {
		b.WriteString(" as " + c.User)
	}
	if !c.Since.IsZero() {
		d := time.Since(c.Since)
		if d < time.Second {
			d = time.Second
		}
		b.WriteString(", for " + shortDuration(d.Round(time.Second)))
	}
	return b.String()
}

// listClients asks the running server who is connected (clientsWhere),
// oldest first.
func (db *DB) listClients(si *ServerInfo) ([]client, error) {
	conn, err := db.openSQLAs(si.ConnectHost(), si.Port, monitorClient)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.Query(`select trim(mon$remote_process), mon$remote_pid, trim(mon$remote_address),
trim(mon$user), mon$timestamp from mon$attachments where ` + clientsWhere + `
order by mon$timestamp, mon$attachment_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []client
	for rows.Next() {
		var process, address, user *string
		var pid *int64
		var since *time.Time
		if err := rows.Scan(&process, &pid, &address, &user, &since); err != nil {
			return nil, err
		}
		c := client{}
		if process != nil {
			c.Process = baseName(*process)
		}
		if pid != nil {
			c.PID = int(*pid)
		}
		if address != nil {
			c.Address = *address
		}
		if user != nil {
			c.User = *user
		}
		if since != nil {
			c.Since = *since
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// baseName is a program path's last element, for Windows paths too.
func baseName(path string) string {
	path = filepath.ToSlash(strings.ReplaceAll(path, `\`, "/"))
	if i := strings.LastIndex(path, "/"); i >= 0 {
		path = path[i+1:]
	}
	return path
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
