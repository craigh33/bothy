// Package cluster binds Bothy to a managed or existing Kubernetes cluster and workspace namespace.
package cluster

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"github.com/craigh33/bothy/internal/project/config"
)

const (
	backendKind   = "kind"
	backendApple  = "apple"
	backendDocker = "docker"
)

// Runner executes the scoped commands built by a target.
type Runner interface {
	Run(cmd *exec.Cmd) error
	RunStarted(cmd *exec.Cmd, started func()) error
	Output(cmd *exec.Cmd) (string, error)
}

// Target identifies a single deployment and the paths shared with its child processes.
type Target struct {
	Attempt                          Attempt
	Commands                         Runner
	Root, Dir, Out                   string
	Backend, Cluster, Context        string
	Namespace, Owner, CheckoutID     string
	Registry, Binary                 string
	Kubeconfig, ClusterID, ImageMode string
	Native                           bool
}

// Bind validates the target and sets the process environment for CLI tools and hooks.
func (s *Target) Bind() error {
	if s.Backend != Existing && !regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$").MatchString(s.Cluster) ||
		!config.Name.MatchString(s.Namespace) {
		return errors.New("invalid cluster name or namespace")
	}
	if err := s.bindRuntime(); err != nil {
		return err
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	s.Binary = binary
	if err = os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	backend := backendDocker
	if s.Native {
		backend = backendApple
	}
	for k, v := range map[string]string{
		"KUBECONFIG":       s.Kubeconfig,
		"BOTHY_CLUSTER_ID": s.ClusterID,
		"BOTHY_IMAGE_MODE": s.ImageMode, "BOTHY_CLUSTER_DIR": s.Dir,
		"EXPECTED_K8S_CONTEXT": s.Context, "SELECTED_CLUSTER_NAME": s.Cluster, "KIND_CLUSTER_NAME": s.Cluster,
		"BOTHY_WORKSPACE": s.Owner, "BOTHY_CLUSTER": s.Backend, "BOTHY_IMAGE_BACKEND": backend,
		"BOTHY_LOCAL_REGISTRY": s.Registry, "K8S_NAMESPACE": s.Namespace, "BOTHY_ROOT": s.Root,
		"DEV_SELECTION": filepath.Join(s.Out, "selection.json"),
	} {
		if err = os.Setenv(k, v); err != nil {
			return err
		}
	}
	return nil
}

func (s *Target) bindRuntime() error {
	s.Context = s.Cluster
	switch s.Backend {
	case Existing:
		for _, key := range []string{"HELM_KUBEAPISERVER", "HELM_KUBECONTEXT", "SKAFFOLD_KUBECONFIG", "SKAFFOLD_KUBE_CONTEXT", "SKAFFOLD_DEFAULT_REPO", "SKAFFOLD_PUSH"} {
			if err := os.Unsetenv(key); err != nil {
				return err
			}
		}
		return s.CheckContext(context.Background())
	case backendKind:
		s.Context = "kind-" + s.Cluster
	case backendApple:
		s.Native = true
		if s.Owner == "" {
			switch os.Getenv("APPLE_IMAGE_BACKEND") {
			case backendDocker:
				s.Native = false
			case backendApple, "":
			default:
				return errors.New("invalid Apple image backend")
			}
		}
	default:
		return errors.New("choose a runtime from bothy providers")
	}
	s.Kubeconfig = filepath.Join(s.Dir, s.Backend+"-"+s.Cluster+".kubeconfig")
	port := os.Getenv("APPLE_REGISTRY_PORT")
	if port == "" {
		port = "5526"
	}
	if !regexp.MustCompile("^[0-9]{1,5}$").MatchString(port) {
		return errors.New("invalid Apple registry port")
	}
	s.Registry = "127.0.0.1:" + port

	return nil
}

// Kube builds a kubectl command scoped to the selected context and namespace.
func (s *Target) Kube(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(context.Background(), "kubectl")
	cmd.Args = append(cmd.Args, "--context", s.Context, "-n", s.Namespace)
	cmd.Args = append(cmd.Args, args...)
	return cmd
}
