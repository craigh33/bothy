package linked

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace/status"
)

// Health reports the selected deployment independently of optional metrics.
type Health struct {
	Name    string                  `json:"name"`
	Target  config.ExternalWorkload `json:"target"`
	Ready   int                     `json:"ready"`
	Desired int                     `json:"desired"`
	Status  string                  `json:"status"`
	Metrics string                  `json:"metrics,omitempty"`
	Usage   *status.Usage           `json:"usage,omitempty"`
}

// Inspection exposes only reads against the verified deployment.
type Inspection struct {
	Health   Health
	binding  attachment
	commands cluster.Runner
	selector string
}

type deployment struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		UID       string `json:"uid"`
	} `json:"metadata"`
	Spec struct {
		Replicas int `json:"replicas"`
		Selector struct {
			Labels      map[string]string `json:"matchLabels"`
			Expressions []json.RawMessage `json:"matchExpressions"`
		} `json:"selector"`
		Template struct {
			Spec struct {
				Containers []struct {
					Name string `json:"name"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		Ready int `json:"readyReplicas"`
	} `json:"status"`
}

func (l Link) inspect(ctx context.Context, binding attachment) (Inspection, error) {
	info, err := os.Lstat(binding.Kubeconfig)
	if err != nil || !info.Mode().IsRegular() {
		return Inspection{}, errors.New("select a trusted kubeconfig file and attach again")
	}
	data, err := os.ReadFile(binding.Kubeconfig)
	if err != nil {
		return Inspection{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if binding.Digest != "" && binding.Digest != digest {
		return Inspection{}, errors.New("trusted kubeconfig changed, review it and attach again")
	}
	binding.Digest = digest
	r := Inspection{binding: binding, commands: l.w.Commands}
	ref := binding.Target
	cmd := r.command(ctx, "get", "deployment/"+ref.Deployment, "-o", "json", "--request-timeout=8s")
	raw, err := r.commands.Output(cmd)
	if err != nil {
		return Inspection{}, fmt.Errorf("read linked deployment: %w", err)
	}
	var d deployment
	if json.Unmarshal([]byte(raw), &d) != nil || d.Metadata.Name != ref.Deployment ||
		d.Metadata.Namespace != ref.Namespace || d.Metadata.UID == "" {
		return Inspection{}, errors.New("unexpected linked Deployment response")
	}
	if binding.UID != "" && binding.UID != d.Metadata.UID {
		return Inspection{}, errors.New("linked deployment was replaced, review it and attach again")
	}
	r.binding.UID = d.Metadata.UID
	containers := d.Spec.Template.Spec.Containers
	if ref.Container == "" && len(containers) == 1 {
		ref.Container = containers[0].Name
	}
	found := false
	for _, c := range containers {
		if c.Name == ref.Container && c.Name != "" {
			found = true
		}
	}
	if !found || binding.Container != "" && binding.Container != ref.Container {
		return Inspection{}, fmt.Errorf("select a container with external.%s.container", l.name)
	}
	r.binding.Container = ref.Container
	r.Health = Health{Name: l.name, Target: ref, Ready: d.Status.Ready, Desired: d.Spec.Replicas, Status: "Starting"}
	switch {
	case r.Health.Desired == 0:
		r.Health.Status = "ScaledDown"
	case r.Health.Ready >= r.Health.Desired:
		r.Health.Status = "Ready"
	}
	r.selector = d.metricSelector()
	return r, nil
}

// Skip unsupported selectors instead of broadening a metrics query.
func (d *deployment) metricSelector() string {
	if len(d.Spec.Selector.Expressions) != 0 {
		return ""
	}
	labels := d.Spec.Selector.Labels
	var pairs []string
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		pairs = append(pairs, key+"="+labels[key])
	}
	return strings.Join(pairs, ",")
}

func (r *Inspection) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "kubectl")
	cmd.Args = append(cmd.Args, "--kubeconfig", r.binding.Kubeconfig,
		"--context", r.binding.Target.Context, "--namespace", r.binding.Target.Namespace)
	cmd.Args = append(cmd.Args, args...)
	return cmd
}

// Logs streams only the selected container, even for a multi-container pod.
func (r *Inspection) Logs(ctx context.Context, tail int, follow, previous bool) error {
	cmd := r.command(
		ctx,
		"logs",
		"deployment/"+r.binding.Target.Deployment,
		"--container",
		r.binding.Container,
		"--tail="+strconv.Itoa(tail),
		"--follow="+strconv.FormatBool(follow),
		"--previous="+strconv.FormatBool(previous),
	)
	return r.commands.Run(cmd)
}

// Events filters at the API server so other workloads' event text is never requested.
func (r *Inspection) Events(ctx context.Context, warnings bool) error {
	filter := "involvedObject.uid=" + r.binding.UID
	if warnings {
		filter += ",type=Warning"
	}
	return r.commands.Run(r.command(ctx, "get", "events", "--field-selector", filter,
		"--sort-by=.lastTimestamp", "--request-timeout=8s"))
}

// Measure requests only matching pod metrics. Access to node summaries is unnecessary.
func (r *Inspection) Measure(ctx context.Context) {
	r.Health.Metrics, r.Health.Usage = "unavailable", nil
	if r.selector == "" {
		return
	}
	cmd := r.command(
		ctx,
		"top",
		"pod",
		"--containers",
		"--no-headers",
		"--selector",
		r.selector,
		"--request-timeout=5s",
	)
	raw, err := r.commands.Output(cmd)
	if err != nil {
		return
	}
	var usage status.Usage
	var matched bool
	for line := range strings.Lines(raw) {
		fields := strings.Fields(line)
		if len(fields) != 4 || fields[1] != r.binding.Container {
			continue
		}
		cpu, cpuOK := strings.CutSuffix(fields[2], "m")
		mem, memOK := strings.CutSuffix(fields[3], "Mi")
		milli, cpuErr := strconv.ParseUint(cpu, 10, 32)
		mib, memErr := strconv.ParseUint(mem, 10, 32)
		if !cpuOK || !memOK || cpuErr != nil || memErr != nil {
			return
		}
		usage.CPU += float64(milli)
		const bytesPerMiB = 1 << 20
		usage.Memory += mib * bytesPerMiB
		matched = true
	}
	if matched {
		r.Health.Metrics, r.Health.Usage = "available", &usage
	}
}
