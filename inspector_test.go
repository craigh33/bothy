package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvents(t *testing.T) {
	row := serviceStatus{Name: "web", deployment: "web", service: "web", pods: []pod{{Name: "web-1", UID: "now"}}}
	raw := []byte(`{"items":[
        {"involvedObject":{"kind":"Pod","name":"web-1","uid":"now"},"type":"Warning","series":{"count":3,"lastObservedTime":"2026-02-03T01:02:03Z"},"reason":"BackOff"},
        {"involvedObject":{"kind":"Pod","name":"web-1","uid":"old"},"type":"Normal","reason":"Obsolete"},
        {"involvedObject":{"kind":"Deployment","name":"web"},"type":"Normal","lastTimestamp":"2026-02-01T01:02:03Z","reason":"Scale"},
        {"involvedObject":{"kind":"Deployment","name":"web-other"},"type":"Warning","reason":"Unavailable"}
    ]}`)
	lines, err := row.events(raw, false)
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], "Scale") || !strings.Contains(lines[1], "BackOff ×3") {
		t.Fatal(lines, err)
	}
	lines, err = row.events(raw, true)
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], "Unavailable") || !strings.Contains(lines[1], "BackOff") {
		t.Fatal(lines, err)
	}
}

func TestInspect(t *testing.T) {
	var w workspace
	w.Owner = "123456789abc"
	w.path = filepath.Join(t.TempDir(), "state.json")
	for _, ns := range []string{"bothy-123456789abc", "bothy-other"} {
		if err := os.WriteFile(w.path, []byte(`{"phase":"stopped","runtime":"kind","cluster":"demo","namespace":"`+ns+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
		got := w.inspect(context.Background(), "", overview)
		if (got.err == nil) != (ns == "bothy-"+w.Owner) || len(got.rows) != 0 {
			t.Fatal(got)
		}
	}
}
