package viewmodel

import (
	"io"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLogTail(t *testing.T) {
	var tail LogTail
	if rows := tail.Snapshot(); rows != nil {
		t.Fatal(rows)
	}
	for _, chunk := range []string{"start\r\npar", "tial", "\n"} {
		if n, err := io.WriteString(&tail, chunk); err != nil || n != len(chunk) {
			t.Fatal(err, n)
		}
	}
	if rows := tail.Snapshot(); !slices.Equal(rows, []string{"start", "partial"}) {
		t.Fatal(rows)
	}
	if rows := tail.Snapshot(); rows != nil {
		t.Fatal("redrew unchanged output")
	}
	if _, err := io.WriteString(&tail, strings.Repeat("old\n", logLines)+"new\n"); err != nil {
		t.Fatal(err)
	}
	if rows := tail.Snapshot(); len(rows) != logLines || rows[len(rows)-1] != "new" {
		t.Fatal(len(rows))
	}
	chunk := strings.Repeat("a", logBytes) + "end"
	if n, err := io.WriteString(&tail, chunk); err != nil || n != len(chunk) {
		t.Fatal(n, err)
	}
	if rows := tail.Snapshot(); len(rows) != 1 || len(rows[0]) != logBytes || !strings.HasSuffix(rows[0], "end") {
		t.Fatal(len(rows))
	}
	if _, err := io.WriteString(&tail, "\xf0"); err != nil {
		t.Fatal(err)
	}
	if rows := tail.Snapshot(); !utf8.ValidString(rows[0]) || tail.buf.Len() > logBytes {
		t.Fatal("invalid partial stream")
	}
	if _, err := io.WriteString(&tail, "\x9f\x8c\x8d"); err != nil {
		t.Fatal(err)
	}
	if rows := tail.Snapshot(); !strings.HasSuffix(rows[0], "🌍") {
		t.Fatal("partial UTF-8 character was lost")
	}
}
