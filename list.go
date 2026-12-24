package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

func selectWorkspace(states []state, selector string) (string, error) {
	var path string
	for _, s := range states {
		if s.Namespace == "" {
			continue
		}
		if s.Name == selector || strings.TrimPrefix(s.Namespace, "bothy-") == selector {
			if path != "" {
				return "", fmt.Errorf("ambiguous workspace %q, use an ID from bothy list", selector)
			}
			path = s.Path
		}
	}
	if path == "" {
		return "", fmt.Errorf("unknown workspace %q, run bothy list", selector)
	}
	return path, nil
}

type summary struct {
	Name    string `json:"name"`
	ID      string `json:"id"`
	Runtime string `json:"runtime"`
	Cluster string `json:"cluster"`
	Phase   string `json:"phase"`
	Path    string `json:"path"`
	Ready   *int   `json:"ready"`
	Total   *int   `json:"total"`
}

func listWorkspaces(home string, states []state, asJSON bool) error {
	rows := []summary{}
	for _, s := range states {
		if s.Namespace == "" {
			continue
		}
		rows = append(rows, summary{Name: s.Name, ID: strings.TrimPrefix(s.Namespace, "bothy-"), Runtime: s.Runtime, Cluster: s.Cluster, Phase: s.Phase, Path: s.Path})
	}
	slices.SortFunc(rows, func(a, b summary) int {
		if a.Name == b.Name {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.Name, b.Name)
	})
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for i := range rows {
		row := &rows[i]
		if row.Phase != "running" && row.Phase != "watching" && row.Phase != "starting" {
			continue
		}
		limit <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-limit }()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			kubeconfig := filepath.Join(home, "clusters", row.Runtime+"-"+row.Cluster+".kubeconfig")
			kubeContext := row.Cluster
			if row.Runtime == "kind" {
				kubeContext = "kind-" + kubeContext
			}
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig, "--context", kubeContext, "-n", "bothy-"+row.ID, "get", "deployments", "-l", "bothy.dev/workspace="+row.ID, "--request-timeout=3s", "-o", "json")
			var data struct{ Items []deployment }
			out, err := cmd.Output()
			if err != nil || json.Unmarshal(out, &data) != nil {
				row.Phase = "unreachable"
				return
			}
			ready, total := 0, len(data.Items)
			for _, d := range data.Items {
				if d.Spec.Replicas > 0 && d.Status.ReadyReplicas >= d.Spec.Replicas {
					ready++
				}
			}
			row.Ready, row.Total = &ready, &total
			if row.Phase == "running" && (ready < total || total == 0) {
				row.Phase = "degraded"
			}
		}()
	}
	wg.Wait()
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Println("No workspaces yet. Run bothy up in a project.")
		return nil
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "PROJECT\tID\tRUNTIME\tCLUSTER\tREADY\tSTATUS\tCONFIG")
	for _, r := range rows {
		count := "-"
		if r.Ready != nil {
			count = fmt.Sprintf("%d/%d", *r.Ready, *r.Total)
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Name, r.ID, r.Runtime, r.Cluster, count, r.Phase, r.Path)
	}
	return table.Flush()
}
