package workspace

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

const ownershipSpec = `projects: {api: {image: nginx}}
external:
  payments: {owner: linked, context: team-dev, namespace: payments, deployment: cards}
  orders: {owner: skaffold, context: team-dev, namespace: orders, deployment: worker}
`

func TestServiceInventory(t *testing.T) {
	w, _ := launchWorkspace(t)
	if err := os.WriteFile(w.File, []byte(ownershipSpec), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	opt := config.Options{File: w.File}
	plan, err := Preview(w.Home, "", "", opt, cluster.Options{Runtime: "kind"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := w.ServiceInventory(opt)
	if err != nil || len(rows) != 3 || !slices.Equal(plan.Services, rows) {
		t.Fatal(rows, plan.Services, err)
	}
	if rows[0].Owner != config.OwnerBothy || rows[1].Owner != config.OwnerSkaffold ||
		rows[2].Owner != config.OwnerLinked || plan.External["payments"].Deployment != "cards" {
		t.Fatal(plan)
	}
	for _, action := range plan.Actions {
		if strings.Contains(action, "orders") || strings.Contains(action, "payments") {
			t.Fatalf("planned a team action: %s", action)
		}
	}
	if choices, err := w.ServiceSelections(opt); err != nil || len(choices) != 1 || choices[0].Name != "api" {
		t.Fatal(choices, err)
	}
	if err = w.SetServices([]string{"api", "payments"}, "enable"); err == nil {
		t.Fatal("switched a linked service")
	}
	if saved, err := w.ServiceOverrides(); err != nil || len(saved) != 0 {
		t.Fatal(saved, err)
	}
	if err = w.SaveSources([]string{"orders"}, "local"); err == nil {
		t.Fatal("changed an external source")
	}
}

func TestExternalActions(t *testing.T) {
	w, _ := launchWorkspace(t)
	if err := os.WriteFile(w.File, []byte(ownershipSpec), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Runtime: "kind"}); err != nil {
		t.Fatal(err)
	}
	r := launchRunner{}
	r.install(t, w)
	if err := w.Launch("up", config.Options{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.State.Selected, []string{"api"}) || len(w.State.External) != 2 {
		t.Fatal(w.State)
	}
	w.Commands = &mocks.MockRunner{}
	changes := w.watchFiles(config.Options{File: w.File})
	if err := os.WriteFile(w.File, []byte("projects: {payments: {image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := changes.prepare(w); err == nil || !strings.Contains(err.Error(), "bothy down") || changes.next != nil {
		t.Fatalf("watch accepted a change of owner: %v", err)
	}
	for _, action := range []string{"shell", "restart"} {
		for _, name := range []string{"orders", "payments"} {
			if err := w.Operate(action, []string{name}); err == nil || !strings.Contains(err.Error(), "owned by") {
				t.Fatalf("%s %s: %v", action, name, err)
			}
		}
	}
}

func TestRejectOwnershipOverlap(t *testing.T) {
	w, _ := launchWorkspace(t)
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []string{
		strings.Replace(ownershipSpec, "namespace: payments", "namespace: "+w.Namespace, 1),
		"projects: {api: {image: nginx, connect: [postgres]}}\nexternal:\n" +
			"  postgres: {owner: linked, context: team, namespace: dev, deployment: db}",
	} {
		if err := os.WriteFile(w.File, []byte(spec), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.resolve(config.Options{File: w.File}); err == nil {
			t.Fatal("accepted conflicting external workload")
		}
	}
}
