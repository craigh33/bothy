package tui

import (
	"testing"

	"github.com/craigh33/bothy/internal/store"
)

func TestInspect(t *testing.T) {
	d := switchDashboard(t)
	w := d.w
	state := w.State
	state.Phase = stoppedPhase
	if err := store.Save(w.StatePath, state); err != nil {
		t.Fatal(err)
	}
	got := inspect(t.Context(), w, "", overview)
	if got.err != nil || got.state.Phase != stoppedPhase || got.serviceSummary != "Disabled (2)   api, worker" {
		t.Fatal(got)
	}
	state.Namespace = "bothy-other"
	if err := store.Save(w.StatePath, state); err != nil {
		t.Fatal(err)
	}
	if got = inspect(t.Context(), w, "", overview); got.err == nil || len(got.rows) != 0 {
		t.Fatal(got)
	}
}
