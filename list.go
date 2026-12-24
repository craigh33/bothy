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

func selectWorkspace(states []state, selector string) (state, error) {
	var selected state
	selector = strings.TrimSuffix(selector, "@default")
	for _, s := range states {
		if s.Namespace == "" {
			continue
		}
		if s.String() == selector || strings.TrimPrefix(s.Namespace, "bothy-") == selector {
			if selected.Path != "" {
				return state{}, fmt.Errorf("ambiguous workspace %q, use an ID from bothy list", selector)
			}
			selected = s
		}
	}
	if selected.Path == "" {
		return state{}, fmt.Errorf("unknown workspace %q, run bothy list", selector)
	}
	return selected, nil
}

type summary struct {
	ports       map[string]binding
	Offline     []string `json:"offlinePorts,omitempty"`
	Selector    string   `json:"selector"`
	Environment string   `json:"environment,omitempty"`
	Missing     bool     `json:"configMissing,omitempty"`
	Name        string   `json:"name"`
	ID          string   `json:"id"`
	Runtime     string   `json:"runtime"`
	Cluster     string   `json:"cluster"`
	Phase       string   `json:"phase"`
	Path        string   `json:"path"`
	Ready       *int     `json:"ready"`
	Total       *int     `json:"total"`
}

func listWorkspaces(home string, states []state, asJSON bool) error {
	rows := []summary{}
	for _, s := range states {
		if s.Namespace == "" {
			continue
		}
		_, err := os.Stat(s.Path)
		rows = append(rows, summary{ports: s.Ports, Selector: s.String(), Environment: s.Environment, Missing: os.IsNotExist(err), Name: s.Name, ID: strings.TrimPrefix(s.Namespace, "bothy-"), Runtime: s.Runtime, Cluster: s.Cluster, Phase: s.Phase, Path: s.Path})
	}
	slices.SortFunc(rows, func(a, b summary) int {
		if a.Selector == b.Selector {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.Selector, b.Selector)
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
			if row.Phase == "running" {
				var ws workspace
				ws.Namespace, ws.Context = "bothy-"+row.ID, kubeContext
				for key, b := range row.ports {
					if !ws.owns(key, b) {
						row.Offline = append(row.Offline, key)
					}
				}
				slices.Sort(row.Offline)
				if ready < total || total == 0 || len(row.Offline) > 0 {
					row.Phase = "degraded"
				}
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
		if len(r.Offline) > 0 {
			r.Phase += " (offline: " + strings.Join(r.Offline, ", ") + ")"
		}
		if r.Missing {
			r.Path += " (missing)"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Selector, r.ID, r.Runtime, r.Cluster, count, r.Phase, r.Path)
	}
	return table.Flush()
}
