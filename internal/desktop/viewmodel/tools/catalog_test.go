package tools

import (
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestCatalog(t *testing.T) {
	catalog := Catalog(workspace.Workspace{}, "")
	for _, id := range []string{app.Init, app.OpenProject} {
		tool := app.SearchTools(catalog, id)[0]
		field := tool.Fields[0]
		if field.Default != "" || !strings.Contains(field.Hint, "absolute") {
			t.Errorf("no workspace open, got %#v", field)
		}
		if _, err := Prepare(workspace.Workspace{}, tool, map[string]string{field.Key: "relative"}); err == nil {
			t.Errorf("%s accepted a relative path without a project", id)
		}
	}
}

func TestSearch(t *testing.T) {
	i18n.SetLanguage("de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	w := workspace.Workspace{File: t.TempDir() + "/bothy.yaml"}
	w.State.Namespace = "preview"
	catalog := Catalog(w, "api")
	for query, id := range map[string]string{"ports --repair": "repair", "db snapshot": app.SnapshotDB, "Snapshot speichern": app.SnapshotDB, "Protokolle lesen": "logs"} {
		if hits := Search(catalog, query); len(hits) == 0 || hits[0].ID != id {
			t.Errorf("%q gave %+v", query, hits)
		}
	}
}
