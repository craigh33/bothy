package workspace

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestRows(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Toggle(0)
	s := m.Snapshot
	s.Rows = []status.Service{
		{Name: "api", Status: "Ready", Source: "local", Ready: 1, Desired: 1, Ports: []string{"9000", "9001"}},
		{Name: "db", Status: "Starting", Source: "add-on", Desired: 1},
	}
	got := Rows(m.Selection, s)
	want := []Row{
		{
			Name:       "api",
			State:      "Ready",
			Source:     "local",
			Ready:      "1/1",
			Ports:      "9000, 9001",
			Selection:  0,
			Edited:     true,
			Saved:      true,
			Overridden: true,
		},
		{Name: "web", State: "Not running", Source: "published", Selection: 1, Enabled: true, Saved: true},
		{Name: "db", State: "Starting", Source: "add-on", Ready: "0/1", Selection: -1},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %+v, want %+v", got, want)
	}
	s.Err = errors.New("stale")
	got = Rows(m.Selection, s)
	if !got[0].Stale || !got[2].Stale || got[1].State != Unknown {
		t.Fatal("retained rows should be marked stale", got)
	}
	s.Rows = nil
	if got = Rows(m.Selection, s); got[0].State != Unknown {
		t.Fatal("failed read must not infer live state from a draft", got)
	}
	if got = Rows(m.Selection, m.Snapshot); got[0].State != NotRunning {
		t.Fatal("draft overwrote observed absence", got)
	}
}

func TestRowsExternal(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Snapshot.External = []workspace.ServiceSelection{
		{Name: "payments", Owner: config.OwnerLinked},
		{Name: "shipping", Owner: config.OwnerSkaffold},
	}
	rows := Rows(m.Selection, m.Snapshot)
	if len(rows) != 4 || len(m.Selection.Rows) != 2 {
		t.Fatal("only managed projects get switches", rows)
	}
	for _, r := range rows[2:] {
		m.Selected = r.Name
		if r.Selection != -1 || r.State != ReadOnly || len(m.ServiceActions()) > 0 {
			t.Fatal("external service has local actions", r)
		}
		detail := Details(m.Snapshot, r.Name, app.Overview, "")
		if len(detail) != 1 || !strings.Contains(detail[0], r.Source) || !strings.Contains(detail[0], "Read-only") {
			t.Fatal(detail)
		}
	}
}

func TestRowsReadOnly(t *testing.T) {
	if got := Rows(nil, app.Snapshot{}); len(got) != 0 {
		t.Fatal(got)
	}
	s := app.Snapshot{
		Selections: []workspace.ServiceSelection{{Name: "api", Enabled: true, Pinned: true}},
		Rows:       []status.Service{{Name: "api", Status: "Ready"}},
	}
	got := Rows(nil, s)
	if len(got) != 1 || got[0].Selection != -1 || !got[0].Pinned || got[0].State != "Ready" {
		t.Fatal(got)
	}
}
