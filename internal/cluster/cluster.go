package cluster

import (
	"bytes"
	"context"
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
	data, err := command.Output(exec.CommandContext(context.Background(), "kubectl", "config", "view", "-o", "json"))
	if err != nil {
		return "", err
	}
	var config struct {
		Contexts []struct {
			Name    string `json:"name"`
			Context struct {
				Cluster string `json:"cluster"`
			} `json:"context"`
		} `json:"contexts"`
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
	if s.Backend == backendKind {
		if owner != "" && owner != s.Context {
			return fmt.Errorf("context %s belongs to %s", s.Context, owner)
		}
		cmd := exec.CommandContext(context.Background(), backendKind, "delete", "cluster")
		cmd.Args = append(cmd.Args, "--name", s.Cluster)
		return command.Run(cmd)
	}
	list, err := command.Output(exec.CommandContext(context.Background(), "container", "cluster", "list", "--quiet"))
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(list), s.Cluster) {
		return nil
	}
	cmd := exec.CommandContext(context.Background(), "container", "cluster", "delete")
	cmd.Args = append(cmd.Args, "--name", s.Cluster)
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
	ctx := context.Background()
	if s.Backend == backendKind {
		err = s.setupKind(ctx)
	} else {
		err = s.setupApple(ctx)
	}
	if err != nil {
		return err
	}
	if s.Owner == "" {
		return os.WriteFile(filepath.Join(s.Dir, "cluster"), []byte(s.Backend+" "+s.Cluster+"\n"), 0600)
	}
	return nil
}

func (s *Target) setupKind(ctx context.Context) error {
	list, err := command.Output(exec.CommandContext(ctx, backendKind, "get", "clusters"))
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	if slices.Contains(strings.Fields(list), s.Cluster) {
		cmd = exec.CommandContext(ctx, backendKind, "export", "kubeconfig")
	} else {
		config := os.Getenv("KIND_CONFIG")
		if config == "" {
			config = filepath.Join(s.Root, deployments.LocalOverlay, "resources/kind-config.yaml")
		}
		cmd = exec.CommandContext(ctx, backendKind, "create", "cluster")
		cmd.Args = append(cmd.Args, "--config", config)
	}
	cmd.Args = append(cmd.Args, "--name", s.Cluster, "--kubeconfig", os.Getenv("KUBECONFIG"))
	return command.Run(cmd)
}

func (s *Target) setupApple(ctx context.Context) error {
	list, err := command.Output(exec.CommandContext(ctx, "container", "cluster", "list", "--quiet"))
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(list), s.Cluster) {
		memory := os.Getenv("APPLE_CLUSTER_MEMORY")
		if memory == "" {
			memory = "4g"
		}
		create := exec.CommandContext(ctx, "container", "cluster", "create")
		create.Args = append(create.Args, "--name", s.Cluster, "--memory", memory)
		if err = command.Run(create); err != nil {
			return err
		}
	}
	if err = s.Reclaim(); err != nil {
		return err
	}
	storage := filepath.Join(s.Root, deployments.LocalOverlay, "apple-storage")
	apply := exec.CommandContext(ctx, "kubectl")
	apply.Args = append(apply.Args, "--context", s.Context, "apply", "-k", storage)
	if err = command.Run(apply); err != nil {
		return err
	}
	rollout := exec.CommandContext(ctx, "kubectl")
	rollout.Args = append(rollout.Args, "--context", s.Context, "-n", "local-path-storage",
		"rollout", "status", "deployment/local-path-provisioner", "--timeout=180s")
	return command.Run(rollout)
}

// Nodes lists the nodes of the selected cluster.
func (s *Target) Nodes() ([]string, error) {
	var cmd *exec.Cmd
	if s.Backend == backendApple {
		cmd = s.Kube("get", "nodes", "-o", `jsonpath={range .items[*]}{.metadata.name}{"\n"}{end}`)
	} else {
		cmd = exec.CommandContext(context.Background(), backendKind, "get", "nodes")
		cmd.Args = append(cmd.Args, "--name", s.Cluster)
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
	var cmd *exec.Cmd
	if s.Backend == backendApple {
		cmd = exec.CommandContext(context.Background(), "container", "exec", node)
	} else {
		cmd = exec.CommandContext(context.Background(), backendDocker, "exec", node)
	}
	cmd.Args = append(cmd.Args, args...)
	return cmd
}

// ReclaimNode flushes deleted blocks and releases unused Apple Container storage.
func ReclaimNode(node string) {
	ctx := context.Background()
	for _, cmd := range []*exec.Cmd{
		exec.CommandContext(ctx, "container", "exec", node, "sync", "-f", "/"),
		exec.CommandContext(ctx, "container", "clean", node),
	} {
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Could not reclaim space on %s: %v\n", node, err)
		}
	}
}

// Reclaim checks node health and reclaims disk space on Apple Container.
func (s *Target) Reclaim() error {
	if s.Backend != backendApple {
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
		if err = s.removeTrimUnits(n); err != nil {
			return err
		}
		if err = s.configureImageGC(n); err != nil {
			return err
		}
		ReclaimNode(n)
	}
	return nil
}

func (s *Target) removeTrimUnits(n string) error {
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
		if err := command.Run(s.Node(n, args...)); err != nil {
			return err
		}
		if err := command.Run(s.Node(n, "rm", "-f", path)); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		return command.Run(s.Node(n, "systemctl", "daemon-reload"))
	}
	return nil
}

func (s *Target) configureImageGC(n string) error {
	const path = "/var/lib/kubelet/config.yaml"
	data, err := s.Node(n, "cat", path).Output()
	if err != nil {
		return err
	}
	age := regexp.MustCompile("(?m)^imageMaximumGCAge:.*$")
	switch string(age.Find(data)) {
	case "":
		data = append(data, "\nimageMaximumGCAge: 24h\n"...)
	case "imageMaximumGCAge: 0s", "imageMaximumGCAge: 0h0m0s":
		data = age.ReplaceAllLiteral(data, []byte("imageMaximumGCAge: 24h"))
	default:
		return nil
	}
	cmd := exec.CommandContext(context.Background(), "container", "exec", "-i", n, "tee", path)
	cmd.Stdin = bytes.NewReader(data)
	if _, err = command.Output(cmd); err != nil {
		return err
	}
	return command.Run(s.Node(n, "systemctl", "restart", "kubelet"))
}
