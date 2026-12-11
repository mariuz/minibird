package main

import (
	"fmt"
	"time"
)

// idlePoll is how often a server started with --idle looks for clients: a
// third of the idle time, between 1 and 30 seconds.
func idlePoll(idle time.Duration) time.Duration {
	p := idle / 3
	if p < time.Second {
		p = time.Second
	}
	if p > 30*time.Second {
		p = 30 * time.Second
	}
	return p
}

// clientsWhere picks the connections to the database that are clients:
// not this one, Firebird's own (garbage collector, cache writer...) or
// minibird's other looks (monitorClient).
const clientsWhere = `mon$attachment_id <> current_connection and coalesce(mon$system_flag, 0) = 0
and coalesce(mon$client_version, '') <> '` + monitorClient + `'`

const clientsQuery = `select count(*) from mon$attachments where ` + clientsWhere

// watchIdle reports on the returned channel once the server has had no
// client for idle. It looks every idlePoll(idle); a check that fails (the
// server busy or restarting) counts as activity, so it never stops a server
// it couldn't see.
func (db *DB) watchIdle(s *Server, idle time.Duration) <-chan time.Duration {
	quiet := make(chan time.Duration, 1)
	go func() {
		// Counted from the first look that found no client, so the server
		// has been without one for at least idle when it stops.
		var since time.Time
		tick := time.NewTicker(idlePoll(idle))
		defer tick.Stop()
		for range tick.C {
			n, err := db.countClients(s)
			if err != nil || n > 0 {
				since = time.Time{}
				continue
			}
			if since.IsZero() {
				since = time.Now()
				continue
			}
			if quietFor := time.Since(since); quietFor >= idle {
				quiet <- quietFor
				return
			}
		}
	}()
	return quiet
}

// countClients connects anew for every look: Firebird takes the MON$
// tables' snapshot once per transaction, so a connection kept open would
// keep reporting the clients of its first look.
func (db *DB) countClients(s *Server) (int, error) {
	conn, err := db.openSQLAs(s.Listen.LocalHost(), s.Port, monitorClient)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var n int
	err = conn.QueryRow(clientsQuery).Scan(&n)
	return n, err
}

// idleMessage is what serve prints when it stops an idle server.
func idleMessage(quietFor time.Duration) string {
	return fmt.Sprintf("No clients for %s: stopping", quietFor.Round(time.Second))
}
