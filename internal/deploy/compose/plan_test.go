package compose

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cloud/function"
	"github.com/craigh33/bothy/internal/cloud/queue"
)

func TestPreview(t *testing.T) {
	s := Spec{Files: []string{"compose.yaml", "compose.dev.yaml"}}
	dir := "../../../examples/compose"
	p, err := s.Preview(dir, "first", "")
	if err != nil || len(p.Services) != 3 || len(p.Findings) != 0 || !p.Services[0].Enabled || p.Services[1].Enabled {
		t.Fatal(p, err)
	}
	s.Profiles = []string{"tools"}
	if p, err = s.Preview(dir, "second", ""); err != nil || !p.Services[1].Enabled || p.Project != "bothy-second" {
		t.Fatal(p, err)
	}
	if _, err = s.Preview(dir, "second", "absent"); err == nil {
		t.Fatal("unknown profile")
	}
}

func TestPreviewRisks(t *testing.T) {
	dir := t.TempDir()
	const data = `services:
  api:
    image: PRIVATE
    container_name: PRIVATE
    environment: {TOKEN: PRIVATE}
    env_file: missing.env
    privileged: true
    ports: ["127.0.0.1:3000:3000"]
    volumes: [./PRIVATE:/data]
  worker:
    build: .
    profiles: [tools]
    volumes: [{type: bind, source: /PRIVATE, target: /tmp}]
    ports: [{target: 80, published: "8080"}]
volumes:
  data: {name: PRIVATE}
networks:
  default: {external: true}
`
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := (Spec{Files: []string{"compose.yaml"}}).Preview(dir, "first", "tools")
	if err != nil || len(p.Findings) != 8 || !p.Services[1].Build {
		t.Fatal(p, err)
	}
	output, err := json.Marshal(p)
	if err != nil || strings.Contains(string(output), "PRIVATE") {
		t.Fatal("leaked service values")
	}
}

func TestPreviewErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if err := os.Symlink(filepath.Join(t.TempDir(), "secret"), filepath.Join(dir, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"../compose.yaml", "outside", "/tmp/compose.yaml", "$HOME/compose.yaml"} {
		if _, err := (Spec{Files: []string{file}}).Preview(dir, "first", ""); err == nil {
			t.Fatal(file)
		}
	}
	for _, data := range []string{"services: [PRIVATE", "services: {api: {profiles: [!reset {}]}}", "services: {api: {}, api: {}}", "services: {api: {}}\n---\nservices: {}", "services: {api: {profiles: !reset []}}", "services: {api: {profiles: [$PRIVATE]}}"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := (Spec{Files: []string{"compose.yaml"}}).Preview(
			dir,
			"first",
			"",
		); err == nil ||
			strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("unexpected input", err)
		}
	}
}

func TestFunctionPlan(t *testing.T) {
	const dir = "../../../examples/function"
	s := Spec{
		Files:     []string{"compose.yaml"},
		Functions: map[string]function.Target{"echo": {Protocol: "lambda", Port: 8080}},
	}
	p, err := s.Preview(dir, "sample", "")
	if err != nil || len(p.Services) != 3 || p.Services[0].Enabled || p.Services[0].Function == nil {
		t.Fatal(p, err)
	}
	p, err = s.Preview(dir, "sample", "lambda")
	if err != nil || !p.Services[0].Enabled || p.Services[0].Function.Protocol != "lambda" {
		t.Fatal(p, err)
	}
	s.Functions["missing"] = function.Target{Protocol: "http", Port: 8000}
	if _, err = s.Preview(dir, "sample", ""); err == nil {
		t.Fatal("accepted undeclared function service")
	}
	delete(s.Functions, "missing")
	s.Functions["events"] = function.Target{Protocol: "http", Port: 80, Path: "https://remote.example"}
	if _, err = s.Preview(dir, "sample", ""); err == nil {
		t.Fatal("accepted remote path")
	}
}

func TestQueuePlan(t *testing.T) {
	const dir = "../../../examples/function"
	target := function.Target{
		Protocol: "lambda",
		Port:     8080,
		Trigger:  &queue.Trigger{Provider: queue.SQS, Queue: "orders"},
	}
	s := Spec{Files: []string{"compose.yaml"}, Functions: map[string]function.Target{"echo": target}}
	p, err := s.Preview(dir, "demo", "")
	if err != nil || len(p.Services) != 3 {
		t.Fatal("inactive trigger started an emulator", err)
	}
	p, err = s.Preview(dir, "demo", "lambda")
	if err != nil || len(p.Services) != 4 || p.Services[0].Name != "bothy-sqs" || !p.Services[0].Enabled {
		t.Fatal(p, err)
	}
	s.Functions["events"] = target
	if _, err = s.Preview(dir, "demo", "lambda"); err == nil {
		t.Error("accepted competing consumers")
	}
	delete(s.Functions, "events")
	file := t.TempDir()
	if err = os.WriteFile(
		filepath.Join(file, "compose.yaml"),
		[]byte("services: {echo: {image: demo}, bothy-sqs: {image: demo}}"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Preview(file, "demo", ""); err == nil {
		t.Error("allowed reserved emulator replacement")
	}
}
