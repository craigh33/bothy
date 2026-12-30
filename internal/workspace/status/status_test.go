package status

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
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
	var w workspace.Workspace
	w.Owner = "abc"
	w.State = workspace.State{
		Phase: "running", Namespace: "bothy-abc", ApprovalID: "approved",
		Projects: []string{"api", "web"},
		Builds:   []string{"api"},
		Ports:    map[string]workspace.Binding{"web:80": {Local: 8080}},
	}
	rows := serviceStatus(t.Context(), &w, items)
	if len(rows) != 3 || rows[0].Name != "api" || rows[0].Source != "local" || rows[0].Restarts != 5 ||
		rows[0].Status != "CrashLoopBackOff" {
		t.Fatal(rows)
	}
	if !rows[0].AgentLaunch || !slices.Contains(rows[0].Actions, workspace.Watch) {
		t.Fatal("manual client missing available actions", rows)
	}
	w.Approval = func() error { return nil }
	agent := serviceStatus(t.Context(), &w, items)
	if !slices.Equal(agent[0].Actions, []string{workspace.Stop}) {
		t.Fatal("agent offered a manual workspace action", agent)
	}
	if rows[1].Name != "mysql" || rows[1].Source != "add-on" || rows[1].Status != "Unschedulable" {
		t.Fatal(rows)
	}
	if rows[2].Name != "web" || rows[2].Source != "published" || rows[2].Status != "PortOffline" ||
		rows[2].Ports[0] != "8080" {
		t.Fatal(rows)
	}
}

func TestCollectUsage(t *testing.T) {
	data := []byte(`{"pods":[
		{"podRef":{"uid":"ok","namespace":"shop"},"cpu":{"usageNanoCores":2500000},"memory":{"workingSetBytes":42}},
		{"podRef":{"uid":"missing","namespace":"shop"},"cpu":{"usageNanoCores":1}},
		{"podRef":{"uid":"skip","namespace":"other"},"cpu":{"usageNanoCores":1},"memory":{"workingSetBytes":1}}
	]}`)
	byUID := map[string]Usage{}
	if err := collectUsage(data, "shop", byUID); err != nil {
		t.Fatal(err)
	}
	if len(byUID) != 1 || byUID["ok"] != (Usage{CPU: 2.5, Memory: 42}) {
		t.Fatal(byUID)
	}
}

func TestObserveApproval(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	revoked := errors.New("approval revoked")
	w := workspace.Workspace{Approval: func() error { return revoked }}
	if _, err := Observe(t.Context(), &w, "get", "deployments"); !errors.Is(err, revoked) {
		t.Fatal("cluster query ignored revocation", err)
	}
}
