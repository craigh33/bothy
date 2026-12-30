package skaffold

import (
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
)

func TestSessionFor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session")
	current, err := sessionFor(path, "run", "original")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Save(path, current); err != nil {
		t.Fatal(err)
	}
	if _, err = sessionFor(path, "delete", "changed"); err == nil {
		t.Fatal("different input was allowed to delete the original deployment")
	}
	if got, err := sessionFor(path, "delete", "original"); err != nil || got != current {
		t.Fatal(got, err)
	}
}
