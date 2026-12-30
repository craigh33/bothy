package unleash

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSeed(t *testing.T) {
	for _, existing := range []bool{false, true} {
		created, enabled, strategy := existing, false, false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && !created:
				w.WriteHeader(http.StatusNotFound)
			case r.Method == http.MethodGet:
				_, _ = fmt.Fprint(w, `{"environments":[{"name":"development","enabled":false,"strategies":[]}]}`)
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
		err := Seed(server.URL, map[string]bool{"welcome": true})
		server.Close()
		if err != nil || !created || !strategy || enabled == existing {
			t.Fatal(existing, enabled, err)
		}
	}
}

func TestSeedUnavailableFeature(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var created int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					created++
					return
				}
				w.WriteHeader(code)
			}))
			err := Seed(server.URL, map[string]bool{"welcome": true})
			server.Close()
			if err == nil || (code == http.StatusNotFound && created != 1) ||
				(code == http.StatusForbidden && created != 0) {
				t.Fatalf("create calls = %d, error = %v", created, err)
			}
		})
	}
}
