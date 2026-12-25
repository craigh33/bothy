//go:build integration

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (k kindSuite) postgres(t *testing.T) {
	for _, tc := range []struct{ name, major string }{
		{"legacy", "16"}, {"new", "19"}, {"override", "16"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ns := "bothy-pg-" + tc.name
			runKind(t, k.root, "kubectl", "create", "namespace", ns)
			t.Cleanup(func() { runKind(t, k.root, "kubectl", "delete", "namespace", ns, "--wait=false") })
			if tc.name == "legacy" {
				const pvc = "deployments/k8s/overlays/local/postgres/resources/pvc.yaml"
				runKind(t, k.root, "kubectl", "-n", ns, "create", "-f", pvc)
				runKind(t, k.root, "kubectl", "-n", ns, "label", "pvc/postgres-data", "bothy.dev/postgres-major-")
			}
			setup := []string{"make", "postgres", "K8S_NAMESPACE=" + ns, "DEV_CONFIG=examples/smoke.yaml"}
			if tc.name == "override" {
				file := filepath.Join(t.TempDir(), "postgres.yaml")
				const config = `projects:
  web: {deploy: true, image: nginx:stable-alpine}
addons:
  postgres:
    images: [{name: postgres, newName: postgis/postgis, newTag: "16-3.5"}]
`
				if err := os.WriteFile(file, []byte(config), 0600); err != nil {
					t.Fatal(err)
				}
				runKind(t, k.root, "make", "postgres", "K8S_NAMESPACE="+ns, "DEV_CONFIG="+file)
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
				if label != tc.major {
					t.Fatalf("claim labelled %q", label)
				}
				// Reproduce a claim created by a version that always labelled it 19.
				runKind(
					t,
					k.root,
					"kubectl",
					"-n",
					ns,
					"label",
					"pvc/postgres-data",
					"bothy.dev/postgres-major=19",
					"--overwrite",
				)
			} else {
				runKind(t, k.root, setup...)
			}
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
			if strings.TrimSpace(out) != tc.major+"|preserved" {
				t.Fatalf("PostgreSQL %s after restart: %s", tc.major, out)
			}
		})
	}
}
