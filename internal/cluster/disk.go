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

type object = map[string]any

// RegistryName identifies the shared Apple Container build registry.
const RegistryName = "bothy-dev-registry"

type podInfo struct {
	Metadata struct{ Name, UID string }
	Status   struct {
		ContainerStatuses []struct {
			Name, ContainerID string
			State             struct{ Running *object }
		}
	}
}

func (p podInfo) identity() string {
	for _, v := range p.Status.ContainerStatuses {
		if v.Name == "postgres" && v.State.Running != nil && v.ContainerID != "" && p.Metadata.UID != "" {
			return p.Metadata.UID + ", container " + v.ContainerID
		}
	}
	return ""
}
func deviceWrites(mounts, stats string) (string, int64) {
	device := ""
	for _, line := range strings.Split(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[4] == "/var/lib/postgresql/data" {
			if device != "" && device != fields[2] {
				return "", 0
			}
			device = fields[2]
		}
	}
	for _, line := range strings.Split(stats, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == device {
			for _, v := range fields {
				if strings.HasPrefix(v, "wbytes=") {
					if n, err := strconv.ParseInt(v[7:], 10, 64); err == nil && n >= 0 {
						return device, n
					}
				}
			}
		}
	}
	return "", 0
}

// DiskUsage reports local storage use and the selected workloads’ write activity.
func (s *Target) DiskUsage() {
	fmt.Printf("Local storage for %s (%s)\n", s.Cluster, s.Backend)
	home, _ := os.UserHomeDir()
	root := home
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if s.Backend == "apple" {
		var status struct{ Paths struct{ AppRoot string } }
		var list []struct {
			ID            string
			Configuration struct{ Nodes []struct{ Name string } }
		}
		data, err := exec.CommandContext(ctx, "container", "system", "status", "--format", "json").Output()
		if err != nil || json.Unmarshal(data, &status) != nil {
			status.Paths.AppRoot = ""
		}
		data, err = exec.CommandContext(ctx, "container", "cluster", "list", "--nodes", "--format", "json").Output()
		if err != nil || json.Unmarshal(data, &list) != nil {
			list = nil
		}
		base := status.Paths.AppRoot
		if filepath.IsAbs(base) {
			root = base
		}
		components := map[string]string{
			"Registry cache": filepath.Join(home, "Library/Caches/Bothy/registry"),
			"Build registry": "containers/" + RegistryName,
			"Native builder": "containers/buildkit",
		}
		complete, measured, found := true, false, false
		for _, cluster := range list {
			if cluster.ID == s.Cluster {
				for _, v := range cluster.Configuration.Nodes {
					if v.Name == "" {
						complete = false
						continue
					}
					found = true
					components["Node "+v.Name] = "containers/" + v.Name
				}
			}
		}
		if !found {
			fmt.Println("Selected nodes: unavailable")
			complete = false
		}
		var total int64
		for i, group := range []map[string]string{components, {"Image blobs": "content/blobs", "Image snapshots": "snapshots"}} {
			if i == 1 {
				fmt.Println("Shared Apple image storage (outside the budget)")
			}
			for label, dir := range group {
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
					fmt.Println(label + ": unavailable")
					complete = false
					continue
				}
				measured = true
				total += blocks * 1024
				fmt.Printf("%s: %.2f GB\n", label, float64(blocks*1024)/1e9)
			}
			if i == 0 {
				switch {
				case complete:
					fmt.Printf("Tracked allocation: %.2f GB\n", float64(total)/1e9)
				case measured:
					fmt.Printf(
						"Tracked allocation: unavailable (measured %.2f GB across available components)\n",
						float64(total)/1e9,
					)
				default:
					fmt.Println("Tracked allocation: unavailable")
				}
				switch {
				case total >= 60e9:
					fmt.Println("WARNING: Measured allocation has reached the 60 GB local budget.")
				case !complete:
					fmt.Println("60 GB budget check: incomplete")
				default:
					fmt.Println("60 GB budget check: below threshold")
				}
			}
		}
	} else {
		fmt.Println("Per-cluster host allocation and the 60 GB budget check are unavailable for Kind.")
	}
	var stat syscall.Statfs_t
	if syscall.Statfs(root, &stat) == nil {
		fmt.Printf("Host free on %s: %.2f GB\n", root, float64(stat.Bavail)*float64(stat.Bsize)/1e9)
	}
	fmt.Printf("PostgreSQL data-device writes (%s, %s)\n", s.Context, s.Namespace)
	owner, err := s.contextOwner()
	if err != nil || owner != s.Context {
		fmt.Println("unavailable (could not verify the selected local context)")
		return
	}
	var pods struct{ Items []podInfo }
	data, err := s.Kube("--request-timeout=5s", "get", "pods", "-l", "app=postgres", "--field-selector", "status.phase=Running", "-o", "json").
		Output()
	if err != nil || json.Unmarshal(data, &pods) != nil || len(pods.Items) == 0 {
		fmt.Println("unavailable (no readable running PostgreSQL pod)")
		return
	}
	for _, p := range pods.Items {
		n := p.Metadata.Name
		mounts, _ := s.Kube("--request-timeout=5s", "exec", n, "-c", "postgres", "--", "cat", "/proc/self/mountinfo").Output()
		stats, _ := s.Kube("--request-timeout=5s", "exec", n, "-c", "postgres", "--", "cat", "/sys/fs/cgroup/io.stat").
			Output()
		device, count := deviceWrites(string(mounts), string(stats))
		var after podInfo
		data, err = s.Kube("--request-timeout=5s", "get", "pod", n, "-o", "json").Output()
		if device != "" && p.identity() != "" && err == nil && json.Unmarshal(data, &after) == nil &&
			after.identity() == p.identity() {
			fmt.Printf(
				"%s: %d bytes (%.2f GB) written to device %s at %s\n  Pod UID %s\n",
				n,
				count,
				float64(count)/1e9,
				device,
				time.Now().UTC().Format(time.RFC3339),
				p.identity(),
			)
		} else {
			fmt.Printf("%s: unavailable (container changed or data-device counter unreadable)\n", n)
		}
	}
}
