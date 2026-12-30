// Package status reads service health, events and metrics without changing the active cluster.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/internal/workspace"
)

const (
	readyStatus = "Ready"
	running     = "running"
	watching    = "watching"
)

type containerState struct {
	Reason string `json:"reason"`
}

type containerStatus struct {
	RestartCount int `json:"restartCount"`
	State        struct {
		Waiting    *containerState `json:"waiting"`
		Terminated *containerState `json:"terminated"`
	} `json:"state"`
}

type resourceList struct {
	Items []resource `json:"items"`
}

type resource struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name              string            `json:"name"`
		Generation        int64             `json:"generation"`
		UID               string            `json:"uid"`
		Labels            map[string]string `json:"labels"`
		DeletionTimestamp string            `json:"deletionTimestamp"`
	} `json:"metadata"`
	Spec struct {
		NodeName string `json:"nodeName"`
		Replicas int    `json:"replicas"`
		Selector struct {
			MatchLabels map[string]string `json:"matchLabels"`
		} `json:"selector"`
	} `json:"spec"`
	Status struct {
		Phase                 string            `json:"phase"`
		ObservedGeneration    int64             `json:"observedGeneration"`
		UpdatedReplicas       int               `json:"updatedReplicas"`
		ReadyReplicas         int               `json:"readyReplicas"`
		ContainerStatuses     []containerStatus `json:"containerStatuses"`
		InitContainerStatuses []containerStatus `json:"initContainerStatuses"`
		Conditions            []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"conditions"`
	} `json:"status"`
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
	AgentLaunch bool              `json:"agentLaunch,omitempty"`
	Context     string            `json:"context,omitempty"`
	Namespace   string            `json:"namespace,omitempty"`
	Endpoints   map[string]string `json:"endpoints,omitempty"`
	ProxyHost   string            `json:"proxyHost,omitempty"`
	Actions     []string          `json:"workspaceActions,omitempty"`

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
	if err := w.CheckApproval(); err != nil {
		return nil, err
	}
	config := w.Kubeconfig
	if config == "" {
		config = filepath.Join(w.Dir, w.Backend+"-"+w.Cluster+".kubeconfig")
	}
	cmd := exec.CommandContext(ctx, "kubectl")
	cmd.Env = append(os.Environ(), "KUBECONFIG="+config)
	cmd.Args = append(cmd.Args, "--context", w.Context, "-n", w.Namespace)
	cmd.Args = append(cmd.Args, "--request-timeout=5s")
	cmd.Args = append(cmd.Args, args...)
	data, err := cmd.Output()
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
	if w.State.Compose != nil {
		return composeServices(ctx, w)
	}
	data, err := Observe(ctx, w, "get", "deployments,pods", "-o", "json")
	if err != nil {
		return nil, fmt.Errorf("read services in %s: %w", w.Namespace, err)
	}
	var result resourceList
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return serviceStatus(ctx, w, result.Items), nil
}

func serviceStatus(ctx context.Context, w *workspace.Workspace, items []resource) []Service {
	rows := []Service{}
	for _, d := range items {
		if d.Kind != "Deployment" || d.Metadata.Labels["bothy.dev/workspace"] != w.Owner {
			continue
		}
		if w.Attempt.ID != "" &&
			(d.Metadata.Labels["bothy.dev/attempt"] != w.Attempt.ID || d.Metadata.Labels["bothy.dev/run"] != w.Attempt.Claim) {
			continue
		}
		row := deploymentService(w, d)
		for _, instance := range items {
			if instance.matchesPod(d.Spec.Selector.MatchLabels) {
				addPod(&row, instance)
			}
		}
		addPorts(ctx, &row, w)
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Service) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

func deploymentService(w *workspace.Workspace, d resource) Service {
	row := Service{
		Context: w.Context, Namespace: w.Namespace, AgentLaunch: w.State.ApprovalID != "",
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
	case d.Metadata.Generation > 0 && (d.Status.ObservedGeneration < d.Metadata.Generation ||
		d.Status.UpdatedReplicas < row.Desired):
		row.Status = "Updating"
	case row.Ready >= row.Desired:
		row.Status = readyStatus
	}
	return row
}

func (r resource) matchesPod(selector map[string]string) bool {
	if r.Kind != "Pod" || r.Metadata.DeletionTimestamp != "" || len(selector) == 0 {
		return false
	}
	for key, value := range selector {
		if got, ok := r.Metadata.Labels[key]; !ok || got != value {
			return false
		}
	}
	return true
}

func addPod(row *Service, instance resource) {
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

func addPorts(ctx context.Context, row *Service, w *workspace.Workspace) {
	for _, action := range []string{workspace.Start, workspace.Stop, workspace.Restart, workspace.Watch, workspace.Unwatch} {
		if w.State.Allows(action) && (w.Approval == nil || action == workspace.Stop) {
			row.Actions = append(row.Actions, action)
		}
	}
	row.Endpoints = map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(w.State.Ports)) {
		if !strings.HasPrefix(key, row.Name+":") {
			continue
		}
		b := w.State.Ports[key]
		row.Ports = append(row.Ports, strconv.Itoa(b.Local))
		if w.State.Phase != running && w.State.Phase != watching {
			continue
		}
		if b.Local < 1 || b.Local > 65535 || !w.OwnsContext(ctx, key, b) {
			if row.Status == readyStatus {
				row.Status = "PortOffline"
			}
			continue
		}
		address := "127.0.0.1:" + strconv.Itoa(b.Local)
		if key == fmt.Sprintf("%s:%d", row.Name, w.State.HTTP[row.Name]) {
			address = "http://" + address
			row.ProxyHost = w.State.ProxyHost(row.Name)
		}
		row.Endpoints[key] = address
	}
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
		data, err := Observe(
			ctx,
			w,
			"get",
			"--raw",
			"/api/v1/nodes/"+node+"/proxy/stats/summary?only_cpu_and_memory=true",
		)
		if err != nil {
			return fmt.Errorf("metrics unavailable on %s: %w", node, err)
		}
		if err = collectUsage(data, w.Namespace, byUID); err != nil {
			return err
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

func collectUsage(data []byte, namespace string, byUID map[string]Usage) error {
	const nanoCoresPerMilliCore = 1e6
	var stats struct {
		Pods []struct {
			PodRef struct {
				UID       string `json:"uid"`
				Namespace string `json:"namespace"`
			} `json:"podRef"`
			CPU struct {
				UsageNanoCores *uint64 `json:"usageNanoCores"`
			} `json:"cpu"`
			Memory struct {
				WorkingSetBytes *uint64 `json:"workingSetBytes"`
			} `json:"memory"`
		} `json:"pods"`
	}
	if err := json.Unmarshal(data, &stats); err != nil {
		return err
	}
	for _, p := range stats.Pods {
		if p.PodRef.Namespace != namespace || p.PodRef.UID == "" || p.CPU.UsageNanoCores == nil ||
			p.Memory.WorkingSetBytes == nil {
			continue
		}
		byUID[p.PodRef.UID] = Usage{
			CPU:    float64(*p.CPU.UsageNanoCores) / nanoCoresPerMilliCore,
			Memory: *p.Memory.WorkingSetBytes,
		}
	}
	return nil
}
