//go:build integration

package integration

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestMongoManifests(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []string{"mongodb", "mongodb-existing"} {
		file := filepath.Join(root, "examples", example, "bothy.yaml")
		opt := config.Options{File: file}
		cfg, err := config.Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = cfg.Resolve(opt); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		s := stack.Stack{
			Target: cluster.Target{
				Root:      root,
				Dir:       filepath.Dir(file),
				Out:       out,
				Owner:     "test",
				Namespace: "bothy-test",
				Backend:   "kind",
			},
		}
		if err = s.Configure(cfg, false, nil); err != nil {
			t.Fatal(err)
		}
		render := func(path string) string {
			return runKind(t, root, "kubectl", "kustomize", filepath.Join(out, path))
		}
		if example == "mongodb" {
			server := render("addons/mongodb")
			worker := render("apps/worker")
			if strings.Count(server, "image: mongo@sha256:") != 2 ||
				strings.Contains(server, "kind: PersistentVolumeClaim") ||
				!strings.Contains(worker, "name: bothy-mongodb") ||
				strings.Contains(worker, "bothy-mongodb-bootstrap") {
				t.Fatal("unexpected local server image, claim or worker access")
			}
			continue
		}
		plan, err := workspace.Preview(t.TempDir(), "", "", opt, cluster.Options{Context: "team-dev"})
		if err != nil || !slices.Equal(plan.SecretRefs, []string{"orders-client/uri"}) ||
			len(plan.Addons)+len(plan.Jobs)+len(plan.Blockers)+len(s.Plan.Extensions)+len(s.Plan.Databases) != 0 {
			t.Fatal("team connection triggered provisioning", err)
		}
		client := render("apps/reporter")
		if !strings.Contains(client, "secretKeyRef:") || !strings.Contains(client, "name: orders-client") ||
			!strings.Contains(
				client,
				"key: uri",
			) || strings.Contains(client, "kind: Secret") || strings.Contains(client, "mongodb://") {
			t.Fatal("expected a reference to the existing Secret")
		}
	}
}

func (k kindSuite) existingMongo(t *testing.T, team mongoWorkspace) {
	dir := t.TempDir()
	spec, err := os.ReadFile(filepath.Join(k.root, "examples", "mongodb-existing", "bothy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "bothy.yaml")
	if err = os.WriteFile(file, spec, 0600); err != nil {
		t.Fatal(err)
	}
	id := workspace.ID(file, "")
	ns := "bothy-" + id
	runKind(t, dir, "kubectl", "create", "namespace", ns)
	runKind(t, dir, "kubectl", "label", "namespace", ns, "bothy.dev/workspace="+id)
	uri := "mongodb://bothy:" + team.password + "@mongodb." + team.ns + ".svc:27017/app?authSource=app&replicaSet=bothy&directConnection=true"
	censored := []string{team.password, "mongodb://", base64.StdEncoding.EncodeToString([]byte(uri))}
	bothy := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), k.binary, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		for _, value := range censored {
			if bytes.Contains(out, []byte(value)) {
				t.Fatalf("%s revealed a team credential", args[0])
			}
		}
		if err != nil {
			t.Fatalf("reporter %s: %v", args[0], err)
		}
		return string(out)
	}
	secret := []string{"kubectl", "-n", ns, "get", "secret/orders-client", "-o", "jsonpath={.metadata.uid}"}
	setMongoSecret(t, ns, "uri", uri)
	before := runKind(t, dir, secret...)
	if report := bothy("plan", "--runtime", "kind", "--json"); !strings.Contains(report, "orders-client/uri") {
		t.Fatal("expected the Secret reference in the offline plan")
	}
	bothy("up", "--runtime", "kind")
	bothy("wait", "--timeout", "45s")
	if !strings.Contains(bothy("logs", "reporter", "--follow=false"), "Orders read permitted") {
		t.Fatal("team client did not verify read access")
	}
	if got := runKind(
		t,
		dir,
		"kubectl",
		"-n",
		ns,
		"get",
		"deployment/mongodb",
		"pvc/mongodb-data",
		"secret/bothy-mongodb",
		"secret/bothy-mongodb-bootstrap",
		"--ignore-not-found",
		"-o",
		"name",
	); got != "" {
		t.Fatal("team client provisioned managed MongoDB resources")
	}
	// Same account, no permission to read the other test database.
	denied := strings.Replace(uri, "/app?", "/restricted?", 1)
	censored = append(censored, base64.StdEncoding.EncodeToString([]byte(denied)))
	setMongoSecret(t, ns, "uri", denied)
	runKind(
		t,
		dir,
		"kubectl",
		"-n",
		ns,
		"wait",
		"pod",
		"-l",
		"app=reporter",
		"--for=jsonpath={.status.phase}=Running",
		"--timeout=40s",
	)
	for range 30 {
		if strings.Contains(bothy("logs", "reporter", "--follow=false"), "Orders read denied") {
			break
		}
		time.Sleep(time.Second)
	}
	if !strings.Contains(bothy("logs", "reporter", "--follow=false"), "Orders read denied") {
		t.Fatal("expected the reporter to reject unauthorised reads")
	}
	setMongoSecret(t, ns, "other", uri)
	runKind(
		t,
		dir,
		"kubectl",
		"-n",
		ns,
		"wait",
		"pod",
		"-l",
		"app=reporter",
		"--for=jsonpath={.status.containerStatuses[0].state.waiting.reason}=CreateContainerConfigError",
		"--timeout=40s",
	)
	bothy("status", "--json")
	bothy("down")
	if before == "" || runKind(t, dir, secret...) != before {
		t.Fatal("team Secret replaced or removed")
	}
	team.checkHost(t)
}

// Only the fixture populates its own test namespace. The URI never enters
// command arguments, files, Bothy's environment or the test log.
func setMongoSecret(t *testing.T, ns, key, uri string) {
	t.Helper()
	rv := runKind(
		t,
		".",
		"kubectl",
		"-n",
		ns,
		"get",
		"secret/orders-client",
		"--ignore-not-found",
		"-o",
		"jsonpath={.metadata.resourceVersion}",
	)
	verb := "create"
	meta := map[string]string{"name": "orders-client"}
	if rv != "" {
		verb = "replace"
		meta["resourceVersion"] = rv
	}
	data, err := json.Marshal(
		map[string]any{
			"apiVersion": "v1",
			"kind":       "Secret",
			"metadata":   meta,
			"stringData": map[string]string{key: uri},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "kubectl", "-n", ns, verb, "-f", "-")
	cmd.Stdin = bytes.NewReader(data)
	if err = cmd.Run(); err != nil {
		t.Fatal("could not set up the fixture Secret", err)
	}
	if verb == "replace" {
		runKind(t, ".", "kubectl", "-n", ns, "delete", "pod", "-l", "app=reporter", "--grace-period=1", "--wait=true")
	}
}
