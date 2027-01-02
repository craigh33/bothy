package session

import (
	"strings"
	"time"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/mattn/go-runewidth"
)

// MaxRowBytes limits text shaping per row. A single grapheme is never split.
const MaxRowBytes = 512

// LineFormat controls display only. Zero columns preserve physical line breaks.
type LineFormat struct {
	Columns       int
	FullTimestamp bool
}

// DisplayLines maps every visual row to the original record for copy and selection.
func (f LineFormat) DisplayLines(records []string) ([]string, []int) {
	lines := make([]string, 0, len(records))
	sources := make([]int, 0, len(records))
	for index, record := range records {
		for line := range strings.SplitSeq(record, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if f.Columns > 0 {
				lines = f.appendWrapped(lines, line)
			} else {
				lines = append(lines, line)
			}
			for len(sources) < len(lines) {
				sources = append(sources, index)
			}
		}
	}
	return lines, sources
}

func (f LineFormat) appendWrapped(lines []string, line string) []string {
	line = strings.ReplaceAll(line, "\t", "    ")
	if stamp, body, ok := strings.Cut(line, " "); !f.FullTimestamp && ok && strings.HasSuffix(stamp, "Z") {
		if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			line = t.Format("15:04:05.000Z ") + body
		}
	}
	start, end, width := 0, 0, 0
	appendPart := func(part string, n int) {
		if end > start && (width+n > f.Columns || end-start+len(part) > MaxRowBytes) {
			lines = append(lines, line[start:end])
			start, width = end, 0
		}
		end += len(part)
		width += n
	}
	for word := range strings.SplitAfterSeq(line, " ") {
		n := runewidth.StringWidth(word)
		if n <= f.Columns && len(word) <= MaxRowBytes {
			appendPart(word, n)
			continue
		}
		clusters := graphemes.FromString(word)
		for clusters.Next() {
			part := clusters.Value()
			appendPart(part, runewidth.StringWidth(part))
		}
	}
	return append(lines, line[start:])
}
