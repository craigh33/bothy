package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/craigh33/bothy/deployments"
)

func (s *Target) contextOwner() (string, error) {
	if s.Backend == Existing {
		if err := s.CheckContext(context.Background()); err != nil {
			return "", err
		}
		return s.Context, nil
	}
	data, err := s.Commands.Output(exec.CommandContext(context.Background(), "kubectl", "config", "view", "-o", "json"))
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
	if s.Backend != backendApple && s.Backend != backendKind {
		return errors.New("refusing to delete an unmanaged cluster")
	}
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
		return s.Commands.Run(cmd)
	}
	list, err := s.Commands.Output(exec.CommandContext(context.Background(), "container", "cluster", "list", "--quiet"))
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
	return s.Commands.Run(cmd)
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
	if s.Attempt.ID != "" {
		return s.verifyAttempt()
	}
	label, err := s.Commands.Output(
		s.Kube(
			"get",
			"namespace",
			s.Namespace,
			"-o",
			`jsonpath={.metadata.labels.bothy\.dev/workspace}{.metadata.labels.bothy\.dev/run}`,
		),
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
	if s.Backend == Existing {
		return s.CheckContext(context.Background())
	}
	if s.Backend != backendApple && s.Backend != backendKind {
		return errors.New("unsupported cluster runtime")
	}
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
	list, err := s.Commands.Output(exec.CommandContext(ctx, backendKind, "get", "clusters"))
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
	return s.Commands.Run(cmd)
}

func (s *Target) setupApple(ctx context.Context) error {
	list, err := s.Commands.Output(exec.CommandContext(ctx, "container", "cluster", "list", "--quiet"))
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
		if err = s.Commands.Run(create); err != nil {
			return err
		}
	}
	if err = s.Reclaim(); err != nil {
		return err
	}
	storage := filepath.Join(s.Root, deployments.LocalOverlay, "apple-storage")
	apply := exec.CommandContext(ctx, "kubectl")
	apply.Args = append(apply.Args, "--context", s.Context, "apply", "-k", storage)
	if err = s.Commands.Run(apply); err != nil {
		return err
	}
	rollout := exec.CommandContext(ctx, "kubectl")
	rollout.Args = append(rollout.Args, "--context", s.Context, "-n", "local-path-storage",
		"rollout", "status", "deployment/local-path-provisioner", "--timeout=180s")
	return s.Commands.Run(rollout)
}

// Nodes lists the nodes of the selected cluster.
func (s *Target) Nodes() ([]string, error) {
	if s.Backend == Existing {
		return nil, errors.New("bothy does not manage nodes on existing clusters")
	}
	var cmd *exec.Cmd
	if s.Backend == backendApple {
		cmd = s.Kube("get", "nodes", "-o", `jsonpath={range .items[*]}{.metadata.name}{"\n"}{end}`)
	} else {
		cmd = exec.CommandContext(context.Background(), backendKind, "get", "nodes")
		cmd.Args = append(cmd.Args, "--name", s.Cluster)
	}
	data, err := s.Commands.Output(cmd)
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
func (s *Target) ReclaimNode(node string) {
	if s.Backend != backendApple {
		return
	}
	ctx := context.Background()
	for _, cmd := range []*exec.Cmd{
		exec.CommandContext(ctx, "container", "exec", node, "sync", "-f", "/"),
		exec.CommandContext(ctx, "container", "clean", node),
	} {
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
		if err := s.Commands.Run(cmd); err != nil {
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
		opts, err := s.Commands.Output(s.Node(n, "findmnt", "-no", "OPTIONS", "/"))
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
		s.ReclaimNode(n)
	}
	return nil
}

func (s *Target) removeTrimUnits(n string) error {
	changed := false
	for _, unit := range []string{"bothy-trim.timer", "bothy-trim.service"} {
		path := "/etc/systemd/system/" + unit
		check := s.Node(n, "test", "-f", path)
		check.Stdout, check.Stderr = io.Discard, io.Discard
		if s.Commands.Run(check) != nil {
			continue
		}
		args := []string{"systemctl", "stop", unit}
		if strings.HasSuffix(unit, "timer") {
			args = []string{"systemctl", "disable", "--now", unit}
		}
		if err := s.Commands.Run(s.Node(n, args...)); err != nil {
			return err
		}
		if err := s.Commands.Run(s.Node(n, "rm", "-f", path)); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		return s.Commands.Run(s.Node(n, "systemctl", "daemon-reload"))
	}
	return nil
}

func (s *Target) configureImageGC(n string) error {
	const path = "/var/lib/kubelet/config.yaml"
	var config bytes.Buffer
	read := s.Node(n, "cat", path)
	read.Stdout, read.Stderr = &config, io.Discard
	if err := s.Commands.Run(read); err != nil {
		return err
	}
	data := config.Bytes()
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
	if _, err := s.Commands.Output(cmd); err != nil {
		return err
	}
	return s.Commands.Run(s.Node(n, "systemctl", "restart", "kubelet"))
}
