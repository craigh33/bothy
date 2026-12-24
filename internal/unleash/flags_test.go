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
			case r.Method == "GET" && !created:
				w.WriteHeader(http.StatusNotFound)
			case r.Method == "GET":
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
