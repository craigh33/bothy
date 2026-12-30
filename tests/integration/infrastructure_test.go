//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/infrastructure"
)

func TestInfrastructure(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", filepath.Join(t.TempDir(), "home"))
	for _, tool := range []string{"terraform", "opentofu", "pulumi"} {
		t.Run(tool, func(t *testing.T) {
			dir := exportFixture(t, tool)
			verifyInfrastructure(t, dir, tool, bin)
		})
	}
}
func exportFixture(t *testing.T, tool string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "environment.yaml")
	file := filepath.Join(dir, checkout.DefaultFile)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	env, err := infrastructure.Read(input)
	if err != nil {
		t.Fatal(err)
	}
	env.Source.Tool = tool
	env.Source.Stack = "org/shop/dev"
	raw = []byte(strings.NewReplacer("terraform", tool, "shop-dev", env.Source.Stack).Replace(string(raw)))
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}
func verifyInfrastructure(t *testing.T, dir, tool, bin string) {
	t.Helper()
	input := filepath.Join(dir, "environment.yaml")
	file := filepath.Join(dir, checkout.DefaultFile)
	var err error
	out := runKind(t, dir, bin, "infra", "import", input, "--json")
	var review infrastructure.Review
	if err = json.Unmarshal(
		[]byte(out),
		&review,
	); err != nil || review.ReviewID == "" || strings.Contains(out, "orders-client") ||
		strings.Contains(out, "example.com") {
		t.Fatal("unsafe preview", err)
	}
	w, err := app.Project(os.Getenv("BOTHY_HOME"), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := app.Prepare(w, "infra import", map[string]string{"input": input})
	if err != nil || !strings.Contains(plan.SettingsDiff(fmt.Sprintf), "payments · linked") {
		t.Fatal(err)
	}
	c := app.Client{Home: w.Home}
	if _, err = c.Run(t.Context(), plan, app.RunOptions{}); err == nil {
		t.Fatal("saved without consent")
	}
	if _, err = c.Run(t.Context(), plan, app.RunOptions{Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if err = exec.Command(bin, "infra", "import", input, "-f", file, "--apply", review.ReviewID).
		Run(); err == nil {
		t.Fatal("replayed confirmation")
	}
	out = runKind(t, dir, bin, "plan", "--json")
	if !strings.Contains(out, `"orders":"local"`) || !strings.Contains(out, tool) ||
		strings.Contains(out, "example.com") {
		t.Fatal("unsafe or incomplete plan")
	}
}

func shopInfrastructure(t *testing.T, dir, root, bin string) {
	t.Helper()
	file := filepath.Join(dir, "bothy.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const policy = `
infrastructure:
  tool: terraform
  stack: shop-dev
  environment: team-dev
  resources:
    orders: {mode: local, name: shop}
    jobs: {mode: omit}
    receipts: {mode: omit}
    worker: {mode: project, project: worker}
    payments: {mode: omit}
`
	content := strings.Replace(string(data), "    databases: [shop]\n", "", 1) + policy
	if err = os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "examples", "infrastructure", "environment.yaml")
	out := runKind(t, dir, bin, "infra", "import", input, "--json")
	var review infrastructure.Review
	if err = json.Unmarshal([]byte(out), &review); err != nil || review.ReviewID == "" {
		t.Fatal("missing shop review", err)
	}
	runKind(t, dir, bin, "infra", "import", input, "--apply", review.ReviewID)
	if out = runKind(t, dir, bin, "infra", "import", input); !strings.Contains(out, "No changes.") {
		t.Fatal(out)
	}
}
