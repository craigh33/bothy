package main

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

type pod struct {
	Name, UID, Node, Phase string
}

type resourceUsage struct {
	CPU    float64 `json:"cpuMillicores"`
	Memory uint64  `json:"workingSetBytes"`
}

type serviceStatus struct {
	deployment, service string
	pods                []pod
	Usage               *resourceUsage `json:"usage,omitempty"`
	Name                string         `json:"name"`
	Source              string         `json:"source"`
	Ready               int            `json:"ready"`
	Desired             int            `json:"desired"`
	Restarts            int            `json:"restarts"`
	Status              string         `json:"status"`
	Ports               []string       `json:"ports"`
}

func (w *workspace) observe(ctx context.Context, args ...string) ([]byte, error) {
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

func (w *workspace) services(ctx context.Context) ([]serviceStatus, error) {
	data, err := w.observe(ctx, "get", "deployments,pods", "-o", "json")
	if err != nil {
		return nil, fmt.Errorf("read services in %s: %w", w.Namespace, err)
	}
	var result struct{ Items []resource }
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return w.serviceStatus(result.Items), nil
}

func (w *workspace) serviceStatus(items []resource) []serviceStatus {
	rows := []serviceStatus{}
	for _, d := range items {
		if d.Kind != "Deployment" || d.Metadata.Labels["bothy.dev/workspace"] != w.Owner {
			continue
		}
		row := serviceStatus{Name: d.Metadata.Name, Source: "published", Ready: d.Status.ReadyReplicas, Desired: d.Spec.Replicas, Status: "Starting", Ports: []string{}}
		row.deployment, row.service = row.Name, row.Name
		for name, r := range w.state.Releases {
			if r.Deployment == d.Metadata.Name {
				row.Name, row.service = name, r.Service
				break
			}
		}
		if !slices.Contains(w.state.Projects, row.Name) {
			row.Source = "add-on"
		} else if slices.Contains(w.state.Builds, row.Name) {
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
			row.pods = append(row.pods, pod{Name: instance.Metadata.Name, UID: instance.Metadata.UID, Node: instance.Spec.NodeName, Phase: instance.Status.Phase})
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
		for _, key := range slices.Sorted(maps.Keys(w.state.Ports)) {
			if strings.HasPrefix(key, row.Name+":") {
				b := w.state.Ports[key]
				row.Ports = append(row.Ports, fmt.Sprint(b.Local))
				if row.Status == "Ready" && w.state.Phase == "running" && !w.owns(key, b) {
					row.Status = "PortOffline"
				}
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b serviceStatus) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

func (w *workspace) measure(ctx context.Context, rows []serviceStatus) error {
	nodes := map[string]bool{}
	nodeName := regexp.MustCompile("^[a-z0-9][-a-z0-9.]*$")
	for _, row := range rows {
		for _, p := range row.pods {
			if nodeName.MatchString(p.Node) {
				nodes[p.Node] = true
			}
		}
	}
	// Local Kind and Apple nodes expose kubelet summaries without Metrics Server.
	byUID := map[string]resourceUsage{}
	for node := range nodes {
		data, err := w.observe(ctx, "get", "--raw", "/api/v1/nodes/"+node+"/proxy/stats/summary?only_cpu_and_memory=true")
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
			if p.PodRef.Namespace != w.Namespace || p.PodRef.UID == "" || p.CPU.UsageNanoCores == nil || p.Memory.WorkingSetBytes == nil {
				continue
			}
			byUID[p.PodRef.UID] = resourceUsage{CPU: float64(*p.CPU.UsageNanoCores) / 1e6, Memory: *p.Memory.WorkingSetBytes}
		}
	}
	for i, row := range rows {
		rows[i].Usage = nil
		var total resourceUsage
		complete := len(row.pods) > 0
		for _, p := range row.pods {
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
