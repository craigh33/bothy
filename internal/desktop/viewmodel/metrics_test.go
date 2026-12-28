package viewmodel

import (
	"testing"

	"github.com/craigh33/bothy/internal/status"
)

func TestRecordUsage(t *testing.T) {
	m, _, _ := testModel(t)
	var sample status.Usage
	for i := range 75 {
		sample.CPU = float64(i)
		m.recordUsage([]status.Service{{Name: "api", Usage: &sample}, {Name: "web"}})
	}
	history := m.History["api"]
	if len(history) != 60 || history[0].CPU != 15 || history[59].CPU != 74 || len(m.History["web"]) != 0 {
		t.Fatal("expected the latest 60 complete samples", history)
	}
}
