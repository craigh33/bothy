package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/compose"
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
	var report strings.Builder
	writeTarget(&report, plan)
	for _, row := range plan.Services {
		if ref, ok := plan.External[row.Name]; ok {
			target := strings.Join([]string{ref.Context, ref.Namespace, ref.Deployment}, "/")
			fmt.Fprintf(&report, "  %s  %s  %s\n", row.Name, row.Owner, target)
			continue
		}
		source := row.Source
		if row.Image != "" {
			source += " " + row.Image
		}
		if !row.Enabled {
			source = "disabled"
		}
		fmt.Fprintf(&report, "  %s  %s  %s\n", row.Name, row.Owner, source)
	}
	for _, group := range []struct {
		label string
		items []string
	}{
		{"Add-ons", plan.Addons},
		{"Team endpoints", plan.Endpoints},
		{"Existing Secret keys", plan.SecretRefs},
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

func writeTarget(report *strings.Builder, plan workspace.LaunchPlan) {
	selector := plan.Name
	if plan.Environment != defaultChoice {
		selector += "@" + plan.Environment
	}
	target := plan.Cluster
	if plan.SavedTarget {
		target += " (saved)"
	}
	if spec := plan.Compose; spec != nil {
		writeCompose(report, selector, spec)
	} else {
		fmt.Fprintf(report, "Offline plan for %s · %s\nRuntime: %s  Cluster: %s  Namespace: %s\n",
			selector, plan.ID, plan.Runtime, target, plan.Namespace)
	}
	for _, name := range slices.Sorted(maps.Keys(plan.Resources)) {
		r := plan.Resources[name]
		fmt.Fprintf(report, "Local %s\n", name)
		for _, group := range []struct {
			kind  string
			names []string
		}{
			{"Buckets", r.Buckets}, {"Topics", r.Topics}, {"Containers", r.Containers}, {"Queues", r.Queues},
		} {
			if len(group.names) > 0 {
				fmt.Fprintf(report, "  %s: %s\n", group.kind, strings.Join(group.names, ", "))
			}
		}
		for _, sub := range slices.Sorted(maps.Keys(r.Subscriptions)) {
			fmt.Fprintf(report, "  Subscription %s from %s\n", sub, r.Subscriptions[sub])
		}
	}
	if info := plan.Infrastructure; info != nil {
		fmt.Fprintf(
			report,
			"Infrastructure: %s %s %s %s\n",
			info.Source.Tool,
			info.Source.Stack,
			info.Environment,
			info.Source.Revision,
		)
		for _, id := range slices.Sorted(maps.Keys(info.Resources)) {
			fmt.Fprintf(report, "  %s  %s\n", id, info.Resources[id])
		}
	}
	if plan.Attempt != "" {
		fmt.Fprintf(report, "Runner attempt: %s\n", plan.Attempt)
		if plan.NamespaceUID != "" {
			fmt.Fprintf(report, "Saved namespace UID: %s\n", plan.NamespaceUID)
		}
	}
}

func writeCompose(report *strings.Builder, selector string, spec *compose.Plan) {
	fmt.Fprintf(report, "Compose project %s · %s · %d file(s)\n", spec.Project, selector, spec.FileCount)
	for _, svc := range spec.Services {
		if f := svc.Function; f != nil && svc.Enabled {
			fmt.Fprintf(report, "  Function %s  %s  port %d\n", svc.Name, f.Protocol, f.Port)
			if t := f.Trigger; t != nil {
				fmt.Fprintf(report, "    %s  %s  poison %s\n", t.Provider, t.Consumer(), t.Poison())
				if t.Topic != "" {
					fmt.Fprintf(report, "    Topic %s\n", t.Topic)
				}
			}
		}
	}
	for _, item := range spec.Findings {
		fmt.Fprintf(report, "  file %d %s · %s\n", item.File, item.Service, item.Reason)
	}
}
