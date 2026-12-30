package output

import (
	"bytes"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestPlan(t *testing.T) {
	for environment, selector := range map[string]string{"default": "shop", "preview": "shop@preview"} {
		var out bytes.Buffer
		plan := workspace.LaunchPlan{
			Name:        "shop",
			Environment: environment,
			ID:          "abc",
			SavedTarget: true,
			Cluster:     "kind",
		}
		if err := Plan(&out, false, plan); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "Offline plan for "+selector+" · abc") ||
			!strings.Contains(out.String(), "Cluster: kind (saved)") {
			t.Fatal(out.String())
		}
	}
}
