package tools

import (
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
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
