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
	lines, sources := DisplayLines(records, width)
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
