//go:build integration

package integration

import (
	"strings"
	"testing"
)

func (k kindSuite) postgres(t *testing.T) {
	for _, major := range []string{"16", "19"} {
		t.Run(major, func(t *testing.T) {
			ns := "bothy-pg-" + major
			runKind(t, k.root, "kubectl", "create", "namespace", ns)
			t.Cleanup(func() { runKind(t, k.root, "kubectl", "delete", "namespace", ns, "--wait=false") })
			if major == "16" {
				const pvc = "deployments/k8s/overlays/local/postgres/resources/pvc.yaml"
				runKind(t, k.root, "kubectl", "-n", ns, "create", "-f", pvc)
				runKind(t, k.root, "kubectl", "-n", ns, "label", "pvc/postgres-data", "bothy.dev/postgres-major-")
			}
			setup := []string{"make", "postgres", "K8S_NAMESPACE=" + ns, "DEV_CONFIG=examples/smoke.yaml"}
			runKind(t, k.root, setup...)
			const insert = "CREATE TABLE proof (value text); INSERT INTO proof VALUES ('preserved')"
			runKind(
				t,
				k.root,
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
				"-c",
				insert,
			)
			runKind(
				t,
				k.root,
				"kubectl",
				"-n",
				ns,
				"delete",
				"deployment/postgres",
				"--cascade=foreground",
				"--wait=true",
			)
			runKind(t, k.root, setup...)
			const query = "SELECT current_setting('server_version_num')::int / 10000, value FROM proof"
			out := runKind(
				t,
				k.root,
				"kubectl",
				"-n",
				ns,
				"exec",
				"deployment/postgres",
				"--",
				"psql",
				"-U",
				"postgres",
				"-Atc",
				query,
			)
			if strings.TrimSpace(out) != major+"|preserved" {
				t.Fatalf("PostgreSQL %s after restart: %s", major, out)
			}
		})
	}
}
