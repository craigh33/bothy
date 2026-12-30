//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestMeasure(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("requires kubectl")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/nodes/node-1/proxy/stats/summary" ||
			r.URL.Query().Get("only_cpu_and_memory") != "true" {
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, `{"pods":[
            {"podRef":{"uid":"a","namespace":"test"},"cpu":{"usageNanoCores":2500000},"memory":{"workingSetBytes":20}},
            {"podRef":{"uid":"b","namespace":"test"},"cpu":{"usageNanoCores":0},"memory":{"workingSetBytes":10}},
            {"podRef":{"uid":"a","namespace":"other"},"cpu":{"usageNanoCores":8000000},"memory":{"workingSetBytes":90}},
            {"podRef":{"uid":"c","namespace":"test"},"cpu":{},"memory":{"workingSetBytes":10}}
        ]}`)
	}))
	defer server.Close()
	var w workspace.Workspace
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
	rows := []status.Service{
		{Pods: []status.Pod{{UID: "a", Node: "node-1"}, {UID: "b", Node: "node-1"}}},
		{Pods: []status.Pod{{UID: "a", Node: "node-1"}, {UID: "c", Node: "node-1"}}, Usage: &status.Usage{}},
		{Pods: []status.Pod{{UID: "gone", Node: "node-1"}}},
		{},
	}
	if err := status.Measure(context.Background(), &w, rows); err != nil {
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
