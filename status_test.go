package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestServiceStatus(t *testing.T) {
	var items []resource
	if err := json.Unmarshal([]byte(`[
        {"kind":"Deployment","metadata":{"name":"ignored","labels":{"bothy.dev/workspace":"another"}}},
        {"kind":"Deployment","metadata":{"name":"web","labels":{"bothy.dev/workspace":"abc"}},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"web"}}},"status":{"readyReplicas":1}},
        {"kind":"Deployment","metadata":{"name":"api","labels":{"bothy.dev/workspace":"abc"}},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"api","role":"main"}}}},
        {"kind":"Pod","metadata":{"labels":{"app":"api","role":"worker"}},"status":{"containerStatuses":[{"restartCount":50}]}},
        {"kind":"Pod","metadata":{"labels":{"app":"api","role":"main"}},"status":{"initContainerStatuses":[{"restartCount":2}],"containerStatuses":[{"restartCount":3,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}},
        {"kind":"Pod","metadata":{"labels":{"app":"api","role":"main"},"deletionTimestamp":"now"},"status":{"containerStatuses":[{"restartCount":99}]}},
        {"kind":"Deployment","metadata":{"name":"mysql","labels":{"bothy.dev/workspace":"abc"}},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"mysql"}}}},
        {"kind":"Pod","metadata":{"labels":{"app":"mysql"}},"status":{"conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable"}]}}
    ]`), &items); err != nil {
		t.Fatal(err)
	}
	var w workspace
	w.Owner = "abc"
	w.state = state{Phase: "running", Projects: []string{"api", "web"}, Builds: []string{"api"}, Ports: map[string]binding{"web:80": {Local: 8080}}}
	rows := w.serviceStatus(items)
	if len(rows) != 3 || rows[0].Name != "api" || rows[0].Source != "local" || rows[0].Restarts != 5 || rows[0].Status != "CrashLoopBackOff" {
		t.Fatal(rows)
	}
	if rows[1].Name != "mysql" || rows[1].Source != "add-on" || rows[1].Status != "Unschedulable" {
		t.Fatal(rows)
	}
	if rows[2].Name != "web" || rows[2].Source != "published" || rows[2].Status != "PortOffline" || rows[2].Ports[0] != "8080" {
		t.Fatal(rows)
	}
}

func TestMeasure(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("requires kubectl")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/nodes/node-1/proxy/stats/summary" || r.URL.Query().Get("only_cpu_and_memory") != "true" {
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"pods":[
            {"podRef":{"uid":"a","namespace":"test"},"cpu":{"usageNanoCores":2500000},"memory":{"workingSetBytes":20}},
            {"podRef":{"uid":"b","namespace":"test"},"cpu":{"usageNanoCores":0},"memory":{"workingSetBytes":10}},
            {"podRef":{"uid":"a","namespace":"other"},"cpu":{"usageNanoCores":8000000},"memory":{"workingSetBytes":90}},
            {"podRef":{"uid":"c","namespace":"test"},"cpu":{},"memory":{"workingSetBytes":10}}
        ]}`)
	}))
	defer server.Close()
	var w workspace
	w.Dir, w.Cluster, w.Backend, w.Context, w.Namespace = t.TempDir(), "test", "kind", "kind-test", "test"
	conf := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters: [{name: test, cluster: {server: %s}}]
contexts: [{name: kind-test, context: {cluster: test, user: local}}]
users: [{name: local, user: {}}]
`, server.URL)
	if err := os.WriteFile(filepath.Join(w.Dir, "kind-test.kubeconfig"), []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	rows := []serviceStatus{
		{pods: []pod{{UID: "a", Node: "node-1"}, {UID: "b", Node: "node-1"}}},
		{pods: []pod{{UID: "a", Node: "node-1"}, {UID: "c", Node: "node-1"}}, Usage: &resourceUsage{}},
		{pods: []pod{{UID: "gone", Node: "node-1"}}},
		{},
	}
	if err := w.measure(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	if u := rows[0].Usage; u == nil || u.CPU != 2.5 || u.Memory != 30 {
		t.Fatal(u)
	}
	for _, row := range rows[1:] {
		if row.Usage != nil {
			t.Fatalf("partial sample %+v", row.Usage)
		}
	}
}
