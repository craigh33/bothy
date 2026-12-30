package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestListWorkspaces(t *testing.T) {
	home := t.TempDir()
	for _, id := range []string{"aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc"} {
		dir := filepath.Join(home, "stacks", id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		s := workspace.State{Name: "shop", Namespace: "bothy-" + id, Path: "shop.yaml", Phase: "stopped"}
		if err := store.Save(filepath.Join(dir, "state.json"), s); err != nil {
			t.Fatal(err)
		}
	}
	broken := filepath.Join(home, "stacks", "bbbbbbbbbbbb", "state.json")
	if err := os.WriteFile(broken, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, warnings bytes.Buffer
	if err := listWorkspaces(home, true, false, &out, &warnings); err != nil {
		t.Fatal(err)
	}
	var rows []status.Summary
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != "aaaaaaaaaaaa" || rows[1].ID != "cccccccccccc" {
		t.Fatal(rows)
	}
	if !strings.Contains(warnings.String(), broken) || !strings.Contains(warnings.String(), "restore") {
		t.Fatal(warnings.String())
	}
	if got, err := os.ReadFile(broken); err != nil || string(got) != "{" {
		t.Fatalf("damaged state changed: %q, %v", got, err)
	}
}
