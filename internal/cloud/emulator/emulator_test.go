package emulator

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

const topic = "/v1/projects/bothy-local/topics/orders"
const subscription = "/v1/projects/bothy-local/subscriptions/workers"

type resourceServer struct {
	t               *testing.T
	mu              sync.Mutex
	service         string
	objects, lookup map[string]string
}

func (d *resourceServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if (d.service == config.Azurite) != strings.HasPrefix(
		r.Header.Get("Authorization"),
		"SharedKey bothylocal:",
	) {
		d.t.Error("incorrect workspace account")
	}
	if r.Method == http.MethodGet {
		data, ok := d.objects[r.RequestURI]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, data)
		return
	}
	key, ok := d.lookup[r.Method+" "+r.RequestURI]
	if !ok {
		d.t.Error("unexpected resource", r.RequestURI)
	}
	if _, exists := d.objects[key]; exists {
		d.t.Error("rewrote existing object")
	}
	if key == subscription && d.objects[topic] == "" {
		d.t.Error("missing prerequisite topic")
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		d.t.Error(err)
	}
	d.objects[key] = string(data)
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(data)
}

func TestEnsure(t *testing.T) {
	for _, tt := range []struct {
		service   string
		port      int
		resources config.CloudResources
		lookup    map[string]string
	}{
		{config.GCS, 4443, config.CloudResources{Buckets: []string{"orders"}}, map[string]string{
			"POST /storage/v1/b?project=bothy-local": "/storage/v1/b/orders",
		}},
		{config.PubSub, 8085, config.CloudResources{Topics: []string{"orders"}, Subscriptions: map[string]string{"workers": "orders"}}, map[string]string{
			"PUT " + topic: topic, "PUT " + subscription: subscription,
		}},
		{config.Azurite, config.BlobPort, config.CloudResources{Containers: []string{"orders"}}, map[string]string{
			"PUT /bothylocal/orders?restype=container": "/bothylocal/orders?restype=container",
		}},
		{config.Azurite, config.QueuePort, config.CloudResources{Queues: []string{"orders"}}, map[string]string{
			"PUT /bothylocal/orders": "/bothylocal/orders?comp=metadata",
		}},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.service, tt.port), func(t *testing.T) {
			data := &resourceServer{t: t, service: tt.service, objects: map[string]string{}, lookup: tt.lookup}
			server := httptest.NewServer(data)
			defer server.Close()
			c := client{endpoint: server.URL, http: server.Client()}
			if tt.service == config.Azurite {
				c.key = []byte("test")
			}
			for range 2 {
				if err := c.ensure(tt.service, tt.port, tt.resources); err != nil {
					t.Fatal(err)
				}
			}
			data.mu.Lock()
			defer data.mu.Unlock()
			if len(data.objects) != len(tt.lookup) {
				t.Fatal(data.objects)
			}
		})
	}
}

func TestExistingSubscription(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		code       int
	}{
		{"moved", `{"topic":"hidden"}`, 200},
		{"push", `{"topic":"projects/bothy-local/topics/orders","pushConfig":{"pushEndpoint":"hidden"}}`, 200},
		{"denied", "hidden", 403},
		{"invalid", "hidden", 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Error("unexpected write")
				}
				w.WriteHeader(tt.code)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			c := client{endpoint: server.URL, http: server.Client()}
			err := c.create(t.Context(), "/sub", "/sub", "", topics+"orders")
			if err == nil || strings.Contains(err.Error(), "hidden") {
				t.Fatal(err)
			}
		})
	}
}
