package session

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

func TestDisplayLines(t *testing.T) {
	const stamp = "2027-01-02T11:52:41.588280126Z"
	records := []string{stamp + " GET /orders HTTP/1.1 200", "", "👋🏽" + strings.Repeat("界", 49), "a\tb"}
	const width = 22
	lines, sources := LineFormat{Columns: width}.DisplayLines(records)
	if !slices.Equal(lines[:2], []string{"11:52:41.588Z GET ", "/orders HTTP/1.1 200"}) {
		t.Fatalf("split a field: %q", lines)
	}
	joined := make([]string, len(records))
	for i, line := range lines {
		if !utf8.ValidString(line) || runewidth.StringWidth(line) > width {
			t.Fatalf("invalid row %q", line)
		}
		joined[sources[i]] += line
	}
	if sources[2] != 1 || joined[2] != records[2] || joined[3] != "a    b" || !strings.HasPrefix(records[0], stamp) {
		t.Fatal(lines, sources)
	}
}

func TestPhysicalLines(t *testing.T) {
	for _, width := range []int{0, 12} {
		lines, sources := LineFormat{Columns: width}.DisplayLines([]string{"first\r\n\nsecond\n", "next"})
		if !slices.Equal(lines, []string{"first", "", "second", "", "next"}) ||
			!slices.Equal(sources, []int{0, 0, 0, 0, 1}) {
			t.Fatalf("width %d: %q %v", width, lines, sources)
		}
	}
}

func TestFullTimestamp(t *testing.T) {
	const stamp = "2027-01-02T11:52:41.588280126Z"
	record := stamp + " " + strings.Repeat("👩🏽‍💻", 500)
	lines, _ := LineFormat{Columns: 240, FullTimestamp: true}.DisplayLines([]string{record})
	for _, line := range lines {
		if len(line) > MaxRowBytes || !utf8.ValidString(line) || strings.HasPrefix(line, "\u200d") {
			t.Fatalf("invalid row %q", line)
		}
	}
	if strings.Join(lines, "") != record {
		t.Fatal("lost timestamp or part of a long record")
	}
}
