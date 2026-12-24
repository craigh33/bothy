package cluster

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/command"
)

func (s *Target) contextOwner() (string, error) {
	data, err := command.Output(exec.Command("kubectl", "config", "view", "-o", "json"))
	if err != nil {
		return "", err
	}
	var config struct {
		Contexts []struct {
			Name    string
			Context struct{ Cluster string }
		}
	}
	if err = json.Unmarshal([]byte(data), &config); err != nil {
		return "", err
	}
	for _, v := range config.Contexts {
		if v.Name == s.Context {
			return v.Context.Cluster, nil
		}
	}
	return "", nil
}

// Delete removes the selected local cluster after checking its identity.
func (s *Target) Delete() error {
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if s.Backend == "kind" {
		if owner != "" && owner != s.Context {
			return fmt.Errorf("context %s belongs to %s", s.Context, owner)
		}
		return command.Run(exec.Command("kind", "delete", "cluster", "--name", s.Cluster))
	}
	list, err := command.Output(exec.Command("container", "cluster", "list", "--quiet"))
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(list), s.Cluster) {
		return nil
	}
	cmd := exec.Command("container", "cluster", "delete", "--name", s.Cluster)
	if owner != "" && owner != s.Context {
		dir, err := os.MkdirTemp("", "bothy-kubeconfig-")
		if err != nil {
			return err
		}
		defer func() {
			if err := os.RemoveAll(dir); err != nil {
				fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
			}
		}()
		cmd.Env = append(os.Environ(), "KUBECONFIG="+filepath.Join(dir, "config"))
	}
	return command.Run(cmd)
}

// Verify checks that the selected namespace belongs to this workspace.
func (s *Target) Verify() error {
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if owner != s.Context {
		return fmt.Errorf("cannot verify local context %s", s.Context)
	}
	label, err := command.Output(
		s.Kube("get", "namespace", s.Namespace, "-o", `jsonpath={.metadata.labels.bothy\.dev/workspace}`),
	)
	if err != nil {
		return err
	}
	if s.Owner == "" || label != s.Owner {
		return fmt.Errorf("refusing to modify unowned namespace %s", s.Namespace)
	}
	return nil
}

// Setup creates or reuses the selected cluster and prepares its kubeconfig.
func (s *Target) Setup() error {
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if owner != "" && owner != s.Context {
		return fmt.Errorf("context %s belongs to %s", s.Context, owner)
	}
	if s.Backend == "kind" {
		list, err := command.Output(exec.Command("kind", "get", "clusters"))
		if err != nil {
			return err
		}
		args := []string{"export", "kubeconfig"}
		if !slices.Contains(strings.Fields(list), s.Cluster) {
			config := os.Getenv("KIND_CONFIG")
			if config == "" {
				config = filepath.Join(s.Root, deployments.LocalOverlay, "resources/kind-config.yaml")
			}
			args = []string{"create", "cluster", "--config", config}
		}
		if err = command.Run(
			exec.Command("kind", append(args, "--name", s.Cluster, "--kubeconfig", os.Getenv("KUBECONFIG"))...),
		); err != nil {
			return err
		}
	} else {
		list, err := command.Output(exec.Command("container", "cluster", "list", "--quiet"))
		if err != nil {
			return err
		}
		if !slices.Contains(strings.Fields(list), s.Cluster) {
			memory := os.Getenv("APPLE_CLUSTER_MEMORY")
			if memory == "" {
				memory = "4g"
			}
			if err = command.Run(
				exec.Command("container", "cluster", "create", "--name", s.Cluster, "--memory", memory),
			); err != nil {
				return err
			}
		}
		if err = s.Reclaim(); err != nil {
			return err
		}
		if err = command.Run(
			exec.Command(
				"kubectl",
				"--context",
				s.Context,
				"apply",
				"-k",
				filepath.Join(s.Root, deployments.LocalOverlay, "apple-storage"),
			),
		); err != nil {
			return err
		}
		if err = command.Run(
			exec.Command(
				"kubectl",
				"--context",
				s.Context,
				"-n",
				"local-path-storage",
				"rollout",
				"status",
				"deployment/local-path-provisioner",
				"--timeout=180s",
			),
		); err != nil {
			return err
		}
	}
	if s.Owner == "" {
		if err = os.WriteFile(filepath.Join(s.Dir, "cluster"), []byte(s.Backend+" "+s.Cluster+"\n"), 0600); err != nil {
			return err
		}
	}
	return nil
}

// Nodes lists the nodes of the selected cluster.
func (s *Target) Nodes() ([]string, error) {
	cmd := exec.Command("kind", "get", "nodes", "--name", s.Cluster)
	if s.Backend == "apple" {
		cmd = s.Kube("get", "nodes", "-o", `jsonpath={range .items[*]}{.metadata.name}{"\n"}{end}`)
	}
	data, err := command.Output(cmd)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, fmt.Errorf("no nodes for %s", s.Context)
	}
	return strings.Fields(data), nil
}

// Node builds a command to execute inside a cluster node.
func (s *Target) Node(node string, args ...string) *exec.Cmd {
	runtime := "docker"
	if s.Backend == "apple" {
		runtime = "container"
	}
	return exec.Command(runtime, append([]string{"exec", node}, args...)...)
}

// ReclaimNode flushes deleted blocks and releases unused Apple Container storage.
func ReclaimNode(node string) {
	for _, cmd := range []*exec.Cmd{exec.Command("container", "exec", node, "sync", "-f", "/"), exec.Command("container", "clean", node)} {
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Could not reclaim space on %s: %v\n", node, err)
		}
	}
}

// Reclaim checks node health and reclaims disk space on Apple Container.
func (s *Target) Reclaim() error {
	if s.Backend != "apple" {
		return nil
	}
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if owner != s.Context {
		return errors.New("could not verify Apple cluster context")
	}
	nodes, err := s.Nodes()
	if err != nil {
		return err
	}
	for _, n := range nodes {
		opts, err := command.Output(s.Node(n, "findmnt", "-no", "OPTIONS", "/"))
		if err != nil {
			return err
		}
		if slices.Contains(strings.Split(opts, ","), "ro") || strings.Contains(opts, "emergency_ro") {
			return fmt.Errorf("%s: node filesystem needs repair", n)
		}
		changed := false
		for _, unit := range []string{"bothy-trim.timer", "bothy-trim.service"} {
			path := "/etc/systemd/system/" + unit
			if s.Node(n, "test", "-f", path).Run() != nil {
				continue
			}
			args := []string{"systemctl", "stop", unit}
			if strings.HasSuffix(unit, "timer") {
				args = []string{"systemctl", "disable", "--now", unit}
			}
			if err = command.Run(s.Node(n, args...)); err != nil {
				return err
			}
			if err = command.Run(s.Node(n, "rm", "-f", path)); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			if err = command.Run(s.Node(n, "systemctl", "daemon-reload")); err != nil {
				return err
			}
		}
		const path = "/var/lib/kubelet/config.yaml"
		data, err := s.Node(n, "cat", path).Output()
		if err != nil {
			return err
		}
		age := regexp.MustCompile("(?m)^imageMaximumGCAge:.*$")
		if line := string(
			age.Find(data),
		); line == "" || line == "imageMaximumGCAge: 0s" ||
			line == "imageMaximumGCAge: 0h0m0s" {
			if line == "" {
				data = append(data, "\nimageMaximumGCAge: 24h\n"...)
			} else {
				data = age.ReplaceAllLiteral(data, []byte("imageMaximumGCAge: 24h"))
			}
			cmd := exec.Command("container", "exec", "-i", n, "tee", path)
			cmd.Stdin = bytes.NewReader(data)
			if _, err = command.Output(cmd); err != nil {
				return err
			}
			if err = command.Run(s.Node(n, "systemctl", "restart", "kubelet")); err != nil {
				return err
			}
		}
		ReclaimNode(n)
	}
	return nil
}
