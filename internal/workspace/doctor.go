package workspace

import (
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
)

func (w *Workspace) check(diagnostics bool) error {
	tools := []string{"kubectl", "kustomize", "skaffold"}
	probe := exec.Command("docker", "info")
	if w.Backend == "kind" {
		tools = append(tools, "docker", "kind")
	} else {
		tools = append(tools, "container")
		probe = exec.Command("container", "cluster", "list", "--quiet")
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
	var missing []string
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("install missing tools: %s", strings.Join(missing, ", "))
	}
	if err := probe.Run(); err != nil {
		if w.Backend == "kind" {
			return errors.New("start Docker for Kind")
		}
		return errors.New("run container system start")
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(w.Home, &stat); err != nil {
		return err
	}
	fmt.Printf(
		"Runtime: %s  Cluster: %s  Namespace: %s  Free: %.1f GiB\n",
		w.Backend,
		w.Cluster,
		w.Namespace,
		float64(stat.Bavail)*float64(stat.Bsize)/(1<<30),
	)
	if diagnostics {
		fmt.Printf("Host: %s/%s", runtime.GOOS, runtime.GOARCH)
		var memory uint64
		switch runtime.GOOS {
		case "darwin":
			if value, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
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
			fmt.Printf("  RAM: %.1f GiB", float64(memory)/(1<<30))
		}
		fmt.Println()
		for _, preload := range w.Plan.Preload {
			if preload.Platform != "linux/"+runtime.GOARCH {
				fmt.Printf(
					"Check support for %s on this host before launching %s.\n",
					preload.Platform,
					preload.Image["newName"],
				)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(w.ports)) {
			if b := w.ports[key]; b.Requested != b.Local {
				fmt.Printf("%s prefers %d, using host port %d.\n", key, b.Requested, b.Local)
			}
		}
	}
	builds := strings.Join(w.Plan.Build, ", ")
	if builds == "" {
		builds = "published images only"
	}
	addons := strings.Join(append(w.Plan.Addons, w.Plan.Extensions...), ", ")
	if addons == "" {
		addons = "none"
	}
	fmt.Println("Build:", builds)
	fmt.Println("Add-ons:", addons)
	PrintPorts(w.ports)
	return nil
}
