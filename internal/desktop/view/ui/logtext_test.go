//go:build desktop

package ui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestLogSegments(t *testing.T) {
	for _, line := range []string{"", "  日本語\t✓  ", "10:20:03   INFO  GET /orders   200  12 ms", strings.Repeat("a ", 100), strings.Repeat("👩🏽‍💻", 100)} {
		var text strings.Builder
		for _, part := range logSegments(line, false) {
			segment, ok := part.(*widget.TextSegment)
			if !ok || !segment.Style.Inline || !segment.Style.TextStyle.Monospace {
				t.Fatal(part)
			}
			text.WriteString(segment.Text)
			switch strings.TrimSpace(segment.Text) {
			case "GET", "200":
				if segment.Style.ColorName != theme.ColorNameSuccess {
					t.Fatal(segment)
				}
			}
		}
		if text.String() != line {
			t.Fatalf("got %q for %q", text.String(), line)
		}
	}
	for _, part := range logSegments(strings.Repeat("界", 800), true) {
		segment, ok := part.(*widget.TextSegment)
		if !ok || !utf8.ValidString(segment.Text) || !strings.HasSuffix(segment.Text, "…") {
			t.Fatal(part)
		}
	}
}
