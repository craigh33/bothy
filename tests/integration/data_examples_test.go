//go:build integration

package integration

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

type dataExample struct {
	name, extension, report, original, updated string
	client                                     []string
}

func TestComposeDataExamples(t *testing.T) {
	if os.Getenv("BOTHY_TEST_COMPOSE") != "1" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Docker runner")
	}
	for _, tc := range []dataExample{
		{
			name: "clickhouse", extension: ".sql", report: "sales",
			client:   []string{"warehouse", "clickhouse-client", "--multiquery"},
			original: "Dundee\t2\t1850\nPerth\t1\t800",
			updated:  "Dundee\t2\t1850\nPerth\t2\t1050",
		},
		{
			name: "neo4j", extension: ".cypher", report: "recommend",
			client:   []string{"-e", "NEO4J_PASSWORD", "graph", "cypher-shell", "-u", "neo4j", "--format", "plain"},
			original: "product, orders\n\"Oats\", 2\n\"Jam\", 1",
			updated:  "product, orders\n\"Jam\", 2\n\"Oats\", 2",
		},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc dataExample) run(t *testing.T) {
	bin := filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")
	t.Setenv("BOTHY_HOME", t.TempDir())
	if tc.name == "neo4j" {
		t.Setenv("NEO4J_PASSWORD", rand.Text())
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("../../examples", tc.name))); err != nil {
		t.Fatal(err)
	}
	var plan workspace.LaunchPlan
	raw := runKind(t, dir, bin, "plan", "--json")
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || plan.Compose == nil || len(plan.Blockers) > 0 {
		t.Fatal(raw, err)
	}
	args := append([]string{"compose", "-p", plan.Compose.Project, "exec", "-T"}, tc.client...)
	query := func(name string) string {
		t.Helper()
		input, err := os.ReadFile(filepath.Join(dir, name+tc.extension))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "docker", args...)
		cmd.Dir = dir
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return strings.TrimSpace(string(out))
	}
	runKind(t, dir, bin, "up")
	t.Cleanup(func() { runKind(t, dir, bin, "down") })
	runKind(t, dir, bin, "wait", "--timeout", "120s")
	for _, step := range []struct{ file, want string }{{"seed", tc.original}, {"next-order", tc.updated}} {
		query(step.file)
		query(step.file)
		if got := query(tc.report); got != step.want {
			t.Fatalf("%s: got %q, want %q", step.file, got, step.want)
		}
	}
	runKind(t, dir, bin, "down")
	runKind(t, dir, bin, "up")
	runKind(t, dir, bin, "wait", "--timeout", "120s")
	if got := query(tc.report); got != tc.updated {
		t.Fatalf("after restart: %q", got)
	}
}
