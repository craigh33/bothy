package stack

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabase(t *testing.T) {
	s := Stack{}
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
		if err := s.Database("postgres", "restore", tc.name, file, "", tc.replace); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(err)
		}
	}
	if err := s.Database("postgres", "snapshot", "app", "", file, false); !os.IsExist(err) {
		t.Fatal(err)
	}
}

func TestSeedFlags(t *testing.T) {
	for _, existing := range []bool{false, true} {
		created, enabled, strategy := existing, false, false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "GET" && !created:
				w.WriteHeader(http.StatusNotFound)
			case r.Method == "GET":
				fmt.Fprint(w, `{"environments":[{"name":"development","enabled":false,"strategies":[]}]}`)
			case strings.HasSuffix(r.URL.Path, "/features"):
				created = true
			case strings.HasSuffix(r.URL.Path, "/strategies"):
				strategy = true
			case strings.HasSuffix(r.URL.Path, "/on"):
				enabled = true
			default:
				t.Error(r.URL)
			}
		}))
		err := seedFlags(server.URL, map[string]bool{"welcome": true})
		server.Close()
		if err != nil || !created || !strategy || enabled == existing {
			t.Fatal(existing, enabled, err)
		}
	}
}
