package workspace

import (
	"os"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestRefreshInventory(t *testing.T) {
	m, w, q := testModel(t)
	m.RefreshInventory()
	q.next(t)()
	if len(m.Workspaces) != 0 || m.InventoryHint != "No saved workspaces yet." {
		t.Fatal(m.Workspaces, m.InventoryHint)
	}
	s := workspace.State{
		Path:        w.File,
		Namespace:   w.Namespace,
		Environment: "review",
		Phase:       "stopped",
		Runtime:     "kind",
		Cluster:     "bothy-test",
	}
	if err := store.Save(w.StatePath, s); err != nil {
		t.Fatal(err)
	}
	m.RefreshInventory()
	q.next(t)()
	if len(m.Workspaces) != 1 || m.InventoryHint != "" {
		t.Fatal(m.Workspaces, m.InventoryHint)
	}
	saved := m.Workspaces[0]
	m.Open(workspace.Workspace{Home: w.Home, File: saved.Path, State: saved})
	q.next(t)()
	if m.Current.Owner != w.Owner || m.Problem != "" {
		t.Fatal(m.Current.Owner, m.Problem)
	}
	if err := os.WriteFile(w.StatePath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	m.RefreshInventory()
	q.next(t)()
	if len(m.Workspaces) != 0 || m.InventoryHint == "" {
		t.Fatal("stale or unreadable inventory", m.InventoryHint)
	}
}

func TestCloseDuringInventoryRefresh(t *testing.T) {
	m, _, q := testModel(t)
	m.RefreshInventory()
	update := q.next(t)
	before := m.InventoryHint
	m.Close()
	update()
	if m.InventoryHint != before {
		t.Fatal("published a late sidebar update")
	}
}
