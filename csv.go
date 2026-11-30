package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// cmdCSV writes a table, or the rows of a SELECT, as CSV with a header row.
func cmdCSV(args []string) (int, error) {
	fs := flagSet("csv")
	noHeader := fs.Bool("no-header", false, "leave out the header row")
	outPath := fs.String("o", "", "write to this file instead of standard output")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 2, `csv [--no-header] [-o file] <db.fbdb> <table | "SELECT ...">`); err != nil {
		return 2, err
	}
	db, err := OpenDB(args[0], false, true)
	if err != nil {
		return 1, err
	}
	conn, closeAll, err := db.connectSQL()
	if err != nil {
		return 1, err
	}
	defer closeAll()

	query, err := csvQuery(conn, strings.Join(args[1:], " "))
	if err != nil {
		return 1, err
	}
	rows, err := conn.Query(query)
	if err != nil {
		return 1, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return 1, err
	}
	out, finish, err := openOutput(*outPath)
	if err != nil {
		return 1, err
	}
	w := csv.NewWriter(out)
	if !*noHeader {
		names := make([]string, len(types))
		for i, t := range types {
			names[i] = t.Name()
		}
		w.Write(names)
	}
	vals := make([]any, len(types))
	ptrs := make([]any, len(types))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	record := make([]string, len(types))
	for rows.Next() {
		if err = rows.Scan(ptrs...); err != nil {
			break
		}
		for i, v := range vals {
			record[i] = csvValue(v, types[i].DatabaseTypeName())
		}
		if err = w.Write(record); err != nil {
			break
		}
	}
	if err == nil {
		err = rows.Err()
	}
	w.Flush()
	if err == nil {
		err = w.Error()
	}
	if ferr := finish(err == nil); err == nil {
		err = ferr
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// csvQuery turns the argument into a query: a SELECT (or WITH) as given,
// else a table name, matched without regard to case.
func csvQuery(conn *sql.DB, arg string) (string, error) {
	arg = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(arg), ";"))
	first := strings.ToUpper(strings.Fields(arg + " x")[0])
	if first == "SELECT" || first == "WITH" {
		return arg, nil
	}
	tables, err := userTables(conn, nil)
	if err != nil {
		return "", err
	}
	for _, t := range tables {
		if t.name == arg {
			return "SELECT * FROM " + quoteIdent(t.name), nil
		}
	}
	for _, t := range tables {
		if strings.EqualFold(t.name, arg) {
			return "SELECT * FROM " + quoteIdent(t.name), nil
		}
	}
	return "", fmt.Errorf("no table %s (give a table name or a SELECT)", arg)
}

// csvValue writes one value as CSV text: NULL is empty, binary is hex,
// dates and times are ISO 8601.
func csvValue(v any, dbType string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return hex.EncodeToString(x)
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'g', -1, 32)
	case time.Time:
		t := strings.ToUpper(dbType)
		switch {
		case t == "DATE":
			return x.Format("2006-01-02")
		case strings.HasPrefix(t, "TIME WITH"):
			return x.Format("15:04:05.0000-07:00")
		case strings.HasPrefix(t, "TIME"):
			if strings.Contains(t, "TIMESTAMP") {
				if strings.Contains(t, "ZONE") {
					return x.Format("2006-01-02T15:04:05.0000-07:00")
				}
				return x.Format("2006-01-02T15:04:05.0000")
			}
			return x.Format("15:04:05.0000")
		}
		return x.Format(time.RFC3339Nano)
	}
	return fmt.Sprint(v)
}
