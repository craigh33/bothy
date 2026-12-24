// Package status reads service health, events and metrics without changing the active cluster.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/workspace"
)

type containerStatus struct {
	RestartCount int
	State        struct {
		Waiting, Terminated *struct{ Reason string }
	}
}

type resource struct {
	Kind     string
	Metadata struct {
		Name, UID         string
		Labels            map[string]string
		DeletionTimestamp string
	}
	Spec struct {
		NodeName string
		Replicas int
		Selector struct{ MatchLabels map[string]string }
	}
	Status struct {
		Phase                                    string
		ReadyReplicas                            int
		ContainerStatuses, InitContainerStatuses []containerStatus
		Conditions                               []struct{ Type, Status, Reason string }
	}
}

// Pod identifies a pod across restarts and node changes.
type Pod struct {
	Name, UID, Node, Phase string
}

// Usage holds a complete CPU and memory sample for a service.
type Usage struct {
	CPU    float64 `json:"cpuMillicores"`
	Memory uint64  `json:"workingSetBytes"`
}

// Service summarizes the deployment, its pods and the published host ports.
type Service struct {
	Deployment string `json:"-"`
	service    string
	Pods       []Pod    `json:"-"`
	Usage      *Usage   `json:"usage,omitempty"`
	Name       string   `json:"name"`
	Source     string   `json:"source"`
	Ready      int      `json:"ready"`
	Desired    int      `json:"desired"`
	Restarts   int      `json:"restarts"`
	Status     string   `json:"status"`
	Ports      []string `json:"ports"`
}

// Observe queries kubectl with a per-workspace kubeconfig and a request timeout.
func Observe(ctx context.Context, w *workspace.Workspace, args ...string) ([]byte, error) {
	config := filepath.Join(w.Dir, w.Backend+"-"+w.Cluster+".kubeconfig")
	opts := []string{"--kubeconfig", config, "--context", w.Context, "-n", w.Namespace, "--request-timeout=5s"}
	data, err := exec.CommandContext(ctx, "kubectl", append(opts, args...)...).Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return nil, errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	return data, err
}

// Services returns current service health for deployments owned by the workspace.
func Services(ctx context.Context, w *workspace.Workspace) ([]Service, error) {
	data, err := Observe(ctx, w, "get", "deployments,pods", "-o", "json")
	if err != nil {
		return nil, fmt.Errorf("read services in %s: %w", w.Namespace, err)
	}
	var result struct{ Items []resource }
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return serviceStatus(w, result.Items), nil
}

func serviceStatus(w *workspace.Workspace, items []resource) []Service {
	rows := []Service{}
	for _, d := range items {
		if d.Kind != "Deployment" || d.Metadata.Labels["bothy.dev/workspace"] != w.Owner {
			continue
		}
		row := Service{
			Name:    d.Metadata.Name,
			Source:  "published",
			Ready:   d.Status.ReadyReplicas,
			Desired: d.Spec.Replicas,
			Status:  "Starting",
			Ports:   []string{},
		}
		row.Deployment, row.service = row.Name, row.Name
		for name, r := range w.State.Releases {
			if r.Deployment == d.Metadata.Name {
				row.Name, row.service = name, r.Service
				break
			}
		}
		if !slices.Contains(w.State.Projects, row.Name) {
			row.Source = "add-on"
		} else if slices.Contains(w.State.Builds, row.Name) {
			row.Source = "local"
		}
		switch {
		case row.Desired == 0:
			row.Status = "ScaledDown"
		case row.Ready >= row.Desired:
			row.Status = "Ready"
		}
		for _, instance := range items {
			if instance.Kind != "Pod" || instance.Metadata.DeletionTimestamp != "" || len(d.Spec.Selector.MatchLabels) == 0 {
				continue
			}
			matches := true
			for key, value := range d.Spec.Selector.MatchLabels {
				if got, ok := instance.Metadata.Labels[key]; !ok || got != value {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			row.Pods = append(
				row.Pods,
				Pod{
					Name:  instance.Metadata.Name,
					UID:   instance.Metadata.UID,
					Node:  instance.Spec.NodeName,
					Phase: instance.Status.Phase,
				},
			)
			for _, cond := range instance.Status.Conditions {
				if cond.Type == "PodScheduled" && cond.Status == "False" && cond.Reason != "" {
					row.Status = cond.Reason
				}
			}
			for _, c := range slices.Concat(instance.Status.InitContainerStatuses, instance.Status.ContainerStatuses) {
				row.Restarts += c.RestartCount
				if state := c.State.Waiting; state != nil && state.Reason != "" {
					row.Status = state.Reason
				}
				if state := c.State.Terminated; state != nil && state.Reason != "" && state.Reason != "Completed" {
					row.Status = state.Reason
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(w.State.Ports)) {
			if strings.HasPrefix(key, row.Name+":") {
				b := w.State.Ports[key]
				row.Ports = append(row.Ports, fmt.Sprint(b.Local))
				if row.Status == "Ready" && w.State.Phase == "running" && !w.Owns(key, b) {
					row.Status = "PortOffline"
				}
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Service) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

// Measure adds usage to rows only when all of a service’s pods have samples.
func Measure(ctx context.Context, w *workspace.Workspace, rows []Service) error {
	nodes := map[string]bool{}
	nodeName := regexp.MustCompile("^[a-z0-9][-a-z0-9.]*$")
	for _, row := range rows {
		for _, p := range row.Pods {
			if nodeName.MatchString(p.Node) {
				nodes[p.Node] = true
			}
		}
	}
	// Local Kind and Apple nodes expose kubelet summaries without Metrics Server.
	byUID := map[string]Usage{}
	for node := range nodes {
		data, err := Observe(ctx, w, "get", "--raw", "/api/v1/nodes/"+node+"/proxy/stats/summary?only_cpu_and_memory=true")
		if err != nil {
			return fmt.Errorf("metrics unavailable on %s: %w", node, err)
		}
		var stats struct {
			Pods []struct {
				PodRef struct{ UID, Namespace string }
				CPU    struct{ UsageNanoCores *uint64 }
				Memory struct{ WorkingSetBytes *uint64 }
			}
		}
		if err = json.Unmarshal(data, &stats); err != nil {
			return err
		}
		for _, p := range stats.Pods {
			if p.PodRef.Namespace != w.Namespace || p.PodRef.UID == "" || p.CPU.UsageNanoCores == nil ||
				p.Memory.WorkingSetBytes == nil {
				continue
			}
			byUID[p.PodRef.UID] = Usage{CPU: float64(*p.CPU.UsageNanoCores) / 1e6, Memory: *p.Memory.WorkingSetBytes}
		}
	}
	for i, row := range rows {
		rows[i].Usage = nil
		var total Usage
		complete := len(row.Pods) > 0
		for _, p := range row.Pods {
			u, ok := byUID[p.UID]
			if !ok {
				complete = false
				break
			}
			total.CPU += u.CPU
			total.Memory += u.Memory
		}
		if complete {
			rows[i].Usage = &total
		}
	}
	return nil
}
