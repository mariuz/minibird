package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLiteral(t *testing.T) {
	cases := []struct {
		v    any
		c    column
		want string
	}{
		{nil, column{typ: ftInteger}, "NULL"},
		{int64(-42), column{typ: ftInteger}, "-42"},
		{"12.3456", column{typ: ftBigint}, "12.3456"},
		{"170141183460469231731687303715884105727", column{typ: ftInt128}, "170141183460469231731687303715884105727"},
		{1.5e10, column{typ: ftDouble}, "1.5E+10"},
		{"NaN", column{typ: ftDecfloat34}, "CAST('NaN' AS DECFLOAT(34))"},
		{true, column{typ: ftBoolean}, "TRUE"},
		{"1990-05-01", column{typ: ftDate}, "DATE '1990-05-01'"},
		{"23:59:59.9999 America/New_York ", column{typ: ftTimeTZ}, "TIME '23:59:59.9999 America/New_York'"},
		{"2026-11-30 10:00:00.0000", column{typ: ftTimestamp}, "TIMESTAMP '2026-11-30 10:00:00.0000'"},
		{"O'Brien", column{typ: ftVarchar}, "'O''Brien'"},
		{[]byte{0, 255}, column{typ: ftChar, cset: charsetOctet}, "x'00ff'"},
		{"line1\nline2", column{typ: ftBlob, sub: 1}, "'line1\nline2'"},
		{[]byte{0xde, 0xad}, column{typ: ftBlob}, "x'dead'"},
		{[]byte{}, column{typ: ftBlob}, "CAST('' AS BLOB SUB_TYPE BINARY)"},
	}
	for _, c := range cases {
		got, err := literal(c.v, c.c)
		if err != nil || got != c.want {
			t.Errorf("literal(%#v, type %d) = %q, %v; want %q", c.v, c.c.typ, got, err, c.want)
		}
	}
	if _, err := literal(struct{}{}, column{name: "x", typ: ftInteger}); err == nil {
		t.Error("literal accepted an unknown value type")
	}
}

func TestLongLiterals(t *testing.T) {
	// Pieces stay under Firebird's 16383-character literal limit, never
	// split a character, and only blobs become a blob expression.
	long := strings.Repeat("é", literalChunk) // 2 bytes each
	got := textLiteral(long, true)
	if !strings.HasPrefix(got, "CAST('") || !strings.Contains(got, "' AS BLOB SUB_TYPE TEXT) || '") {
		t.Errorf("text blob literal starts %q", got[:40])
	}
	pieces := strings.Split(got, " || ")
	joined := ""
	for _, p := range pieces {
		p = strings.TrimSuffix(strings.TrimPrefix(p, "CAST("), " AS BLOB SUB_TYPE TEXT)")
		if utf8.RuneCountInString(p) > 16383 || !utf8.ValidString(p) {
			t.Fatalf("piece of %d characters, valid %v", utf8.RuneCountInString(p), utf8.ValidString(p))
		}
		joined += strings.Trim(p, "'")
	}
	if joined != long {
		t.Error("text pieces don't join back to the value")
	}
	if v := textLiteral(strings.Repeat("a", literalChunk+1), false); strings.Contains(v, "CAST") || !strings.Contains(v, "' || '") {
		t.Errorf("long varchar literal: %q...", v[:20])
	}
	b := binaryLiteral(make([]byte, 2*literalChunk+1), true)
	if strings.Count(b, " || ") != 2 || !strings.HasPrefix(b, "CAST(x'") {
		t.Errorf("binary blob literal has %d joins", strings.Count(b, " || "))
	}
}

func TestSplitSchema(t *testing.T) {
	ddl := "SET SQL DIALECT 3;\n/* Table: A, Owner: SYSDBA */\nCREATE TABLE A (X INT);\n" +
		"/* Table: B, Owner: SYSDBA */\nCREATE TABLE B (Y INT);\nCOMMIT WORK;\n" +
		"ALTER TABLE B ADD FOREIGN KEY (Y) REFERENCES A (X);\nCOMMIT WORK;\n"
	head, tail := splitSchema(ddl)
	if !strings.HasSuffix(head, "CREATE TABLE B (Y INT);\nCOMMIT WORK;\n") || !strings.HasPrefix(tail, "ALTER TABLE B") {
		t.Errorf("split at the wrong place:\nhead %q\ntail %q", head, tail)
	}
	if head, tail := splitSchema("SET SQL DIALECT 3;\n"); tail != "" || head != "SET SQL DIALECT 3;\n" {
		t.Error("a schema without tables should stay whole")
	}
}

func TestCSVValue(t *testing.T) {
	if got := csvValue(nil, "VARYING"); got != "" {
		t.Errorf("NULL = %q", got)
	}
	if got := csvValue([]byte{1, 2}, "BLOB"); got != "0102" {
		t.Errorf("binary = %q", got)
	}
	if got := csvValue(0.1, "DOUBLE"); got != "0.1" {
		t.Errorf("double = %q", got)
	}
}
