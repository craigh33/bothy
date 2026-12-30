//go:build integration

// Compiled into the approval package only by the welcome test overlay.
package approval

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

func TestWelcomeGrant(t *testing.T) {
	records, err := Local()
	if err != nil || filepath.Base(records.dir) != "fixture-approvals" {
		t.Fatal("expected an isolated approval directory", err)
	}
	root := filepath.Dir(records.dir)
	opt := config.Options{File: filepath.Join(root, "person", "bothy.yaml")}
	review, err := records.Inspect(filepath.Join(root, "state"), "", "", opt, cluster.Options{Runtime: "kind"})
	if err != nil || review.Approved {
		t.Fatal("expected a new project", err)
	}
	plan := review.Current.Plan
	if plan.Name != "welcome" || len(plan.Services) != 1 || plan.Services[0].Name != "api" ||
		!slices.Equal(plan.Addons, []string{"mailpit"}) || len(plan.Jobs) != 0 {
		t.Fatalf("unexpected welcome project: %+v", plan)
	}
	if err = records.Grant(review.Current); err != nil {
		t.Fatal(err)
	}
}
