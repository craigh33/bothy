package cluster

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Existing is the backend for user-managed Kubernetes contexts.
const Existing = "kubeconfig"

// Image transport for builds targeting an existing cluster.
const (
	ImageLocal    = "local"
	ImageMinikube = "minikube"
	ImageRegistry = "registry"
)

// Provider describes a runtime that can host a Bothy workspace.
type Provider struct {
	Name        string `json:"name"`
	Managed     bool   `json:"managed"`
	Context     string `json:"context,omitempty"`
	ImageMode   string `json:"imageMode,omitempty"`
	Description string `json:"description"`
}

// Providers lists supported runtimes without probing a user's machine.
func Providers() []Provider {
	return []Provider{
		{Name: backendKind, Managed: true, Description: "Kind on Docker"},
		{Name: backendApple, Managed: true, Description: "Apple Container"},
		{
			Name:        "docker-desktop",
			Context:     "docker-desktop",
			ImageMode:   ImageLocal,
			Description: "Docker Desktop Kubernetes",
		},
		{Name: "orbstack", Context: "orbstack", ImageMode: ImageLocal, Description: "OrbStack Kubernetes"},
		{Name: ImageMinikube, Context: ImageMinikube, ImageMode: ImageMinikube, Description: "Minikube profile"},
		{Name: Existing, Description: "Any named Kubernetes context"},
	}
}

// Options selects a runtime for a single command. Registry pushes are opt-in per launch.
type Options struct {
	Attempt    string `json:"attempt,omitempty"`
	Runtime    string `json:"runtime,omitempty"`
	Cluster    string `json:"cluster,omitempty"`
	Context    string `json:"context,omitempty"`
	Kubeconfig string `json:"kubeconfig,omitempty"`
	Registry   string `json:"registry,omitempty"`
}

// ExistingConfig resolves kubectl's file list relative to the invoking directory.
func ExistingConfig(path string) (string, error) {
	if path == "" {
		path = os.Getenv("KUBECONFIG")
	}
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, ".kube", "config")
	}
	var files []string
	for _, f := range filepath.SplitList(path) {
		if f == "" {
			continue
		}
		absolute, err := filepath.Abs(f)
		if err != nil {
			return "", err
		}
		files = append(files, absolute)
	}
	if len(files) == 0 {
		return "", errors.New("provide a kubeconfig file")
	}
	return strings.Join(files, string(os.PathListSeparator)), nil
}

// UseContext selects the external target without touching kubectl's current context.
func (s *Target) UseContext(provider Provider, o Options) error {
	if o.Cluster != "" {
		return errors.New("--cluster names a managed cluster, use --context for existing Kubernetes")
	}
	if strings.TrimSpace(o.Context) == "" || strings.HasPrefix(o.Context, "-") ||
		strings.IndexFunc(o.Context, unicode.IsControl) >= 0 {
		return errors.New("provide a named Kubernetes context with --context")
	}
	if provider.ImageMode == ImageMinikube &&
		!regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`).MatchString(o.Context) {
		return errors.New("the Minikube context must be a profile name")
	}
	file, err := ExistingConfig(o.Kubeconfig)
	if err != nil {
		return err
	}
	s.Backend, s.Cluster, s.Context = Existing, o.Context, o.Context
	s.ImageMode, s.Kubeconfig = provider.ImageMode, file
	if o.Registry != "" {
		if !validRegistry(o.Registry) {
			return errors.New("use a registry host and optional repository path without credentials or a URL scheme")
		}
		s.ImageMode, s.Registry = ImageRegistry, o.Registry
	}
	return nil
}

func validRegistry(prefix string) bool {
	if !regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[0-9]+)?(/[a-z0-9]+([._-][a-z0-9]+)*)*$`).
		MatchString(prefix) {
		return false
	}
	host, _, _ := strings.Cut(prefix, "/")
	if _, port, ok := strings.Cut(host, ":"); ok {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n > 0
	}
	return strings.Contains(host, ".") || host == "localhost"
}

// CheckContext verifies the cluster entry and API endpoint without selecting a new current context.
func (s *Target) CheckContext(ctx context.Context) error {
	if s.Context == "" || s.Kubeconfig == "" || s.Owner == "" || s.Namespace != "bothy-"+s.Owner {
		return errors.New("existing clusters require an explicit context, kubeconfig and workspace namespace")
	}
	cmd := exec.CommandContext(ctx, "kubectl", "config", "view", "--minify", "-o", "json")
	cmd.Args = append(cmd.Args, "--context", s.Context)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+s.Kubeconfig)
	raw, err := s.Commands.Output(cmd)
	if err != nil {
		return fmt.Errorf("read Kubernetes context %q: %w", s.Context, err)
	}
	var view struct {
		Current  string `json:"current-context"`
		Clusters []struct {
			Name    string `json:"name"`
			Cluster struct {
				Server string `json:"server"`
			} `json:"cluster"`
		} `json:"clusters"`
	}
	if err = json.Unmarshal([]byte(raw), &view); err != nil {
		return err
	}
	if view.Current != s.Context || len(view.Clusters) != 1 || view.Clusters[0].Name == "" ||
		view.Clusters[0].Cluster.Server == "" {
		return fmt.Errorf("cannot resolve Kubernetes context %q", s.Context)
	}
	entry := view.Clusters[0]
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(entry.Name+"\x00"+entry.Cluster.Server)))
	if s.ClusterID != "" && s.ClusterID != id {
		return fmt.Errorf(
			"context %q now points to another cluster, restore its original kubeconfig before running bothy down",
			s.Context,
		)
	}
	s.ClusterID = id
	return nil
}

// PinContext fixes the selected endpoint for the lifetime of a live deployment.
// kubectl merges user credentials from the original files, keeping them out of the overlay.
func (s *Target) PinContext() error {
	ctx := context.Background()
	cmd := exec.CommandContext(ctx, "kubectl", "config", "view", "--minify", "--flatten", "--raw", "-o", "json")
	cmd.Args = append(cmd.Args, "--context", s.Context)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+s.Kubeconfig)
	data, err := s.Commands.Output(cmd)
	if err != nil {
		return err
	}
	var view struct {
		API      string          `json:"apiVersion"`
		Kind     string          `json:"kind"`
		Current  string          `json:"current-context"`
		Clusters json.RawMessage `json:"clusters"`
		Contexts json.RawMessage `json:"contexts"`
	}
	if err = json.Unmarshal([]byte(data), &view); err != nil {
		return err
	}
	overlay, err := json.Marshal(view)
	if err != nil {
		return err
	}
	path := filepath.Join(s.Out, "context.json")
	if err = os.WriteFile(path, overlay, 0600); err != nil {
		return err
	}
	pinned := *s
	pinned.Kubeconfig = path + string(os.PathListSeparator) + s.Kubeconfig
	if err = pinned.CheckContext(ctx); err != nil {
		return err
	}
	return os.Setenv("KUBECONFIG", pinned.Kubeconfig)
}
