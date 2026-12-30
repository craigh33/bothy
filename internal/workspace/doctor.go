package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

func (w *Workspace) check(diagnostics bool) error {
	if err := w.checkTools(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	if w.Backend == cluster.Existing && diagnostics {
		cmd := exec.CommandContext(ctx, "kubectl", "version", "--request-timeout=10s")
		cmd.Args = append(cmd.Args, "--context", w.Context)
		if _, err := w.Commands.Output(cmd); err != nil {
			return fmt.Errorf("reach Kubernetes context %q: %w", w.Context, err)
		}
	}
	if w.Backend == kindBackend || w.Backend == cluster.Existing && len(w.Plan.Build) > 0 {
		if _, err := w.Commands.Output(exec.CommandContext(ctx, "docker", "info")); err != nil {
			return fmt.Errorf("start Docker for %s", w.Provider)
		}
	} else if w.Backend == "apple" && !appleAvailable(ctx) {
		return errors.New("run container system start")
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(w.Home, &stat); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout,
		"Runtime: %s  Cluster: %s  Namespace: %s  Free: %.1f GiB\n",
		w.Provider,
		w.Cluster,
		w.Namespace,
		float64(stat.Bavail)*float64(stat.Bsize)/(1<<30),
	)
	if diagnostics {
		w.printDiagnostics(ctx)
	}
	builds := strings.Join(w.Plan.Build, ", ")
	if builds == "" {
		builds = "published images only"
	}
	addons := strings.Join(append(w.Plan.Addons, w.Plan.Extensions...), ", ")
	if addons == "" {
		addons = "none"
	}
	fmt.Fprintln(os.Stdout, "Build:", builds)
	fmt.Fprintln(os.Stdout, "Add-ons:", addons)
	PrintPorts(w.ports)
	return nil
}

func (w *Workspace) requiredTools() []string {
	tools := []string{"kubectl", "kustomize", "skaffold"}
	switch w.Backend {
	case cluster.Existing:
		if len(w.Plan.Build) == 0 {
			break
		}
		tools = append(tools, "docker")
		if w.ImageMode == cluster.ImageMinikube {
			tools = append(tools, cluster.ImageMinikube)
		}
	case autoRuntime:
		// Runtime-specific tools depend on the Apple Container probe.
	case kindBackend:
		tools = append(tools, "docker", kindBackend)
	default:
		tools = append(tools, "container")
	}
	if slices.Contains(w.Plan.Addons, "aws-services") {
		tools = append(tools, "aws")
	}
	if slices.Contains(w.Plan.Addons, "secrets") {
		tools = append(tools, "kubeseal")
	}
	for _, f := range w.Plan.Functions {
		if a := f.Artifact; a != nil {
			if a.GitHub != "" {
				tools = append(tools, "gh")
			}
			if a.GitLab != "" {
				tools = append(tools, "glab")
			}
		}
	}
	return tools
}

func missingTools(tools []string) []string {
	missing := []string{}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	return missing
}

func (w *Workspace) checkTools() error {
	if missing := missingTools(w.requiredTools()); len(missing) > 0 {
		return fmt.Errorf("install missing tools: %s", strings.Join(missing, ", "))
	}
	return nil
}

func (w *Workspace) printDiagnostics(ctx context.Context) {
	fmt.Fprintf(os.Stdout, "Host: %s/%s", runtime.GOOS, runtime.GOARCH)
	var memory uint64
	switch runtime.GOOS {
	case macOS:
		if value, err := exec.CommandContext(ctx, "sysctl", "-n", "hw.memsize").Output(); err == nil {
			memory, _ = strconv.ParseUint(strings.TrimSpace(string(value)), 10, 64)
		}
	case "linux":
		if info, err := os.ReadFile("/proc/meminfo"); err == nil {
			if n, _ := fmt.Sscanf(string(info), "MemTotal: %d kB", &memory); n == 1 {
				memory *= 1024
			}
		}
	}
	if memory > 0 {
		fmt.Fprintf(os.Stdout, "  RAM: %.1f GiB", float64(memory)/(1<<30))
	}
	fmt.Fprintln(os.Stdout)
	for _, preload := range w.Plan.Preload {
		if preload.Platform != "linux/"+runtime.GOARCH {
			fmt.Fprintf(os.Stdout,
				"Check support for %s on this host before launching %s.\n",
				preload.Platform,
				preload.Image["newName"],
			)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(w.ports)) {
		if b := w.ports[key]; b.Requested != b.Local {
			fmt.Fprintf(os.Stdout, "%s prefers %d, using host port %d.\n", key, b.Requested, b.Local)
		}
	}
}
