package stack

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestConfigureServices(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	for _, tc := range []struct {
		name, spec string
		wants      map[string][]string
	}{
		{"managed", "[mysql,postgis,kafka,rabbitmq]", map[string][]string{
			"mysql":    {"mysql-data", "PersistentVolumeClaim", "Recreate", "bothy-mysql-root", "--defaults-extra-file=/etc/bothy/client.cnf", "--execute=SELECT 1"},
			"postgis":  {"postgis-data", "PersistentVolumeClaim", "bothy-postgis", "SELECT postgis_version()"},
			"kafka":    {"INTERNAL://kafka:9092,HOST://127.0.0.1:19092", "CONTROLLER://127.0.0.1:9093"},
			"rabbitmq": {"bothy-rabbitmq", "containerPort: 5672", "containerPort: 15672"},
		}},
		{"ports", "{kafka: {ports: []}, rabbitmq: {ports: [{port: 15672, localPort: 15675}]}}", map[string][]string{
			"kafka": {"INTERNAL://kafka:9092"}, "rabbitmq": {"containerPort: 5672", "containerPort: 15672"},
		}},
		{"custom", "{mysql: {image: example/test:1, env: {MODE: test}}}", map[string][]string{"mysql": {"MODE"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte("projects: {web: {image: nginx}}\naddons: "+tc.spec), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := Read(file, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.Resolve(Options{File: file}); err != nil {
				t.Fatal(err)
			}
			s := Stack{Root: root, Out: filepath.Join(dir, tc.name), Namespace: "bothy-test", Owner: "test"}
			if err = s.Configure(c, false, func(name string, port, local int) (int, error) {
				if name == "kafka" {
					return 19092, nil
				}
				return local, nil
			}); err != nil {
				t.Fatal(err)
			}
			for name, wants := range tc.wants {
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
				if tc.name == "ports" && name == "kafka" && (strings.Contains(text, "HOST://") || strings.Contains(text, "containerPort: 29092")) {
					t.Error("host listener enabled without a forward")
				}
				if tc.name == "custom" && (slices.Contains(s.Plan.Presets, name) || strings.Contains(text, "secretKeyRef") || strings.Contains(text, "PersistentVolumeClaim")) {
					t.Error("custom service acquired managed resources")
				}
			}
		})
	}
}
