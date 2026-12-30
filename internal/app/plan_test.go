package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cloud/function"
	"github.com/craigh33/bothy/internal/cloud/queue"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestProject(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, "app.yaml")
	if err := os.WriteFile(
		file,
		[]byte("name: shop\nprofiles: {web: [api]}\nprojects: {api: {image: nginx}}\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	w, err := Project(home, file, "preview")
	if err != nil || w.State.String() != "shop@preview" {
		t.Fatal(w.State, err)
	}
	if _, err = Project(home, file, "abcdef123456"); err == nil {
		t.Fatal("accepted a workspace ID as an environment")
	}
	for _, tc := range []struct {
		id    string
		input map[string]string
		want  []string
	}{
		{servicesField, map[string]string{profileField: "web"}, []string{"--profile=web"}},
		{discover, map[string]string{servicesField: "api", "clone": yes}, []string{"--clone", "api"}},
		{Source, map[string]string{Mode: Default, servicesField: "api, web"}, []string{Default, "api", "web"}},
		{doctor, map[string]string{runtimeField: "kind", Published: yes}, []string{"--runtime=kind", "--published"}},
	} {
		p, err := Prepare(w, tc.id, tc.input)
		want := append([]string{tc.id, "-f", w.File, "-e", "preview"}, tc.want...)
		if err != nil || !slices.Equal(p.args, want) {
			t.Errorf("%s: %v, want %v, err %v", tc.id, p.args, want, err)
		}
	}
	if _, err = Prepare(w, Restore, nil); err == nil {
		t.Fatal("offered restore before first launch")
	}
}

func TestPrepare(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "dev")
	for _, tc := range []struct {
		id      string
		input   map[string]string
		want    string
		confirm bool
	}{
		{Seed, map[string]string{inputField: "test data/seed.sql"}, "db -w ID seed postgres --service=postgres --input=test data/seed.sql", true},
		{Restore, map[string]string{Service: "postgis", nameField: "week-one", "from": "shop@prod"}, "db -w ID restore app --replace --service=postgis --name=week-one --from=shop@prod", true},
		{SnapshotDB, map[string]string{"database": "shop", outputField: "fixtures/shop.pgc"}, "db -w ID snapshot shop --service=postgres --output=fixtures/shop.pgc", true},
		{Snapshots, nil, "db -w ID snapshots postgres --service=postgres", false},
		{Connect, map[string]string{Service: "mysql"}, "db -w ID connect app --service=mysql", false},
		{repair, nil, "ports -w ID --repair", true},
		{reset, nil, "services -w ID --reset", true},
		{Restart, map[string]string{Service: "api"}, "restart -w ID api", true},
		{logs, map[string]string{Service: "api", "previous": yes, "tail": "15"}, "logs -w ID api --tail=15 --follow=false --previous", false},
		{"events", map[string]string{"warnings": yes}, "events -w ID --warnings", false},
		{"status", nil, "status -w ID --pods", false},
	} {
		p, err := Prepare(w, tc.id, tc.input)
		want := strings.Replace(tc.want, "ID", w.Owner, 1)
		if err != nil || strings.Join(p.args, " ") != want || (p.Confirmation() != "") != tc.confirm {
			t.Errorf("%s: got %v, want %s, confirmation %q, error %v", tc.id, p.args, want, p.Confirmation(), err)
		}
	}
}

func TestPrepareExternal(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "test")
	const spec = `projects: {api: {image: nginx}}
external:
  payments: {owner: linked, context: team, namespace: dev, deployment: payments}
  worker: {owner: skaffold, context: team, namespace: dev, deployment: worker}
  postgres: {owner: linked, context: team, namespace: dev, deployment: db}
`
	if err := os.WriteFile(w.File, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	selection, err := OpenSelection(w)
	if err != nil || len(selection.Rows) != 1 || selection.Rows[0].Name != "api" {
		t.Fatal(selection, err)
	}
	for _, tc := range []struct{ id, key, name string }{
		{Dev, servicesField, "worker"},
		{Restart, Service, "payments"},
		{Shell, Service, "worker"},
		{Follow, Service, "payments"},
		{Connect, Service, "postgres"},
	} {
		if _, err := Prepare(w, tc.id, map[string]string{tc.key: tc.name}); err == nil ||
			!strings.Contains(err.Error(), "owned by") {
			t.Errorf("%s failed to enforce ownership: %v", tc.id, err)
		}
	}
}

func TestPrepareLaunch(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "test")
	p, err := Prepare(
		w,
		Dev,
		map[string]string{
			profileField:   "site",
			servicesField:  "api, web",
			"watch-config": yes,
			"context":      "my cluster",
			"registry":     "localhost:5000/dev",
		},
	)
	if err != nil || p.change == nil || p.change.Action != workspace.Develop || p.change.Namespace != w.Namespace {
		t.Fatal(p, err)
	}
	opts := p.change.Launch
	if opts.Profile != "site" || !slices.Equal(opts.Services, []string{"api", "web"}) ||
		opts.Target.Context != "my cluster" ||
		opts.Target.Registry != "localhost:5000/dev" ||
		!opts.WatchConfig {
		t.Fatal(opts)
	}
}

func TestPrepareInvalid(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "test")
	for _, tc := range []struct {
		id    string
		input map[string]string
	}{
		{"_workspace", nil}, {Seed, nil}, {Restore, nil}, {Restore, map[string]string{nameField: "a", inputField: "b"}},
		{Source, map[string]string{servicesField: "--environment=bogus"}},
		{Source, map[string]string{servicesField: "api", Mode: "other"}},
		{Dev, map[string]string{servicesField: "api", Published: yes}},
		{Restore, map[string]string{nameField: "a", Service: "mysql"}},
		{Shell, map[string]string{Service: "--help"}},
		{Proxy, map[string]string{portField: "65536"}},
		{Snapshots, map[string]string{"database": "../test"}},
	} {
		if _, err := Prepare(w, tc.id, tc.input); err == nil {
			t.Errorf("accepted %s %v", tc.id, tc.input)
		}
	}
}

func TestPrepareInvoke(t *testing.T) {
	w, err := Project(t.TempDir(), "../../examples/function", "")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{Service: "receipts", inputField: "events/order.json"}
	if _, err = Prepare(w, Invoke, values); err == nil {
		t.Fatal("offered a stopped function")
	}
	w.State.Namespace = w.Namespace
	w.State.Phase = phaseRunning
	w.State.Compose = &compose.Instance{
		Functions: map[string]function.Target{"receipts": {Protocol: "http", Port: 8080}},
	}
	p, err := Prepare(w, Invoke, values)
	if err != nil || p.Confirmation() == "" ||
		!slices.Equal(p.args, []string{"invoke", "-w", w.Owner, "--", "receipts", "events/order.json"}) {
		t.Fatal(err, p.args)
	}
	if _, err = (Client{Home: w.Home}).Run(
		t.Context(),
		p,
		RunOptions{},
	); err == nil ||
		err.Error() != "confirmation required" {
		t.Fatal(err)
	}
	values[Service] = "echo"
	if _, err = Prepare(w, Invoke, values); err == nil {
		t.Fatal("accepted inactive function")
	}
	values[Service] = "receipts"
	values[inputField] = "../secret"
	if _, err = Prepare(w, Invoke, values); err == nil {
		t.Fatal("accepted an external file")
	}
}

func TestPrepareQueues(t *testing.T) {
	w, err := Project(t.TempDir(), "../../examples/function/.bothy/queues.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	w.State.Namespace = w.Namespace
	w.State.Phase = phaseRunning
	w.State.Compose = &compose.Instance{Functions: map[string]function.Target{
		"echo":     {Protocol: "lambda", Port: 8080, Trigger: &queue.Trigger{Provider: queue.SQS, Queue: "orders"}},
		"receipts": {Protocol: "http", Port: 8080},
	}}
	for _, tc := range []struct {
		action string
		args   []string
	}{
		{Publish, []string{"--", "echo", "events/order.json"}},
		{Listen, []string{"--once", "--", "echo"}},
	} {
		values := map[string]string{Service: "echo", inputField: "events/order.json"}
		p, err := Prepare(w, tc.action, values)
		if err != nil || p.Confirmation() == "" ||
			!slices.Equal(p.args, append([]string{tc.action, "-w", w.Owner}, tc.args...)) {
			t.Error(err, p.args)
		}
		values[Service] = "receipts"
		if _, err = Prepare(w, tc.action, values); err == nil {
			t.Error("accepted a function without a trigger")
		}
		w.State.CleanupPending = true
		if _, err = Prepare(w, tc.action, nil); err == nil {
			t.Error("allowed consumption during cleanup")
		}
		w.State.CleanupPending = false
	}
}
