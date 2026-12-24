package stack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"
)

const local = "deployments/k8s/overlays/local"

type Stack struct {
	Root, Dir, Out, Backend, Cluster, Namespace, Owner, Context, Registry, Binary string
	Native                                                                        bool
	Plan                                                                          Plan
}
type Plan struct {
	Releases   map[string]Release  `json:"releases,omitempty"`
	Presets    []string            `json:"presets,omitempty"`
	Build      []string            `json:"build"`
	Addons     []string            `json:"addons"`
	Extensions []string            `json:"extensions,omitempty"`
	Stages     []string            `json:"stages"`
	Databases  []string            `json:"databases"`
	Flags      map[string]bool     `json:"flags"`
	Secrets    map[string]string   `json:"secrets"`
	AWS        AWSConfig           `json:"aws"`
	Functions  map[string]Function `json:"functions"`
	Preload    []Preload           `json:"preload"`
}
type Preload struct {
	Platform, Dir string
	Image         map[string]string
}

func (s *Stack) Bind() error {
	if !regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$").MatchString(s.Cluster) || !Name.MatchString(s.Namespace) {
		return errors.New("invalid cluster name or namespace")
	}
	s.Context = s.Cluster
	switch s.Backend {
	case "kind":
		s.Context = "kind-" + s.Cluster
	case "apple":
		s.Native = true
		if s.Owner == "" {
			switch os.Getenv("APPLE_IMAGE_BACKEND") {
			case "docker":
				s.Native = false
			case "apple", "":
			default:
				return errors.New("invalid Apple image backend")
			}
		}
	default:
		return errors.New("choose kind or apple")
	}
	port := os.Getenv("APPLE_REGISTRY_PORT")
	if port == "" {
		port = "5526"
	}
	if !regexp.MustCompile("^[0-9]{1,5}$").MatchString(port) {
		return errors.New("invalid Apple registry port")
	}
	s.Registry = "127.0.0.1:" + port
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	s.Binary = binary
	if err = os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	backend := "docker"
	if s.Native {
		backend = "apple"
	}
	for k, v := range map[string]string{
		"KUBECONFIG":           filepath.Join(s.Dir, s.Backend+"-"+s.Cluster+".kubeconfig"),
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

func Lock(path string, nonblocking bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_EX
	if nonblocking {
		mode |= syscall.LOCK_NB
	}
	if err = syscall.Flock(int(f.Fd()), mode); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func Save(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(b, '\n'))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func writeYAML(path string, docs ...object) error {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	for _, doc := range docs {
		if err := enc.Encode(doc); err != nil {
			return err
		}
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0600)
}

func (s *Stack) Kube(args ...string) *exec.Cmd {
	return exec.Command("kubectl", append([]string{"--context", s.Context, "-n", s.Namespace}, args...)...)
}

func Run(cmd *exec.Cmd) error {
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	if cmd.Stderr == nil {
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return nil
}

func output(cmd *exec.Cmd) (string, error) {
	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("%s: %w: %s", cmd.Args[0], err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func (s *Stack) Skaffold(action string) error {
	config := filepath.Join(s.Out, "skaffold.yaml")
	var err error
	sk := func(args ...string) error {
		cmd := exec.Command("skaffold", append(args, "-f", config)...)
		cmd.Dir = s.Root
		return Run(cmd)
	}
	if action == "render" {
		return sk("render", "--offline", "--digest-source=none")
	}
	args := []string{action, "-m", "local-dev", "--kube-context", s.Context}
	if len(s.Plan.Releases) > 0 {
		args = append(args, "--label", "bothy.dev/workspace="+s.Owner)
		if s.Native && slices.ContainsFunc(s.Plan.Build, func(name string) bool { _, ok := s.Plan.Releases[name]; return ok }) {
			// Cached builds skip the hook that imports a Helm image into Apple nodes.
			args = append(args, "--cache-artifacts=false")
		}
	}
	if s.Native && len(s.Plan.Build) > 0 {
		if err = s.registry(); err != nil {
			return err
		}
		args = append(args, "--default-repo", s.Registry)
	}
	if action == "dev" || action == "run" {
		for _, stage := range s.Plan.Stages {
			if err = sk("run", "-m", stage, "--kube-context", s.Context); err != nil {
				return err
			}
		}
		if action == "dev" {
			args = append(args, "--port-forward=user")
			if len(s.Plan.Releases) > 0 {
				// File notifications can miss chart and values paths outside the generated workspace.
				args = append(args, "--trigger=polling")
			}
			if s.Native {
				args = append(args, "--no-prune")
			}
		}
	}
	return sk(args...)
}

func (s *Stack) Prepare() error {
	for _, f := range s.Plan.Functions {
		if f.Artifact != nil {
			if err := s.ministack("stage"); err != nil {
				return err
			}
			break
		}
	}
	for _, item := range s.Plan.Preload {
		digest, err := s.preload(item)
		if err != nil {
			return err
		}
		if err = resolveOverlay(item.Dir, digest, ""); err != nil {
			return err
		}
	}
	return nil
}

func resolveOverlay(dir, digest, version string) error {
	path := filepath.Join(dir, "kustomization.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var k object
	if err = yaml.Unmarshal(data, &k); err != nil {
		return err
	}
	for _, key := range []string{"images", "configMapGenerator"} {
		if key == "images" && digest == "" || key == "configMapGenerator" && version == "" {
			continue
		}
		values, _ := k[key].([]any)
		if len(values) != 1 {
			return fmt.Errorf("expected a single %s entry", key)
		}
		item, ok := values[0].(object)
		if !ok {
			return fmt.Errorf("invalid %s", key)
		}
		if key == "images" {
			delete(item, "newTag")
			item["digest"] = digest
		} else {
			item["literals"] = []string{"version=" + version}
		}
	}
	return writeYAML(path, k)
}

// Skaffold runs hooks in a separate process and passes rendered manifests on stdin.
func Hook(args []string, stdin io.Reader) error {
	if len(args) == 0 {
		return errors.New("missing hook")
	}
	path := os.Getenv("DEV_SELECTION")
	s := Stack{Root: os.Getenv("BOTHY_ROOT"), Dir: filepath.Dir(os.Getenv("KUBECONFIG")), Out: filepath.Dir(path),
		Backend: os.Getenv("BOTHY_CLUSTER"), Cluster: os.Getenv("SELECTED_CLUSTER_NAME"), Namespace: os.Getenv("K8S_NAMESPACE"), Owner: os.Getenv("BOTHY_WORKSPACE")}
	if !filepath.IsAbs(path) || !filepath.IsAbs(s.Root) || !filepath.IsAbs(s.Dir) {
		return errors.New("missing Bothy deployment settings")
	}
	if err := s.Bind(); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &s.Plan); err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "lambdas":
		return s.ministack("lambdas")
	case len(args) == 2 && args[0] == "load-helm":
		if _, ok := s.Plan.Releases[args[1]]; !ok || !s.Native || !slices.Contains(s.Plan.Build, args[1]) {
			return errors.New("invalid Helm build hook")
		}
		// Build hooks receive a tag. The Apple kubelet looks up the digest
		// Skaffold's post-renderer will put in the Helm release.
		repo := s.Registry + "/" + args[1]
		tag, ok := strings.CutPrefix(os.Getenv("SKAFFOLD_IMAGE"), repo+":")
		if !ok || !regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$").MatchString(tag) {
			return errors.New("unexpected Helm build image")
		}
		client := http.Client{Timeout: 10 * time.Second}
		resp, err := client.Head("http://" + s.Registry + "/v2/" + args[1] + "/manifests/" + tag)
		if err != nil {
			return err
		}
		resp.Body.Close()
		digest := resp.Header.Get("Docker-Content-Digest")
		if resp.StatusCode != http.StatusOK || !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(digest) {
			return fmt.Errorf("cannot resolve local Helm image %s:%s (%s)", repo, tag, resp.Status)
		}
		return s.loadImages(map[string]string{args[1]: repo + "@" + digest})
	case len(args) == 1 && args[0] == "load":
		return s.load(stdin)
	default:
		if len(args) < 3 || !slices.Contains(s.Plan.Build, args[0]) || (args[1] != "cgo" && args[1] != "apple") {
			return errors.New("invalid build hook")
		}
		return s.build(args[1:])
	}
}
