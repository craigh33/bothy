package function

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidate(t *testing.T) {
	for _, target := range []Target{
		{Protocol: "http", Port: 0},
		{Protocol: cloudEvent, Port: 65536},
		{Protocol: "remote", Port: 80},
		{Protocol: lambda, Port: 8080, Path: "/other"},
		{Protocol: "http", Port: 80, Path: "//example.com"},
		{Protocol: "http", Port: 80, Path: "/orders?token=PRIVATE"},
		{Protocol: "http", Port: 80, Path: "/../admin"},
	} {
		if err := target.Validate(); err == nil {
			t.Fatal("accepted invalid target", target)
		}
	}
}

func TestFixture(t *testing.T) {
	target := Target{Protocol: cloudEvent, Port: 8080}
	dir := "../../../examples/function"
	if _, err := target.Fixture(dir, "events/cloud.json"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"events/order.json", "events", "../function/events/cloud.json", "/etc/hosts"} {
		if _, err := target.Fixture(dir, path); err == nil {
			t.Fatal(path)
		}
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(t.TempDir(), "external"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	path, err := os.Readlink(filepath.Join(root, "link"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	target.Protocol = "http"
	if _, err = target.Fixture(root, "link"); err == nil {
		t.Fatal("followed escaping link")
	}
	for _, value := range []string{"", "[]", "{PRIVATE", "{} {}", strings.Repeat(" ", maxBytes) + "{}"} {
		if err = os.WriteFile(filepath.Join(root, "event"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = target.Fixture(root, "event"); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal(err)
		}
	}
}

func TestInvoke(t *testing.T) {
	for _, tc := range []struct{ protocol, path, endpoint, contentType, file string }{
		{"http", "/orders", "/orders", "application/json", "order.json"},
		{lambda, "", invocationPath, "application/json", "order.json"},
		{cloudEvent, "/events", "/events", "application/cloudevents+json", "cloud.json"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			target := Target{Protocol: tc.protocol, Port: 8080, Path: tc.path}
			data, err := target.Fixture("../../../examples/function", "events/"+tc.file)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.endpoint ||
					r.Header.Get("Content-Type") != tc.contentType {
					t.Error(r.Method, r.URL, r.Header)
				}
				got, err := io.ReadAll(r.Body)
				if err != nil || string(got) != string(data) {
					t.Error("fixture changed")
				}
				_, _ = io.WriteString(w, `{"done":true}`)
			}))
			defer srv.Close()
			result, err := target.Invoke(t.Context(), srv.Listener.Addr().(*net.TCPAddr).Port, data)
			if err != nil || result.Status != 200 || string(result.Response) != `{"done":true}` {
				t.Fatal(result, err)
			}
		})
	}
}

func TestResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		ok   bool
	}{
		{"empty", 204, "", true}, {"handler", 200, "PRIVATE", false}, {"redirect", 307, "", false},
		{"malformed", 200, "{PRIVATE", false}, {"limit", 200, strings.Repeat("1", maxBytes+1), false}, {"error", 503, "PRIVATE", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var count atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				count.Add(1)
				if tc.name == "handler" {
					w.Header().Set("X-Amz-Function-Error", "Unhandled")
				}
				w.Header().Set("Location", "/next")
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			target := Target{Protocol: lambda, Port: 8080}
			result, err := target.Invoke(t.Context(), srv.Listener.Addr().(*net.TCPAddr).Port, []byte("{}"))
			if count.Load() != 1 || (err == nil) != tc.ok || result.Response != nil ||
				err != nil && strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal(result.Status, err, count.Load())
			}
		})
	}
}
