//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func (k kindSuite) postgres(t *testing.T) {
	for _, tc := range []struct{ name, major string }{
		{"legacy", "16"}, {"new", "19"}, {"override", "16"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.postgresRestart(t, tc.name, tc.major)
		})
	}
}

func (k kindSuite) postgresRestart(t *testing.T, scenario, major string) {
	t.Helper()
	ns := "bothy-pg-" + scenario
	runKind(t, k.root, "kubectl", "create", "namespace", ns)
	t.Cleanup(func() { runKind(t, k.root, "kubectl", "delete", "namespace", ns, "--wait=false") })
	if scenario == "legacy" {
		const pvc = "deployments/k8s/overlays/local/postgres/resources/pvc.yaml"
		runKind(t, k.root, "kubectl", "-n", ns, "create", "-f", pvc)
		runKind(t, k.root, "kubectl", "-n", ns, "label", "pvc/postgres-data", "bothy.dev/postgres-major-")
	}
	file := "examples/checkout/smoke.yaml"
	if scenario == "override" {
		file = filepath.Join(t.TempDir(), "postgres.yaml")
		const config = `projects:
  web: {deploy: true, image: nginx:stable-alpine}
addons:
  postgres:
    images: [{name: postgres, newName: postgis/postgis, newTag: "16-3.5"}]
`
		if err := os.WriteFile(file, []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
	}
	setup := []string{"make", "postgres", "K8S_NAMESPACE=" + ns, "DEV_CONFIG=" + file}
	runKind(t, k.root, setup...)
	if scenario == "override" {
		label := runKind(
			t,
			k.root,
			"kubectl",
			"-n",
			ns,
			"get",
			"pvc/postgres-data",
			"-o",
			`jsonpath={.metadata.labels.bothy\.dev/postgres-major}`,
		)
		if label != major {
			t.Fatalf("claim labelled %q", label)
		}
	}
	psql := []string{
		"kubectl",
		"-n",
		ns,
		"exec",
		"deployment/postgres",
		"--",
		"psql",
		"-U",
		"postgres",
		"-v",
		"ON_ERROR_STOP=1",
	}
	const insert = "CREATE TABLE proof (value text); INSERT INTO proof VALUES ('preserved')"
	runKind(t, k.root, append(psql, "-c", insert)...)
	const query = "SELECT current_setting('server_version_num')::int / 10000, value FROM proof"
	for attempt := range 2 {
		runKind(t, k.root, "kubectl", "-n", ns, "delete", "deployment/postgres", "--cascade=foreground", "--wait=true")
		if scenario == "override" && attempt == 0 {
			k.checkRemovedOverride(t, ns)
		}
		runKind(t, k.root, setup...)
		out := runKind(t, k.root, append(psql, "-Atc", query)...)
		if strings.TrimSpace(out) != major+"|preserved" {
			t.Fatalf("PostgreSQL %s after restart %d: %s", major, attempt+1, out)
		}
	}
	pods := runKind(t, k.root, "kubectl", "-n", ns, "get", "pods", "-o", "name")
	if strings.Contains(pods, "pod/bothy-pg-") {
		t.Fatalf("version probe left behind: %s", pods)
	}
}

func (k kindSuite) checkRemovedOverride(t *testing.T, ns string) {
	t.Helper()
	for _, stale := range []bool{false, true} {
		if stale {
			// Earlier releases always labelled new claims 19.
			runKind(
				t,
				k.root,
				"kubectl",
				"-n",
				ns,
				"label",
				"pvc/postgres-data",
				"bothy.dev/postgres-custom-",
				"bothy.dev/postgres-major=19",
				"--overwrite",
			)
		}
		cmd := exec.Command("make", "postgres", "K8S_NAMESPACE="+ns, "DEV_CONFIG=examples/checkout/smoke.yaml")
		cmd.Dir = k.root
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "restore the original PostgreSQL image override") {
			t.Fatalf("removed override (stale label %t): %v, %s", stale, err, out)
		}
		if out := runKind(
			t,
			k.root,
			"kubectl",
			"-n",
			ns,
			"get",
			"deployment/postgres",
			"--ignore-not-found",
			"-o",
			"name",
		); strings.TrimSpace(
			out,
		) != "" {
			t.Fatalf("deployed an incompatible server: %s", out)
		}
	}
}
