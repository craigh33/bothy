// Package session manages bounded output for desktop log windows.
package session

import (
	"bytes"
	"strings"
	"sync"
)

const (
	logBytes = 256 << 10
	logLines = 1000
)

// LogTail retains a bounded tail even when the user pauses the log view.
type LogTail struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	changed bool
}

// Write receives chunks from the log stream without blocking on a UI refresh.
func (l *LogTail) Write(data []byte) (int, error) {
	n := len(data)
	l.mu.Lock()
	defer l.mu.Unlock()
	if n >= logBytes {
		l.buf.Reset()
		data = data[n-logBytes:]
	} else if excess := l.buf.Len() + n - logBytes; excess > 0 {
		l.buf.Next(excess)
	}
	l.buf.Write(data)
	l.changed = true
	return n, nil
}

// Snapshot returns up to 1,000 recent lines or nil if no new output arrived.
func (l *LogTail) Snapshot() []string {
	l.mu.Lock()
	if !l.changed {
		l.mu.Unlock()
		return nil
	}
	l.changed = false
	text := l.buf.String()
	l.mu.Unlock()
	text = strings.TrimSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\r")
	start := len(text)
	for range logLines {
		start = strings.LastIndexByte(text[:start], '\n')
		if start < 0 {
			break
		}
	}
	text = strings.ToValidUTF8(text[start+1:], "�")
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}
