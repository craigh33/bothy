package main

import (
	"encoding/json"
	"fmt"
	"maps"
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
		Name              string
		Labels            map[string]string
		DeletionTimestamp string
	}
	Spec struct {
		Replicas int
		Selector struct{ MatchLabels map[string]string }
	}
	Status struct {
		ReadyReplicas                            int
		ContainerStatuses, InitContainerStatuses []containerStatus
		Conditions                               []struct{ Type, Status, Reason string }
	}
}

type serviceStatus struct {
	Name     string   `json:"name"`
	Source   string   `json:"source"`
	Ready    int      `json:"ready"`
	Desired  int      `json:"desired"`
	Restarts int      `json:"restarts"`
	Status   string   `json:"status"`
	Ports    []string `json:"ports"`
}

func (w *workspace) services() ([]serviceStatus, error) {
	data, err := w.Kube("get", "deployments,pods", "--request-timeout=5s", "-o", "json").Output()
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
		for _, pod := range items {
			if pod.Kind != "Pod" || pod.Metadata.DeletionTimestamp != "" || len(d.Spec.Selector.MatchLabels) == 0 {
				continue
			}
			matches := true
			for key, value := range d.Spec.Selector.MatchLabels {
				if got, ok := pod.Metadata.Labels[key]; !ok || got != value {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			for _, cond := range pod.Status.Conditions {
				if cond.Type == "PodScheduled" && cond.Status == "False" && cond.Reason != "" {
					row.Status = cond.Reason
				}
			}
			for _, c := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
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
