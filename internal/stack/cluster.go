package stack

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
)

func (s *Stack) contextOwner() (string, error) {
	data, err := output(exec.Command("kubectl", "config", "view", "-o", "json"))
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

func (s *Stack) Delete() error {
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if s.Backend == "kind" {
		if owner != "" && owner != s.Context {
			return fmt.Errorf("context %s belongs to %s", s.Context, owner)
		}
		return Run(exec.Command("kind", "delete", "cluster", "--name", s.Cluster))
	}
	list, err := output(exec.Command("container", "cluster", "list", "--quiet"))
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
		defer os.RemoveAll(dir)
		cmd.Env = append(os.Environ(), "KUBECONFIG="+filepath.Join(dir, "config"))
	}
	return Run(cmd)
}

func (s *Stack) Verify() error {
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if owner != s.Context {
		return fmt.Errorf("cannot verify local context %s", s.Context)
	}
	label, err := output(s.Kube("get", "namespace", s.Namespace, "-o", `jsonpath={.metadata.labels.bothy\.dev/workspace}`))
	if err != nil {
		return err
	}
	if s.Owner == "" || label != s.Owner {
		return fmt.Errorf("refusing to modify unowned namespace %s", s.Namespace)
	}
	return nil
}

func (s *Stack) Setup() error {
	owner, err := s.contextOwner()
	if err != nil {
		return err
	}
	if owner != "" && owner != s.Context {
		return fmt.Errorf("context %s belongs to %s", s.Context, owner)
	}
	if s.Backend == "kind" {
		list, err := output(exec.Command("kind", "get", "clusters"))
		if err != nil {
			return err
		}
		args := []string{"export", "kubeconfig"}
		if !slices.Contains(strings.Fields(list), s.Cluster) {
			config := os.Getenv("KIND_CONFIG")
			if config == "" {
				config = filepath.Join(s.Root, local, "resources/kind-config.yaml")
			}
			args = []string{"create", "cluster", "--config", config}
		}
		if err = Run(exec.Command("kind", append(args, "--name", s.Cluster, "--kubeconfig", os.Getenv("KUBECONFIG"))...)); err != nil {
			return err
		}
	} else {
		list, err := output(exec.Command("container", "cluster", "list", "--quiet"))
		if err != nil {
			return err
		}
		if !slices.Contains(strings.Fields(list), s.Cluster) {
			memory := os.Getenv("APPLE_CLUSTER_MEMORY")
			if memory == "" {
				memory = "4g"
			}
			if err = Run(exec.Command("container", "cluster", "create", "--name", s.Cluster, "--memory", memory)); err != nil {
				return err
			}
		}
		if err = s.Reclaim(); err != nil {
			return err
		}
		if err = Run(exec.Command("kubectl", "--context", s.Context, "apply", "-k", filepath.Join(s.Root, local, "apple-storage"))); err != nil {
			return err
		}
		if err = Run(exec.Command("kubectl", "--context", s.Context, "-n", "local-path-storage", "rollout", "status", "deployment/local-path-provisioner", "--timeout=180s")); err != nil {
			return err
		}
	}
	if s.Owner == "" {
		if err = os.WriteFile(filepath.Join(s.Dir, "cluster"), []byte(s.Backend+" "+s.Cluster+"\n"), 0600); err != nil {
			return err
		}
	}
	if err = s.Addon("namespace"); err != nil {
		return err
	}
	for _, name := range append(s.Plan.Addons, s.Plan.Extensions...) {
		if err = s.Addon(name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stack) nodes() ([]string, error) {
	cmd := exec.Command("kind", "get", "nodes", "--name", s.Cluster)
	if s.Backend == "apple" {
		cmd = s.Kube("get", "nodes", "-o", `jsonpath={range .items[*]}{.metadata.name}{"\n"}{end}`)
	}
	data, err := output(cmd)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, fmt.Errorf("no nodes for %s", s.Context)
	}
	return strings.Fields(data), nil
}

func (s *Stack) node(node string, args ...string) *exec.Cmd {
	runtime := "docker"
	if s.Backend == "apple" {
		runtime = "container"
	}
	return exec.Command(runtime, append([]string{"exec", node}, args...)...)
}

func reclaim(node string) {
	for _, cmd := range []*exec.Cmd{exec.Command("container", "exec", node, "sync", "-f", "/"), exec.Command("container", "clean", node)} {
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Could not reclaim space on %s: %v\n", node, err)
		}
	}
}

func (s *Stack) Reclaim() error {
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
	nodes, err := s.nodes()
	if err != nil {
		return err
	}
	for _, n := range nodes {
		opts, err := output(s.node(n, "findmnt", "-no", "OPTIONS", "/"))
		if err != nil {
			return err
		}
		if slices.Contains(strings.Split(opts, ","), "ro") || strings.Contains(opts, "emergency_ro") {
			return fmt.Errorf("%s: node filesystem needs repair", n)
		}
		changed := false
		for _, unit := range []string{"bothy-trim.timer", "bothy-trim.service"} {
			path := "/etc/systemd/system/" + unit
			if s.node(n, "test", "-f", path).Run() != nil {
				continue
			}
			args := []string{"systemctl", "stop", unit}
			if strings.HasSuffix(unit, "timer") {
				args = []string{"systemctl", "disable", "--now", unit}
			}
			if err = Run(s.node(n, args...)); err != nil {
				return err
			}
			if err = Run(s.node(n, "rm", "-f", path)); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			if err = Run(s.node(n, "systemctl", "daemon-reload")); err != nil {
				return err
			}
		}
		const path = "/var/lib/kubelet/config.yaml"
		data, err := s.node(n, "cat", path).Output()
		if err != nil {
			return err
		}
		age := regexp.MustCompile("(?m)^imageMaximumGCAge:.*$")
		if line := string(age.Find(data)); line == "" || line == "imageMaximumGCAge: 0s" || line == "imageMaximumGCAge: 0h0m0s" {
			if line == "" {
				data = append(data, "\nimageMaximumGCAge: 24h\n"...)
			} else {
				data = age.ReplaceAllLiteral(data, []byte("imageMaximumGCAge: 24h"))
			}
			cmd := exec.Command("container", "exec", "-i", n, "tee", path)
			cmd.Stdin = bytes.NewReader(data)
			if _, err = output(cmd); err != nil {
				return err
			}
			if err = Run(s.node(n, "systemctl", "restart", "kubelet")); err != nil {
				return err
			}
		}
		reclaim(n)
	}
	return nil
}
