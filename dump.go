package main

import (
	"bufio"
	"database/sql"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "github.com/nakagami/firebirdsql"
)

// connectSQL opens the database through a server with the pure-Go driver:
// the running server, or a temporary one on 127.0.0.1 that close stops.
func (db *DB) connectSQL() (conn *sql.DB, closeAll func(), err error) {
	host, port := "", 0
	var tmp *Server
	switch err := db.Lock(); {
	case err == nil:
		if tmp, err = db.StartServer(0, "127.0.0.1", "dump"); err != nil {
			db.Unlock()
			return nil, nil, err
		}
		host, port = tmp.Listen.LocalHost(), tmp.Port
	case errors.Is(err, errInUse):
		si, rerr := db.RunningServer()
		if rerr != nil {
			return nil, nil, rerr
		}
		if si == nil {
			return nil, nil, errInUse
		}
		host, port = si.ConnectHost(), si.Port
	default:
		return nil, nil, err
	}
	stop := func() {
		if tmp != nil {
			tmp.Stop()
			db.Unlock()
		}
	}
	if conn, err = db.openSQL(host, port); err != nil {
		stop()
		return nil, nil, err
	}
	return conn, func() { conn.Close(); stop() }, nil
}

// openSQL connects the pure-Go driver to the database's server at host:port.
func (db *DB) openSQL(host string, port int) (*sql.DB, error) {
	return db.openSQLAs(host, port, "")
}

// monitorClient is the client version minibird's own looks at a server
// (status, serve --idle) give their connections, so that neither counts
// them as clients: Firebird shows it in MON$ATTACHMENTS.MON$CLIENT_VERSION.
const monitorClient = "minibird-monitor"

// openSQLAs is openSQL with a client version shown to the server ("": the
// driver's own).
func (db *DB) openSQLAs(host string, port int, clientVersion string) (*sql.DB, error) {
	dsn := url.UserPassword(db.Cfg.User, db.Cfg.Password).String() + "@" +
		net.JoinHostPort(host, strconv.Itoa(port)) + "/" + db.Alias() + "?charset=UTF8"
	if clientVersion != "" {
		dsn += "&client_version=" + url.QueryEscape(clientVersion)
	}
	conn, err := sql.Open("firebirdsql", dsn)
	if err != nil {
		return nil, err
	}
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// Firebird's RDB$FIELDS.RDB$FIELD_TYPE codes.
const (
	ftSmallint   = 7
	ftInteger    = 8
	ftFloat      = 10
	ftDate       = 12
	ftTime       = 13
	ftChar       = 14
	ftBigint     = 16
	ftBoolean    = 23
	ftDecfloat16 = 24
	ftDecfloat34 = 25
	ftInt128     = 26
	ftDouble     = 27
	ftTimeTZ     = 28
	ftTimestamp  = 35
	ftTimestampZ = 29
	ftVarchar    = 37
	ftBlob       = 261
	charsetOctet = 1
)

type column struct {
	name           string
	typ, sub, cset int
	always         bool // GENERATED ALWAYS AS IDENTITY
	array          bool
}

type table struct {
	name string
	cols []column
}

// userTables lists the persistent user tables and their columns that can
// take values (computed columns left out), in name and position order.
func userTables(conn *sql.DB, only map[string]bool) ([]table, error) {
	rows, err := conn.Query(`
select trim(r.rdb$relation_name), trim(rf.rdb$field_name), f.rdb$field_type,
       coalesce(f.rdb$field_sub_type, 0), coalesce(f.rdb$character_set_id, 0),
       coalesce(rf.rdb$identity_type, -1), iif(f.rdb$dimensions is null, 0, 1)
from rdb$relations r
join rdb$relation_fields rf on rf.rdb$relation_name = r.rdb$relation_name
join rdb$fields f on f.rdb$field_name = rf.rdb$field_source
where coalesce(r.rdb$system_flag, 0) = 0 and r.rdb$view_blr is null
  and coalesce(r.rdb$relation_type, 0) = 0 and f.rdb$computed_blr is null
order by r.rdb$relation_name, rf.rdb$field_position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []table
	for rows.Next() {
		var tname string
		var c column
		var identity, array int
		if err := rows.Scan(&tname, &c.name, &c.typ, &c.sub, &c.cset, &identity, &array); err != nil {
			return nil, err
		}
		if only != nil && !only[strings.ToUpper(tname)] && !only[tname] {
			continue
		}
		c.always, c.array = identity == 0, array == 1
		if len(tables) == 0 || tables[len(tables)-1].name != tname {
			tables = append(tables, table{name: tname})
		}
		t := &tables[len(tables)-1]
		t.cols = append(t.cols, c)
	}
	return tables, rows.Err()
}

func quoteIdent(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func quoteText(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Literals longer than this are split and joined with ||: a Firebird string
// literal holds at most 16383 UTF8 characters. Blob pieces are joined as a
// blob, which has no length limit.
const literalChunk = 8 * 1024

// textLiteral writes a string; long ones become a text blob expression.
func textLiteral(s string, blob bool) string {
	if len(s) <= literalChunk {
		return quoteText(s)
	}
	var parts []string
	for len(s) > 0 {
		n := literalChunk
		if n > len(s) {
			n = len(s)
		}
		for n < len(s) && !utf8.RuneStart(s[n]) {
			n-- // don't split a character
		}
		parts = append(parts, quoteText(s[:n]))
		s = s[n:]
	}
	if blob {
		parts[0] = "CAST(" + parts[0] + " AS BLOB SUB_TYPE TEXT)"
	}
	return strings.Join(parts, " || ")
}

// binaryLiteral writes bytes as x'..'; long ones become a binary blob.
func binaryLiteral(b []byte, blob bool) string {
	if len(b) == 0 {
		if blob {
			return "CAST('' AS BLOB SUB_TYPE BINARY)"
		}
		return "''"
	}
	if len(b) <= literalChunk {
		return "x'" + hex.EncodeToString(b) + "'"
	}
	var parts []string
	for i := 0; i < len(b); i += literalChunk {
		end := i + literalChunk
		if end > len(b) {
			end = len(b)
		}
		parts = append(parts, "x'"+hex.EncodeToString(b[i:end])+"'")
	}
	if blob {
		parts[0] = "CAST(" + parts[0] + " AS BLOB SUB_TYPE BINARY)"
	}
	return strings.Join(parts, " || ")
}

// selectExpr is how dumpData reads column c: dates and times as Firebird's
// text, everything else as itself.
func selectExpr(c column) string {
	switch c.typ {
	case ftDate, ftTime, ftTimeTZ, ftTimestamp, ftTimestampZ:
		return "CAST(" + quoteIdent(c.name) + " AS VARCHAR(64))"
	}
	return quoteIdent(c.name)
}

// literal writes one value of column c as SQL.
func literal(v any, c column) (string, error) {
	if v == nil {
		return "NULL", nil
	}
	switch c.typ {
	case ftBoolean:
		if b, ok := v.(bool); ok {
			if b {
				return "TRUE", nil
			}
			return "FALSE", nil
		}
	case ftSmallint, ftInteger, ftBigint, ftInt128:
		switch x := v.(type) {
		case string: // scaled (NUMERIC, DECIMAL) or INT128: exact decimal text
			return x, nil
		case int64:
			return strconv.FormatInt(x, 10), nil
		case int32:
			return strconv.FormatInt(int64(x), 10), nil
		case int16:
			return strconv.FormatInt(int64(x), 10), nil
		case int:
			return strconv.Itoa(x), nil
		}
	case ftFloat, ftDouble:
		switch x := v.(type) {
		case float64:
			return strconv.FormatFloat(x, 'E', -1, 64), nil
		case float32:
			return strconv.FormatFloat(float64(x), 'E', -1, 32), nil
		}
	case ftDecfloat16, ftDecfloat34:
		digits := 34
		if c.typ == ftDecfloat16 {
			digits = 16
		}
		return fmt.Sprintf("CAST(%s AS DECFLOAT(%d))", quoteText(fmt.Sprint(v)), digits), nil
	case ftDate, ftTime, ftTimeTZ, ftTimestamp, ftTimestampZ:
		// Read as Firebird's own text (selectExpr), which keeps time zone
		// regions the driver would turn into offsets.
		kind := map[int]string{ftDate: "DATE", ftTime: "TIME", ftTimeTZ: "TIME",
			ftTimestamp: "TIMESTAMP", ftTimestampZ: "TIMESTAMP"}[c.typ]
		switch x := v.(type) {
		case string:
			return kind + " " + quoteText(strings.TrimSpace(x)), nil
		case []byte:
			return kind + " " + quoteText(strings.TrimSpace(string(x))), nil
		}
	case ftChar, ftVarchar, ftBlob:
		blob := c.typ == ftBlob
		binary := (blob && c.sub != 1) || (!blob && c.cset == charsetOctet)
		switch x := v.(type) {
		case []byte:
			if binary {
				return binaryLiteral(x, blob), nil
			}
			return textLiteral(string(x), blob), nil
		case string:
			if binary {
				return binaryLiteral([]byte(x), blob), nil
			}
			return textLiteral(x, blob), nil
		}
	}
	return "", fmt.Errorf("column %s: can't write a %T value of field type %d", c.name, v, c.typ)
}

// dumpData writes INSERT statements for every row of tables.
func dumpData(w io.Writer, conn *sql.DB, tables []table) error {
	for _, t := range tables {
		var cols []column
		var names, exprs []string
		always := false
		for _, c := range t.cols {
			if c.array {
				fmt.Fprintf(os.Stderr, "minibird: %s.%s is an array column: its values are not dumped\n", t.name, c.name)
				continue
			}
			cols = append(cols, c)
			names = append(names, quoteIdent(c.name))
			exprs = append(exprs, selectExpr(c))
			always = always || c.always
		}
		if len(cols) == 0 {
			continue
		}
		rows, err := conn.Query("SELECT " + strings.Join(exprs, ", ") + " FROM " + quoteIdent(t.name))
		if err != nil {
			return fmt.Errorf("reading %s: %w", t.name, err)
		}
		prefix := "INSERT INTO " + quoteIdent(t.name) + " (" + strings.Join(names, ", ") + ")"
		if always {
			prefix += " OVERRIDING SYSTEM VALUE"
		}
		prefix += " VALUES ("
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		fmt.Fprintf(w, "\n/* Data: %s */\n", t.name)
		n := 0
		for rows.Next() {
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return fmt.Errorf("reading %s: %w", t.name, err)
			}
			lits := make([]string, len(cols))
			for i, c := range cols {
				if lits[i], err = literal(vals[i], c); err != nil {
					rows.Close()
					return fmt.Errorf("%s: %w", t.name, err)
				}
			}
			fmt.Fprintf(w, "%s%s);\n", prefix, strings.Join(lits, ", "))
			if n++; n%1000 == 0 {
				fmt.Fprintln(w, "COMMIT WORK;")
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fmt.Errorf("reading %s: %w", t.name, err)
		}
		fmt.Fprintln(w, "COMMIT WORK;")
	}
	return nil
}

// dumpCounters writes statements that restart user sequences and identity
// columns where they are now: RESTART WITH sets the next value, so it is
// given current + increment.
func dumpCounters(w io.Writer, conn *sql.DB, only map[string]bool) error {
	type counter struct{ sql, gen string }
	var counters []counter
	rows, err := conn.Query(`
select trim(rdb$generator_name), coalesce(rdb$generator_increment, 1) from rdb$generators
where coalesce(rdb$system_flag, 0) = 0 order by 1`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		var inc int64
		if err := rows.Scan(&name, &inc); err != nil {
			rows.Close()
			return err
		}
		if only == nil {
			counters = append(counters, counter{"ALTER SEQUENCE " + quoteIdent(name) + " RESTART WITH %d;", name + "\x00" + strconv.FormatInt(inc, 10)})
		}
	}
	rows.Close()
	rows, err = conn.Query(`
select trim(rf.rdb$relation_name), trim(rf.rdb$field_name), trim(rf.rdb$generator_name),
       coalesce(g.rdb$generator_increment, 1)
from rdb$relation_fields rf join rdb$generators g on g.rdb$generator_name = rf.rdb$generator_name
where rf.rdb$identity_type is not null order by 1, 2`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var tname, cname, gen string
		var inc int64
		if err := rows.Scan(&tname, &cname, &gen, &inc); err != nil {
			rows.Close()
			return err
		}
		if only != nil && !only[strings.ToUpper(tname)] && !only[tname] {
			continue
		}
		counters = append(counters, counter{"ALTER TABLE " + quoteIdent(tname) + " ALTER COLUMN " + quoteIdent(cname) + " RESTART WITH %d;", gen + "\x00" + strconv.FormatInt(inc, 10)})
	}
	rows.Close()
	if len(counters) == 0 {
		return nil
	}
	fmt.Fprintln(w, "\n/* Sequence and identity values */")
	for _, c := range counters {
		gen, incText, _ := strings.Cut(c.gen, "\x00")
		inc, _ := strconv.ParseInt(incText, 10, 64)
		var cur int64
		if err := conn.QueryRow("SELECT GEN_ID(" + quoteIdent(gen) + ", 0) FROM RDB$DATABASE").Scan(&cur); err != nil {
			return fmt.Errorf("reading %s: %w", gen, err)
		}
		fmt.Fprintf(w, c.sql+"\n", cur+inc)
	}
	fmt.Fprintln(w, "COMMIT WORK;")
	return nil
}

// splitSchema cuts isql -x output after the tables (their COMMIT WORK),
// where the data goes: before indexes, foreign keys and triggers, so rows
// load in any order and no trigger changes them.
func splitSchema(ddl string) (head, tail string) {
	i := strings.LastIndex(ddl, "/* Table: ")
	if i < 0 {
		return ddl, ""
	}
	j := strings.Index(ddl[i:], "COMMIT WORK;")
	if j < 0 {
		return ddl, ""
	}
	end := i + j + len("COMMIT WORK;")
	if k := strings.IndexByte(ddl[end:], '\n'); k >= 0 {
		end += k + 1
	}
	return ddl[:end], ddl[end:]
}

func cmdDump(args []string) (int, error) {
	fs := flagSet("dump")
	schemaOnly := fs.Bool("schema-only", false, "only the schema (like \"minibird schema\")")
	dataOnly := fs.Bool("data-only", false, "only the rows and sequence values, for a database with the schema")
	outPath := fs.String("o", "", "write to this file instead of standard output")
	var tables multiFlag
	fs.Var(&tables, "table", "dump this table's rows only (repeatable); implies --data-only")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "dump [--schema-only | --data-only] [--table T]... [-o file] <db.fbdb>"); err != nil {
		return 2, err
	}
	if len(tables) > 0 {
		*dataOnly = true
	}
	if *schemaOnly && *dataOnly {
		return 2, errors.New("--schema-only and --data-only (or --table) exclude each other")
	}
	db, err := OpenDB(args[0], false, true)
	if err != nil {
		return 1, err
	}
	ddl := ""
	if !*dataOnly {
		if err := db.Acquire(); err != nil {
			return 1, err
		}
		target, err := db.Target()
		if err != nil {
			db.Unlock()
			return 1, err
		}
		var out strings.Builder
		err = db.Tool("isql", []string{"-ch", "UTF8", "-x", target}, nil, &out, os.Stderr)
		db.Unlock()
		if err != nil {
			return exitCode(err)
		}
		ddl = out.String()
	}
	header := fmt.Sprintf("/* minibird %s dump of %s (Firebird %s), %s.\n   Load it into a new database:\n     minibird init new.fbdb && minibird sql new.fbdb -q -b -i dump.sql */\n",
		version, db.Alias(), firebirdVersion, time.Now().UTC().Format(time.RFC3339))
	if *schemaOnly {
		w, finish, err := openOutput(*outPath)
		if err != nil {
			return 1, err
		}
		fmt.Fprint(w, header, ddl)
		if err := finish(true); err != nil {
			return 1, err
		}
		return 0, nil
	}

	conn, closeAll, err := db.connectSQL()
	if err != nil {
		return 1, err
	}
	defer closeAll()
	var only map[string]bool
	if len(tables) > 0 {
		only = map[string]bool{}
		for _, t := range tables {
			only[t] = true
			only[strings.ToUpper(t)] = true
		}
	}
	list, err := userTables(conn, only)
	if err != nil {
		return 1, err
	}
	for _, t := range tables {
		found := false
		for _, have := range list {
			found = found || have.name == t || strings.EqualFold(have.name, t)
		}
		if !found {
			return 1, fmt.Errorf("no table %s", t)
		}
	}
	// Everything is checked: only now is anything written.
	w, finish, err := openOutput(*outPath)
	if err != nil {
		return 1, err
	}
	head, tail := splitSchema(ddl)
	fmt.Fprint(w, header)
	if *dataOnly {
		fmt.Fprintln(w, "SET SQL DIALECT 3;")
	}
	fmt.Fprint(w, head)
	err = dumpData(w, conn, list)
	if err == nil {
		fmt.Fprint(w, tail)
		err = dumpCounters(w, conn, only)
	}
	if ferr := finish(err == nil); err == nil {
		err = ferr
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// openOutput writes to standard output, or to path through a temporary file
// that finish renames into place, so a failed dump leaves no partial file.
func openOutput(path string) (io.Writer, func(ok bool) error, error) {
	if path == "" {
		bw := bufio.NewWriterSize(os.Stdout, 256*1024)
		return bw, func(bool) error { return bw.Flush() }, nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return nil, nil, err
	}
	bw := bufio.NewWriterSize(f, 256*1024)
	return bw, func(ok bool) error {
		err := bw.Flush()
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if ok && err == nil {
			return os.Rename(f.Name(), path)
		}
		os.Remove(f.Name())
		return err
	}, nil
}

func flagSet(name string) *flag.FlagSet { return flag.NewFlagSet(name, flag.ContinueOnError) }

// multiFlag collects a repeatable string flag.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }
