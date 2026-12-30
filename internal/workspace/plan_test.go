package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

func TestPreview(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	const spec = `name: shop
profiles: {checkout: [api, worker]}
projects:
  api: {image: example/api, context: ., port: 8080, connect: [postgres], env: {TOKEN: hidden}}
  worker: {image: example/worker}
  admin: {image: example/admin}
jobs:
  migrate: {image: demo, when: [api]}
  report: {image: demo, when: [worker]}
`
	file := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	const override = "projects: {api: {custom: {buildCommand: hidden}, connect: [mysql]}}"
	if err := os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), []byte(override), 0600); err != nil {
		t.Fatal(err)
	}
	w := Workspace{File: file, Home: t.TempDir()}
	if _, err := w.Open("preview", "", false); err != nil {
		t.Fatal(err)
	}
	w.State.Name, w.State.Namespace = "shop", w.Namespace
	w.State.Cluster, w.State.Runtime, w.State.ClusterID = "team-dev", cluster.Existing, "hidden"
	w.State.Kubeconfig = filepath.Join(dir, "hidden")
	w.State.Phase = phaseRunning
	w.State.Sources = map[string]string{"api": "local"}
	w.State.Releases = map[string]helm.Release{"admin": {Name: "dashboard"}}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	if err := w.SetServices([]string{"worker"}, "disable"); err != nil {
		t.Fatal(err)
	}
	opt := config.Options{File: file, Profile: "checkout"}
	target := cluster.Options{Registry: "registry.example.com/preview"}
	plan, err := Preview(w.Home, "preview", w.Namespace, opt, target)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.SavedTarget || plan.Cluster != "team-dev" || plan.ID != w.Owner || plan.SchemaVersion != 1 {
		t.Fatal(plan)
	}
	want, err := w.ServiceSelections(opt)
	if err != nil || !slices.Equal(plan.Services, want) {
		t.Fatalf("services = %v, want %v, error = %v", plan.Services, want, err)
	}
	if !slices.Equal(plan.Jobs, []string{"migrate"}) || !slices.Equal(plan.Addons, []string{"mysql"}) {
		t.Fatal(plan)
	}
	for _, permission := range []string{"execute custom build commands", "push registry images", "remove chart-managed resources and data"} {
		if !slices.Contains(plan.Permissions, permission) {
			t.Errorf("missing %s in %v", permission, plan.Permissions)
		}
	}
	if len(plan.Blockers) > 0 || !slices.Contains(plan.MissingTools, "helm") {
		t.Fatal(plan)
	}
	data, err := json.Marshal(plan)
	if err != nil || strings.Contains(string(data), "hidden") {
		t.Fatalf("failed to produce a redacted plan: %v", err)
	}
}

func TestPreviewRetainedData(t *testing.T) {
	opt := config.Options{File: filepath.Join(t.TempDir(), "bothy.yaml")}
	target := cluster.Options{Runtime: "kind"}
	w := Workspace{File: opt.File, Home: t.TempDir()}
	if _, err := w.Open("preview", "", false); err != nil {
		t.Fatal(err)
	}
	w.State.CheckoutID = "old"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	if _, err := Preview(
		w.Home,
		"preview",
		w.Namespace,
		opt,
		target,
	); err == nil ||
		!strings.Contains(err.Error(), "retained data") {
		t.Fatal("preview failed to detect retained data from a different checkout", err)
	}
}

func TestPreviewFresh(t *testing.T) {
	opt := config.Options{File: filepath.Join(t.TempDir(), "bothy.yaml")}
	home := filepath.Join(t.TempDir(), "absent")
	t.Setenv("PATH", t.TempDir())
	const spec = "projects: {api: {context: .}}"
	if err := os.WriteFile(opt.File, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err := Preview(home, "", "", opt, cluster.Options{Runtime: "kind"})
	if err != nil || plan.Cluster != "bothy-local" || plan.SavedTarget || len(plan.Unknowns) == 0 {
		t.Fatal(plan, err)
	}
	if !slices.Equal(plan.MissingTools, []string{"docker", "kind", "kubectl", "kustomize", "skaffold"}) {
		t.Fatal(plan.MissingTools)
	}
	plan, err = Preview(home, "", "", opt, cluster.Options{Context: "team-dev"})
	if err != nil || len(plan.Blockers) != 1 || !strings.Contains(plan.Blockers[0], "--registry") {
		t.Fatal(plan, err)
	}
	opt.Published = true
	plan, err = Preview(home, "", "", opt, cluster.Options{Context: "team-dev"})
	if err != nil || len(plan.Blockers) != 1 || !strings.Contains(plan.Blockers[0], "published image") {
		t.Fatal(plan, err)
	}
	if _, err = os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("offline inspection created state")
	}
	if err = os.WriteFile(opt.File, []byte("projects: {api: {port: HIDDEN}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Preview(home, "", "", opt, cluster.Options{}); err == nil || strings.Contains(err.Error(), "HIDDEN") {
		t.Fatalf("invalid project should fail without exposing values: %v", err)
	}
}

func TestPreviewSecretRefs(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	const spec = `connections:
  orders-db: {secret: orders-client, keys: {MONGODB_URI: uri}}
  reports-db: {secret: reports-client, keys: {DATABASE_URL: db}}
projects:
  api: {image: api, connect: [orders-db]}
  reports: {image: reports, deploy: false, connect: [reports-db]}
jobs:
  migrate: {image: migrate, connect: [orders-db], when: [api]}
`
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Preview(dir, "", "", config.Options{File: file}, cluster.Options{Runtime: "kind"})
	if err != nil || !slices.Equal(got.SecretRefs, []string{"orders-client/uri"}) || len(got.Addons) != 0 {
		t.Fatal(got, err)
	}
}

func TestPreviewCloudResources(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const spec = `name: orders
projects: {api: {image: example/api}}
addons:
  gcs: {resources: {buckets: [orders]}}
  pubsub: {resources: {topics: [orders], subscriptions: {worker: orders}}}
  azurite: {ports: [], resources: {queues: [receipts]}}
`
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err := Preview(t.TempDir(), "", "", config.Options{File: file}, cluster.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Resources) != 3 || plan.Resources[config.PubSub].Subscriptions["worker"] != "orders" ||
		!slices.Equal(plan.Resources[config.GCS].Buckets, []string{"orders"}) ||
		!slices.Equal(plan.Resources[config.Azurite].Queues, []string{"receipts"}) {
		t.Fatal(plan.Resources)
	}
}
