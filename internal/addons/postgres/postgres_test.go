package postgres

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

func TestDatabase(t *testing.T) {
	s := cluster.Target{}
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "snapshot")
	if err := os.WriteFile(file, []byte("invalid dump"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		replace bool
		want    string
	}{
		{"app", false, "--replace"},
		{"postgres://remote/app", true, "local database"},
		{"app", true, "custom-format"},
	} {
		if err := Run(
			&s,
			"postgres",
			"restore",
			tc.name,
			file,
			"",
			tc.replace,
		); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Fatal(err)
		}
	}
	if err := Run(&s, "postgres", "unknown", "app", "", file, false); err == nil ||
		!strings.Contains(err.Error(), "unknown database operation") {
		t.Fatal(err)
	}
	if err := Run(&s, "postgres", "snapshot", "app", "", file, false); !os.IsExist(err) {
		t.Fatal(err)
	}
}
