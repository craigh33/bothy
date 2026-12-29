//go:build integration

package integration

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/preview"
)

func TestPreviewRouteAPI(t *testing.T) {
	g := preview.Gateway{
		Domain:    "preview.example",
		Namespace: "platform",
		Name:      "private",
		UID:       "uid",
		Listener:  "https",
		Proxy:     "auth",
		ProxyUID:  "proxy",
		Port:      8443,
	}
	r := preview.Route{Gateway: g, Name: "pr-42-shop", Claim: strings.Repeat("a", 32), Generation: 1}
	v := preview.Version{UID: "uid-1", ResourceVersion: "21"}
	for _, tc := range []routeCase{
		{"GET", 404, preview.Version{}, nil}, {"GET", 200, v, nil}, {"GET", 403, preview.Version{}, preview.ErrDenied},
		{"POST", 201, preview.Version{}, nil}, {"POST", 409, preview.Version{}, preview.ErrConflict},
		{"PUT", 200, v, nil}, {"PUT", 409, v, preview.ErrConflict}, {"DELETE", 200, v, nil}, {"DELETE", 409, v, preview.ErrConflict},
	} {
		t.Run(tc.method, func(t *testing.T) { tc.run(t, r) })
	}
}

type routeCase struct {
	method  string
	code    int
	version preview.Version
	want    error
}

func (tc routeCase) run(t *testing.T, r preview.Route) {
	path := "/apis/gateway.networking.k8s.io/v1/namespaces/platform/httproutes"
	if tc.method != http.MethodPost {
		path += "/" + r.Name
	}
	h := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != tc.method || req.URL.Path != path {
			t.Errorf("unexpected %s %s", req.Method, req.URL)
		}
		if tc.method != http.MethodGet {
			tc.checkBody(t, req)
		}
		w.WriteHeader(tc.code)
		if tc.method == http.MethodGet && tc.code == http.StatusOK {
			doc := r.Manifest()
			meta, _ := doc["metadata"].(map[string]any)
			meta["generation"], meta["uid"], meta["resourceVersion"] = 1, tc.version.UID, tc.version.ResourceVersion
			if err := json.NewEncoder(w).Encode(doc); err != nil {
				t.Error(err)
			}
		}
	}))
	defer h.Close()
	k := preview.Kubernetes{Server: h.URL, Controller: "test/controller", Transport: h.Client().Transport}
	var err error
	switch tc.method {
	case http.MethodGet:
		var result preview.Observation
		result, err = k.Lookup(t.Context(), r.Gateway, r.Name)
		if result.Version != tc.version || result.Ready || (tc.version.UID != "" && result.Route != r) {
			t.Fatal("unexpected route", result)
		}
	case http.MethodDelete:
		err = k.Delete(t.Context(), r, tc.version)
	default:
		err = k.Put(t.Context(), r, tc.version)
	}
	if !errors.Is(err, tc.want) {
		t.Fatalf("got %v, want %v", err, tc.want)
	}
}

func (tc routeCase) checkBody(t *testing.T, req *http.Request) {
	t.Helper()
	var body struct {
		Metadata      preview.Version `json:"metadata"`
		Preconditions preview.Version `json:"preconditions"`
		Spec          json.RawMessage `json:"spec"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	if tc.method == http.MethodDelete {
		if body.Preconditions != tc.version {
			t.Errorf("wrong delete conditions %+v", body.Preconditions)
		}
	} else if body.Metadata != tc.version || len(body.Spec) == 0 {
		t.Error("wrong resource version or missing route")
	}
}
