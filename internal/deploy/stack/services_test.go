package stack

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

func TestConfigureServices(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	allocate := func(name string, _, local int) (int, error) {
		if name == "kafka" {
			return 19092, nil
		}
		return local, nil
	}
	for _, tc := range []struct {
		name, spec string
		wants      map[string][]string
	}{
		{"managed", "[mysql,postgis,kafka,rabbitmq,mongodb]", map[string][]string{
			"mongodb": {"mongodb-data", "Recreate", "bothy-mongodb-bootstrap", "mongod", "--replSet", "--keyFile",
				"startupProbe", "isWritablePrimary", "replSetInitiate", "readWrite", "readinessProbe", "findOne"},
			"mysql":    {"mysql-data", "PersistentVolumeClaim", "Recreate", "bothy-mysql-root", "--defaults-extra-file=/etc/bothy/client.cnf", "--execute=SELECT 1"},
			"postgis":  {"postgis-data", "PersistentVolumeClaim", "bothy-postgis", "SELECT postgis_version()"},
			"kafka":    {"INTERNAL://kafka:9092,HOST://127.0.0.1:19092", "CONTROLLER://127.0.0.1:9093"},
			"rabbitmq": {"bothy-rabbitmq", "containerPort: 5672", "containerPort: 15672"},
		}},
		{"cloud", "{gcs: {ports: []}, pubsub: {}, azurite: {ports: [{port: 10001, localPort: 11001}]}}", map[string][]string{
			"gcs":     {"/bin/fake-gcs-server", "-scheme", "http://gcs:4443", "containerPort: 4443", "readinessProbe:"},
			"pubsub":  {"gcloud", "emulators", "--project=bothy-local", "--host-port=0.0.0.0:8085", "containerPort: 8085", "readinessProbe:"},
			"azurite": {"--disableProductStyleUrl", "bothy-azurite", "containerPort: 10000", "containerPort: 10001", "containerPort: 10002", "readinessProbe:"},
		}},
		{"ports", "{kafka: {ports: []}, rabbitmq: {ports: [{port: 15672, localPort: 15675}]}}", map[string][]string{
			"kafka": {"INTERNAL://kafka:9092"}, "rabbitmq": {"containerPort: 5672", "containerPort: 15672"},
		}},
		{"custom", "{mysql: {image: example/test:1, env: {MODE: test}}}", map[string][]string{"mysql": {"MODE"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(
				file,
				[]byte("projects: {web: {image: nginx}}\naddons: "+tc.spec),
				0600,
			); err != nil {
				t.Fatal(err)
			}
			c, err := config.Read(file, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.Resolve(config.Options{File: file}); err != nil {
				t.Fatal(err)
			}
			s := Stack{
				Target: cluster.Target{
					Root:      root,
					Out:       filepath.Join(dir, tc.name),
					Namespace: "bothy-test",
					Owner:     "test",
				},
			}
			if err = s.Configure(c, false, allocate); err != nil {
				t.Fatal(err)
			}
			for name, wants := range tc.wants {
				checkServiceWorkload(t, s, tc.name, name, wants)
			}
		})
	}
}

func TestWorkloadConnections(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte(`projects:
  api:
    image: app
    connect: [mysql, kafka]
    env: {MODE: local}
    container:
      env: [{name: DB_HOST, value: "$(MYSQL_HOST)"}]
  web: {image: web}
  cloud: {image: app, connect: [gcs, pubsub, azurite]}
  frontend: {image: web, connect: [lgtm]}
  worker: {image: web, connect: [lgtm], env: {OTEL_SERVICE_NAME: queue}}
jobs:
  seed: {image: seed, connect: [postgis]}
addons:
  mysql: {ports: [{port: 3306, localPort: 4306}]}
  kafka: {ports: []}
`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(config.Options{File: file}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api", "web", "seed", "frontend", "worker", "cloud"} {
		p, job := c.Jobs[name]
		if !job {
			p = c.Projects[name]
		}
		var r renderer
		docs, err := r.workload(name, p, job, false)
		if err != nil {
			t.Fatal(err)
		}
		container := docs[0]["spec"].(object)["template"].(object)["spec"].(object)["containers"].([]object)[0]
		env, _ := container["env"].([]any)
		values := map[string]any{}
		for _, item := range env {
			e := item.(object)
			key := e["name"].(string)
			if ref, ok := e["valueFrom"].(object); ok {
				secret := ref["secretKeyRef"].(object)
				values[key] = secret["name"].(string) + "/" + secret["key"].(string)
			} else {
				values[key] = e["value"]
			}
		}
		checkConnectionEnv(t, name, env, values)
	}
}

func checkServiceWorkload(t *testing.T, s Stack, scenario, name string, wants []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.Out, "addons", name, "workload.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, value := range wants {
		if !strings.Contains(text, value) {
			t.Errorf("%s missing %q", name, value)
		}
	}
	if strings.Contains(text, "MYSQL_PWD") || strings.Contains(text, "kind: Secret") {
		t.Error("unexpected credentials in workload")
	}
	if name == config.MongoDB &&
		(strings.Contains(text, "kind: PersistentVolumeClaim") || strings.Contains(text, "mongodb://")) {
		t.Fatal("MongoDB credentials and claim creation must stay out of declarative apply")
	}
	if scenario == "ports" && name == "kafka" &&
		(strings.Contains(text, "HOST://") || strings.Contains(text, "containerPort: 29092")) {
		t.Error("host listener enabled without a forward")
	}
	if scenario == "custom" &&
		(slices.Contains(s.Plan.Presets, name) || strings.Contains(text, "secretKeyRef") || strings.Contains(text, "PersistentVolumeClaim")) {
		t.Error("custom service acquired managed resources")
	}
}

func checkConnectionEnv(t *testing.T, name string, env []any, values map[string]any) {
	t.Helper()
	switch name {
	case "cloud":
		if len(env) != 4 || values["STORAGE_EMULATOR_HOST"] != "http://gcs:4443" ||
			values["PUBSUB_EMULATOR_HOST"] != "pubsub:8085" || values["PUBSUB_PROJECT_ID"] != "bothy-local" ||
			values["AZURE_STORAGE_CONNECTION_STRING"] != "bothy-azurite/AZURE_STORAGE_CONNECTION_STRING" {
			t.Fatal(env)
		}
	case "api":
		if len(env) != 8 || values["MYSQL_HOST"] != "mysql" || values["MYSQL_PORT"] != "3306" ||
			values["MYSQL_PASSWORD"] != "bothy-mysql/MYSQL_PASSWORD" ||
			values["KAFKA_BOOTSTRAP_SERVERS"] != "kafka:9092" ||
			values["MODE"] != "local" ||
			env[6].(object)["name"] != "DB_HOST" {
			t.Fatal(env)
		}
	case "seed":
		if len(env) != 5 || values["PGHOST"] != "postgis" || values["PGPASSWORD"] != "bothy-postgis/POSTGRES_PASSWORD" {
			t.Fatal(env)
		}
	case "frontend", "worker":
		service := name
		if name == "worker" {
			service = "queue"
		}
		if len(env) != 3 || values["OTEL_SERVICE_NAME"] != service ||
			values["OTEL_EXPORTER_OTLP_ENDPOINT"] != "http://lgtm:4318" ||
			values["OTEL_EXPORTER_OTLP_PROTOCOL"] != "http/protobuf" {
			t.Fatal(env)
		}
	case "web":
		if len(env) != 0 {
			t.Fatal(env)
		}
	}
}
