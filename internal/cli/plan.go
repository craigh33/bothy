package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) plan(home, namespace string, out io.Writer) error {
	plan, err := workspace.Preview(home, cmd.environment, namespace, cmd.opt, cmd.target)
	if err != nil {
		return err
	}
	if cmd.asJSON {
		return json.NewEncoder(out).Encode(plan)
	}
	selector := plan.Name
	if plan.Environment != defaultChoice {
		selector += "@" + plan.Environment
	}
	target := plan.Cluster
	if plan.SavedTarget {
		target += " (saved)"
	}
	var report strings.Builder
	fmt.Fprintf(&report, "Offline plan for %s · %s\nRuntime: %s  Cluster: %s  Namespace: %s\n",
		selector, plan.ID, plan.Runtime, target, plan.Namespace)
	for _, row := range plan.Services {
		source := row.Source
		if !row.Enabled {
			source = "disabled"
		}
		fmt.Fprintf(&report, "  %s  %s\n", row.Name, source)
	}
	for _, group := range []struct {
		label string
		items []string
	}{
		{"Add-ons", plan.Addons},
		{"Actions", plan.Actions},
		{"Permissions", plan.Permissions},
		{"Unknown offline", plan.Unknowns},
		{"Missing tools", plan.MissingTools},
		{"Blocked", plan.Blockers},
	} {
		if len(group.items) > 0 {
			fmt.Fprintf(&report, "%s: %s\n", group.label, strings.Join(group.items, ", "))
		}
	}
	_, err = io.WriteString(out, report.String())
	return err
}
