package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestInspect(t *testing.T) {
	var w workspace.Workspace
	w.Owner = "123456789abc"
	w.StatePath = filepath.Join(t.TempDir(), "state.json")
	for _, ns := range []string{"bothy-123456789abc", "bothy-other"} {
		if err := os.WriteFile(
			w.StatePath,
			[]byte(`{"phase":"stopped","runtime":"kind","cluster":"demo","namespace":"`+ns+`"}`),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		got := inspect(context.Background(), w, "", overview)
		if (got.err == nil) != (ns == "bothy-"+w.Owner) || len(got.rows) != 0 {
			t.Fatal(got)
		}
	}
}
