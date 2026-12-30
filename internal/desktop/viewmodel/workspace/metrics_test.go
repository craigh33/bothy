package workspace

import (
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestRecordUsage(t *testing.T) {
	m, _, _ := testModel(t)
	m.View = app.Metrics
	var sample status.Usage
	for i := range 75 {
		sample.CPU = float64(i)
		m.recordUsage(app.Snapshot{Rows: []status.Service{{Name: "api", Usage: &sample}, {Name: "web"}}})
	}
	history := m.History["api"]
	if len(history) != 60 || history[0].CPU != 15 || history[59].CPU != 74 || len(m.History["web"]) != 0 {
		t.Fatal("expected the latest 60 complete samples", history)
	}
}

func TestUsageAcrossLaunches(t *testing.T) {
	m, w, _ := testModel(t)
	m.View = app.Metrics
	s := app.Snapshot{Updated: time.Now(), State: w.State}
	s.State.Phase = "running"
	api := status.Service{Name: "api", Usage: &status.Usage{CPU: 12}}
	s.Rows = []status.Service{api}
	m.receive(w, s, nil, false)
	m.receive(w, s, nil, false)
	if len(m.History["api"]) != 2 {
		t.Fatal("refresh dropped samples")
	}
	s.Rows = nil
	s.State.Phase = "stopped"
	m.receive(w, s, nil, false)
	if len(m.History) != 0 {
		t.Fatal("stopped workspace retained metrics")
	}
	s.Rows, s.State.Phase = []status.Service{api}, "running"
	m.receive(w, s, nil, false)
	s.State.ClusterID = "new"
	m.receive(w, s, nil, false)
	if len(m.History["api"]) != 1 {
		t.Fatal("cluster inherited metrics")
	}
	s.Rows = []status.Service{{Name: "web"}}
	m.receive(w, s, nil, false)
	if len(m.History) != 0 {
		t.Fatal("removed service retained metrics")
	}
}
