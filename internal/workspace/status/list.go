package status

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/workspace"
)

// Summary reports a workspace’s saved configuration and current readiness.
type Summary struct {
	Attempt     string `json:"attempt,omitempty"`
	ports       map[string]workspace.Binding
	kubeconfig  string
	clusterID   string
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

// SavedSummaries lists local workspace records without probing clusters or processes.
func SavedSummaries(states []workspace.State) []Summary {
	rows := []Summary{}
	for _, s := range states {
		if s.Namespace == "" {
			continue
		}
		_, err := os.Stat(s.Path)
		rows = append(
			rows,
			Summary{
				Attempt:     s.Attempt.ID,
				ports:       s.Ports,
				kubeconfig:  s.Kubeconfig,
				clusterID:   s.ClusterID,
				Selector:    s.String(),
				Environment: s.Environment,
				Missing:     os.IsNotExist(err),
				Name:        s.Name,
				ID:          strings.TrimPrefix(s.Namespace, "bothy-"),
				Runtime:     s.Runtime,
				Cluster:     s.Cluster,
				Phase:       s.Phase,
				Path:        s.Path,
			},
		)
	}
	slices.SortFunc(rows, func(a, b Summary) int {
		if a.Selector == b.Selector {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.Selector, b.Selector)
	})
	return rows
}

// Summaries checks the health and port forwards of known workspaces.
func Summaries(ctx context.Context, home string, states []workspace.State) []Summary {
	rows := SavedSummaries(states)
	var wg sync.WaitGroup
	const maxChecks = 4
	limit := make(chan struct{}, maxChecks)
	for i := range rows {
		row := &rows[i]
		if row.Attempt != "" || row.Phase != running && row.Phase != watching && row.Phase != "starting" {
			continue
		}
		limit <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-limit }()
			row.check(ctx, home)
		}()
	}
	wg.Wait()
	return rows
}

func (row *Summary) check(ctx context.Context, home string) {
	const timeout = 4 * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch row.Runtime {
	case compose.Runtime:
		row.checkCompose(ctx, home)
	default:
		row.checkCluster(ctx, home)
	}
}
func (row *Summary) checkCluster(ctx context.Context, home string) {
	const unreachable = "unreachable"
	kubeconfig := filepath.Join(home, "clusters", row.Runtime+"-"+row.Cluster+".kubeconfig")
	if row.kubeconfig != "" {
		target := cluster.Target{
			Commands:   command.Executor{},
			Context:    row.Cluster,
			Kubeconfig: row.kubeconfig,
			ClusterID:  row.clusterID,
			Namespace:  "bothy-" + row.ID,
			Owner:      row.ID,
		}
		if row.clusterID == "" || target.CheckContext(ctx) != nil {
			row.Phase = unreachable
			return
		}
		kubeconfig = row.kubeconfig
	} else if row.Runtime != "kind" && row.Runtime != "apple" {
		row.Phase = unreachable
		return
	}
	kubeContext := row.Cluster
	if row.Runtime == "kind" {
		kubeContext = "kind-" + kubeContext
	}
	cmd := exec.CommandContext(
		ctx,
		"kubectl",
		"--context",
		kubeContext,
		"-n",
		"bothy-"+row.ID,
		"get",
		"deployments",
		"-l",
		"bothy.dev/workspace="+row.ID,
		"--request-timeout=3s",
		"-o",
		"json",
	)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+kubeconfig)
	var data resourceList
	out, err := cmd.Output()
	if err != nil || json.Unmarshal(out, &data) != nil {
		row.Phase = unreachable
		return
	}
	ready, total := 0, len(data.Items)
	for _, d := range data.Items {
		if d.Spec.Replicas > 0 && d.Status.ReadyReplicas >= d.Spec.Replicas {
			ready++
		}
	}
	row.Ready, row.Total = &ready, &total
	if row.Phase != running && row.Phase != watching {
		return
	}
	var ws workspace.Workspace
	ws.Namespace, ws.Context = "bothy-"+row.ID, kubeContext
	for key, b := range row.ports {
		if !ws.OwnsContext(ctx, key, b) {
			row.Offline = append(row.Offline, key)
		}
	}
	slices.Sort(row.Offline)
	if ready < total || total == 0 || len(row.Offline) > 0 {
		row.Phase = "degraded"
	}
}
