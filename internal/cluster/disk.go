package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RegistryName identifies the shared Apple Container build registry.
const RegistryName = "bothy-dev-registry"

const (
	kibibyte    = 1024
	gigabyte    = 1e9
	localBudget = 60 * gigabyte
)

type podInfo struct {
	Metadata struct {
		Name string `json:"name"`
		UID  string `json:"uid"`
	} `json:"metadata"`
	Status struct {
		ContainerStatuses []struct {
			Name        string `json:"name"`
			ContainerID string `json:"containerID"`
			State       struct {
				Running *struct{} `json:"running"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

func (p podInfo) identity() string {
	for _, v := range p.Status.ContainerStatuses {
		if v.Name == "postgres" && v.State.Running != nil && v.ContainerID != "" && p.Metadata.UID != "" {
			return p.Metadata.UID + ", container " + v.ContainerID
		}
	}
	return ""
}

func dataDevice(mounts string) string {
	device := ""
	for _, line := range strings.Split(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[4] == "/var/lib/postgresql/data" {
			if device != "" && device != fields[2] {
				return ""
			}
			device = fields[2]
		}
	}
	return device
}

func deviceWrites(mounts, stats string) (string, int64) {
	device := dataDevice(mounts)
	for _, line := range strings.Split(stats, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != device {
			continue
		}
		for _, v := range fields {
			raw, ok := strings.CutPrefix(v, "wbytes=")
			if !ok {
				continue
			}
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
				return device, n
			}
		}
	}
	return "", 0
}

// DiskUsage reports local storage use and the selected workloads’ write activity.
func (s *Target) DiskUsage() {
	fmt.Fprintf(os.Stdout, "Local storage for %s (%s)\n", s.Cluster, s.Backend)
	root, _ := os.UserHomeDir()
	if s.Backend == backendApple {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if base := s.appleDiskUsage(ctx, root); filepath.IsAbs(base) {
			root = base
		}
	} else {
		fmt.Fprintln(os.Stdout, "Per-cluster host allocation and the 60 GB budget check are unavailable for Kind.")
	}
	var stat syscall.Statfs_t
	if syscall.Statfs(root, &stat) == nil {
		fmt.Fprintf(os.Stdout, "Host free on %s: %.2f GB\n", root, float64(stat.Bavail)*float64(stat.Bsize)/gigabyte)
	}
	s.postgresWrites()
}

func (s *Target) appleDiskUsage(ctx context.Context, home string) string {
	var status struct {
		Paths struct {
			AppRoot string `json:"appRoot"`
		} `json:"paths"`
	}
	data, err := exec.CommandContext(ctx, "container", "system", "status", "--format", "json").Output()
	if err != nil || json.Unmarshal(data, &status) != nil {
		status.Paths.AppRoot = ""
	}
	base := status.Paths.AppRoot
	components := map[string]string{
		"Registry cache": filepath.Join(home, "Library/Caches/Bothy/registry"),
		"Build registry": "containers/" + RegistryName,
		"Native builder": "containers/buildkit",
	}
	nodesComplete := s.nodeStorage(ctx, components)
	usage := measureStorage(ctx, base, components)
	usage.reportBudget(nodesComplete)
	fmt.Fprintln(os.Stdout, "Shared Apple image storage (outside the budget)")
	measureStorage(ctx, base, map[string]string{"Image blobs": "content/blobs", "Image snapshots": "snapshots"})
	return base
}

func (s *Target) nodeStorage(ctx context.Context, components map[string]string) bool {
	var list []struct {
		ID            string `json:"id"`
		Configuration struct {
			Nodes []struct {
				Name string `json:"name"`
			} `json:"nodes"`
		} `json:"configuration"`
	}
	data, err := exec.CommandContext(ctx, "container", "cluster", "list", "--nodes", "--format", "json").Output()
	if err != nil || json.Unmarshal(data, &list) != nil {
		list = nil
	}
	complete, found := true, false
	for _, cluster := range list {
		if cluster.ID != s.Cluster {
			continue
		}
		for _, v := range cluster.Configuration.Nodes {
			if v.Name == "" {
				complete = false
				continue
			}
			found = true
			components["Node "+v.Name] = "containers/" + v.Name
		}
	}
	if !found {
		fmt.Fprintln(os.Stdout, "Selected nodes: unavailable")
	}
	return complete && found
}

type allocation struct {
	bytes              int64
	measured, complete bool
}

func measureStorage(ctx context.Context, base string, components map[string]string) allocation {
	usage := allocation{complete: true}
	for label, dir := range components {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(base, dir)
		}
		blocks := int64(-1)
		if filepath.IsAbs(dir) {
			if raw, err := exec.CommandContext(ctx, "du", "-sk", dir).Output(); err == nil {
				if _, err := fmt.Sscan(string(raw), &blocks); err != nil {
					blocks = -1
				}
			}
		}
		if blocks < 0 {
			fmt.Fprintln(os.Stdout, label+": unavailable")
			usage.complete = false
			continue
		}
		usage.measured = true
		usage.bytes += blocks * kibibyte
		fmt.Fprintf(os.Stdout, "%s: %.2f GB\n", label, float64(blocks*kibibyte)/gigabyte)
	}
	return usage
}

func (a allocation) reportBudget(nodesComplete bool) {
	complete := a.complete && nodesComplete
	switch {
	case complete:
		fmt.Fprintf(os.Stdout, "Tracked allocation: %.2f GB\n", float64(a.bytes)/gigabyte)
	case a.measured:
		fmt.Fprintf(
			os.Stdout,
			"Tracked allocation: unavailable (measured %.2f GB across available components)\n",
			float64(a.bytes)/gigabyte,
		)
	default:
		fmt.Fprintln(os.Stdout, "Tracked allocation: unavailable")
	}
	switch {
	case a.bytes >= localBudget:
		fmt.Fprintln(os.Stdout, "WARNING: Measured allocation has reached the 60 GB local budget.")
	case !complete:
		fmt.Fprintln(os.Stdout, "60 GB budget check: incomplete")
	default:
		fmt.Fprintln(os.Stdout, "60 GB budget check: below threshold")
	}
}

func (s *Target) postgresWrites() {
	fmt.Fprintf(os.Stdout, "PostgreSQL data-device writes (%s, %s)\n", s.Context, s.Namespace)
	owner, err := s.contextOwner()
	if err != nil || owner != s.Context {
		fmt.Fprintln(os.Stdout, "unavailable (could not verify the selected local context)")
		return
	}
	var pods struct {
		Items []podInfo `json:"items"`
	}
	data, err := s.Kube("--request-timeout=5s", "get", "pods", "-l", "app=postgres", "--field-selector", "status.phase=Running", "-o", "json").
		Output()
	if err != nil || json.Unmarshal(data, &pods) != nil || len(pods.Items) == 0 {
		fmt.Fprintln(os.Stdout, "unavailable (no readable running PostgreSQL pod)")
		return
	}
	for _, p := range pods.Items {
		n := p.Metadata.Name
		mounts, _ := s.Kube("--request-timeout=5s", "exec", n, "-c", "postgres", "--", "cat", "/proc/self/mountinfo").
			Output()
		stats, _ := s.Kube("--request-timeout=5s", "exec", n, "-c", "postgres", "--", "cat", "/sys/fs/cgroup/io.stat").
			Output()
		device, count := deviceWrites(string(mounts), string(stats))
		var after podInfo
		data, err = s.Kube("--request-timeout=5s", "get", "pod", n, "-o", "json").Output()
		if device != "" && p.identity() != "" && err == nil && json.Unmarshal(data, &after) == nil &&
			after.identity() == p.identity() {
			fmt.Fprintf(os.Stdout,
				"%s: %d bytes (%.2f GB) written to device %s at %s\n  Pod UID %s\n",
				n,
				count,
				float64(count)/gigabyte,
				device,
				time.Now().UTC().Format(time.RFC3339),
				p.identity(),
			)
		} else {
			fmt.Fprintf(os.Stdout, "%s: unavailable (container changed or data-device counter unreadable)\n", n)
		}
	}
}
