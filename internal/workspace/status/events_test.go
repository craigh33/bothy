package status

import (
	"strings"
	"testing"
)

func TestEvents(t *testing.T) {
	row := Service{Name: "web", Deployment: "web", service: "web", Pods: []Pod{{Name: "web-1", UID: "now"}}}
	raw := []byte(`{"items":[
        {"involvedObject":{"kind":"Pod","name":"web-1","uid":"now"},"type":"Warning","series":{"count":3,"lastObservedTime":"2026-02-03T01:02:03Z"},"reason":"BackOff"},
        {"involvedObject":{"kind":"Pod","name":"web-1","uid":"old"},"type":"Normal","reason":"Obsolete"},
        {"involvedObject":{"kind":"Deployment","name":"web"},"type":"Normal","lastTimestamp":"2026-02-01T01:02:03Z","reason":"Scale"},
        {"involvedObject":{"kind":"Deployment","name":"web-other"},"type":"Warning","reason":"Unavailable"}
    ]}`)
	lines, err := row.Events(raw, false)
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], "Scale") ||
		!strings.Contains(lines[1], "BackOff ×3") {
		t.Fatal(lines, err)
	}
	lines, err = row.Events(raw, true)
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], "Unavailable") ||
		!strings.Contains(lines[1], "BackOff") {
		t.Fatal(lines, err)
	}
}
