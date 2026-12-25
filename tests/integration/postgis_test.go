//go:build integration

package integration

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func (k kindSuite) postgis(t *testing.T) {
	const image = "bothy-postgis:ci"
	runKind(t, k.root, "docker", "build", "-t", image, "deployments/k8s/overlays/local/postgres")
	id := strings.TrimSpace(runKind(t, k.root, "docker", "run", "-d", "--network", "none",
		"-e", "POSTGRES_HOST_AUTH_METHOD=trust", image))
	t.Cleanup(func() { runKind(t, k.root, "docker", "rm", "-f", "-v", id) })
	const query = "SELECT current_setting('server_version_num')::int / 10000, postgis_lib_version()"
	var out []byte
	var err error
	for range 60 {
		out, err = exec.Command("docker", "exec", id, "psql", "-h", "127.0.0.1", "-U", "postgres", "-Atc", query).
			CombinedOutput()
		if err == nil {
			if !strings.HasPrefix(strings.TrimSpace(string(out)), "17|3.5.") {
				t.Fatalf("unexpected versions %s", out)
			}
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("PostGIS failed to start: %v (%s)", err, out)
}
