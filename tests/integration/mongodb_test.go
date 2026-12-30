//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestKindMongo(t *testing.T) {
	if os.Getenv("BOTHY_TEST_MONGODB") != "1" {
		t.Skip("requires a dedicated disposable MongoDB runner")
	}
	if os.Getenv("CLUSTER_NAME") != "bothy-local" || os.Getenv("RUNNER_TEMP") == "" || os.Getenv("BOTHY_HOME") == "" {
		t.Fatal("missing isolated Kind settings")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	k := kindSuite{root: root, binary: filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")}
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	first := k.mongoWorkspace(t, "first")
	second := k.mongoWorkspace(t, "second")
	if first.address == second.address || first.password == second.password || first.ns == second.ns {
		t.Fatal("workspace credentials, namespaces and host ports must be independent")
	}
	t.Run("existing", func(t *testing.T) { k.existingMongo(t, second) })
	t.Run("mixed", func(t *testing.T) { k.mixedMongo(t, second) })
	runKind(t, first.dir, k.binary, "disable", "worker")
	runKind(t, first.dir, k.binary, "up")
	if name := runKind(
		t,
		first.dir,
		"kubectl",
		"-n",
		first.ns,
		"get",
		"deployment/mongodb",
		"--ignore-not-found",
		"-o",
		"name",
	); name != "" {
		t.Fatal("unused MongoDB deployment still present")
	}
	second.checkHost(t)
	runKind(t, first.dir, k.binary, "enable", "worker")
	runKind(t, first.dir, k.binary, "up")
	first.checkHost(t)
	runKind(t, first.dir, k.binary, "restart", "mongodb")
	first.checkHost(t)
	second.checkHost(t)
	runKind(t, first.dir, k.binary, "down")
	second.checkHost(t)
	runKind(t, first.dir, k.binary, "up")
	first.checkHost(t)
	runKind(t, first.dir, k.binary, "down")

	// Only remove the disposable fixture's application Secret. The next launch
	// must leave the old claim untouched and must not issue a fresh password.
	uid := []string{"kubectl", "-n", first.ns, "get", "pvc/mongodb-data", "-o", "jsonpath={.metadata.uid}"}
	before := runKind(t, first.dir, uid...)
	runKind(t, first.dir, "kubectl", "-n", first.ns, "delete", "secret/bothy-mongodb")
	retry := exec.CommandContext(t.Context(), k.binary, "up")
	retry.Dir = first.dir
	if out, err := retry.CombinedOutput(); err == nil ||
		!strings.Contains(string(out), "MongoDB data and credentials do not match") {
		t.Fatal("launch should have failed on lost credentials", err)
	}
	if before == "" || runKind(t, first.dir, uid...) != before ||
		runKind(
			t,
			first.dir,
			"kubectl",
			"-n",
			first.ns,
			"get",
			"secret/bothy-mongodb",
			"--ignore-not-found",
			"-o",
			"name",
		) != "" {
		t.Fatal("recreated retained resources")
	}
	second.checkHost(t)
	runKind(t, second.dir, k.binary, "down")
}

type mongoWorkspace struct {
	dir, ns, order, address, password string
}

func (k kindSuite) mongoWorkspace(t *testing.T, order string) mongoWorkspace {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "orders")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "bothy.yaml")
	spec, err := os.ReadFile(filepath.Join(k.root, "examples", "mongodb", "bothy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, spec, 0600); err != nil {
		t.Fatal(err)
	}
	// Keep an unrelated service running when the worker is switched off.
	local := []byte("projects: {web: {image: nginx:stable-alpine}}\n")
	if err = os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), local, 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "up", "--runtime", "kind")
	ns := "bothy-" + workspace.ID(file, "")
	runKind(t, dir, "kubectl", "-n", ns, "rollout", "status", "deployment/worker", "--timeout=90s")
	if name := runKind(
		t,
		dir,
		"kubectl",
		"-n",
		ns,
		"get",
		"deployment/postgres",
		"--ignore-not-found",
		"-o",
		"name",
	); name != "" {
		t.Fatal("MongoDB provisioned PostgreSQL")
	}
	var ports map[string]string
	if err = json.Unmarshal([]byte(runKind(t, dir, k.binary, "ports", "--json")), &ports); err != nil {
		t.Fatal(err)
	}
	password := runKind(t, dir, "kubectl", "-n", ns, "get", "secret/bothy-mongodb", "-o", "jsonpath={.data.password}")
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(password))
	if err != nil || len(decoded) == 0 {
		t.Fatal("missing application password")
	}
	w := mongoWorkspace{dir: dir, ns: ns, order: order, address: ports["mongodb:27017"], password: string(decoded)}
	const transaction = `
const app = connect(process.env.MONGODB_URI)
if (!app.hello().isWritablePrimary) quit(1)
const session = app.getMongo().startSession()
const tx = session.getDatabase("app")
session.startTransaction()
tx.orders.insertOne({_id: "aborted"})
tx.stock.insertOne({_id: "aborted"})
session.abortTransaction()
session.startTransaction()
tx.orders.insertOne({_id: "ORDER"})
tx.stock.insertOne({_id: "ORDER"})
session.commitTransaction()
session.endSession()
for (let n = 0; n < 100; n++) {
  if (app.receipts.findOne({_id: "ORDER"})) quit(0)
  sleep(100)
}
quit(1)`
	// Connect through the application's injected URI and the in-cluster hostname.
	runKind(t, dir, "kubectl", "-n", ns, "exec", "deployment/worker", "--",
		"mongosh", "--quiet", "--norc", "--nodb", "--eval", strings.ReplaceAll(transaction, "ORDER", order))
	w.checkHost(t)
	return w
}

func (w mongoWorkspace) checkHost(t *testing.T) {
	t.Helper()
	if !strings.HasPrefix(w.address, "127.0.0.1:") {
		t.Fatal("no loopback port")
	}
	const check = `
const app = connect(process.env.MONGODB_URI)
for (const name of ["orders", "stock", "receipts"]) {
  const rows = app.getCollection(name).find().toArray()
  if (rows.length !== 1 || rows[0]._id !== "ORDER") quit(1)
}
quit(0)`
	// Use the host's network on the disposable Linux runner. The replica set
	// advertises a cluster-only hostname, so laptop clients dial the forward directly.
	cmd := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--network", "host", "-e", "MONGODB_URI",
		config.Services()[config.MongoDB].Image, "mongosh", "--quiet", "--norc", "--nodb", "--eval",
		strings.ReplaceAll(check, "ORDER", w.order))
	uri := "mongodb://bothy:" + w.password + "@" + w.address + "/app?authSource=app&replicaSet=bothy&directConnection=true"
	cmd.Env = append(os.Environ(), "MONGODB_URI="+uri)
	if err := cmd.Run(); err != nil {
		t.Fatal("host client did not see exactly its own committed order", err)
	}
}
