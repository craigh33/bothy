package viewmodel

import (
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestCatalogSearch(t *testing.T) {
	_, w, _ := testModel(t)
	catalog := NewCatalog(w, "api")
	if len(catalog.Search("db restore")) != 0 {
		t.Fatal("offered a database restore before launch")
	}
	w.State.Namespace = w.Namespace
	catalog = NewCatalog(w, "postgres")
	for query, want := range map[string]string{
		" db SNAPSHOT ": app.SnapshotDB, "db restore": app.Restore,
		"providers": "providers", "Start with options": app.Up, "shell": app.Shell,
	} {
		hits := catalog.Search(query)
		if len(hits) == 0 || hits[0].ID != want {
			t.Errorf("%q should list %s first, got %v", query, want, hits)
		}
	}
	if len(catalog.Search("db")) < 5 || len(catalog.Search("missing-tool")) != 0 {
		t.Error("unexpected search results")
	}
}

func TestReview(t *testing.T) {
	_, w, _ := testModel(t)
	w.State.Namespace = w.Namespace
	w.State.Cluster = "dev-local"
	tool := NewCatalog(w, "postgis").Search("db restore")[0]
	plan, err := app.Prepare(w, tool.ID, map[string]string{app.Service: "postgis", "name": "before-edit"})
	if err != nil {
		t.Fatal(err)
	}
	message := Review(w, tool, plan)
	for _, value := range []string{tool.Confirm, w.File, "shop@review", "dev-local", "postgis", "Database   app", "before-edit"} {
		if !strings.Contains(message, value) {
			t.Errorf("missing %q in %q", value, message)
		}
	}
}

func TestActions(t *testing.T) {
	s := workspace.State{Phase: "watching", WatchConfig: true}
	if actions := Actions(s); actions[len(actions)-1].Action != workspace.Unwatch {
		t.Fatal("active config watch has no stop action")
	}
	s.Phase = "failed"
	if actions := Actions(s); actions[len(actions)-1].Action != workspace.Watch {
		t.Fatal("watch cannot be restarted after a failed launch")
	}
}
