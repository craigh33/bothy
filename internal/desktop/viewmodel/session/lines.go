package session

import (
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
)

// DisplayLines wraps output at field boundaries, splitting only fields wider than the viewport.
// The second slice maps each displayed line to its original, unmodified record.
func DisplayLines(records []string, columns int) ([]string, []int) {
	lines := make([]string, 0, len(records))
	sources := make([]int, 0, len(records))
	for i, record := range records {
		line := strings.ReplaceAll(record, "\t", "    ")
		if stamp, body, ok := strings.Cut(line, " "); ok && strings.HasSuffix(stamp, "Z") {
			if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
				line = t.Format("15:04:05.000Z ") + body
			}
		}
		start, end, width := 0, 0, 0
		for word := range strings.SplitAfterSeq(line, " ") {
			for part := range strings.SplitSeq(runewidth.Wrap(word, columns), "\n") {
				n := runewidth.StringWidth(part)
				if width > 0 && width+n > columns {
					lines = append(lines, line[start:end])
					sources = append(sources, i)
					start, width = end, 0
				}
				end += len(part)
				width += n
			}
		}
		lines = append(lines, line[start:])
		sources = append(sources, i)
	}
	return lines, sources
}
