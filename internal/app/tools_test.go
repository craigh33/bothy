package app

import (
	"reflect"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestSearchTools(t *testing.T) {
	picker := Tools(workspace.Workspace{}, "")
	if len(SearchTools(picker, "db restore")) != 0 || len(SearchTools(picker, "ports --repair")) != 0 {
		t.Fatal("offered a workspace action in the project picker")
	}
	catalog := Tools(savedWorkspace(t, t.TempDir(), "review"), "postgres")
	for query, want := range map[string]string{
		" db SNAPSHOT ": SnapshotDB, "db restore": Restore, "snapshot": SnapshotDB,
		"providers": "providers", "Start with options": Up, "shell": Shell,
		"ports --repair": repair, "  SERVICES --reset ": reset,
	} {
		hits := SearchTools(catalog, query)
		if len(hits) == 0 || hits[0].ID != want {
			t.Errorf("%q should list %s first, got %v", query, want, hits)
		}
	}
	if !reflect.DeepEqual(SearchTools(catalog, " "), catalog) || len(SearchTools(catalog, "db")) < 5 ||
		len(SearchTools(catalog, "missing-tool")) != 0 {
		t.Error("unexpected search results")
	}
}
