package stack

import (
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
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/images"
	"github.com/craigh33/bothy/internal/ministack"
)

// Skaffold runs the requested action against the generated Skaffold configuration.
func (s *Stack) Skaffold(action string) error {
	config := filepath.Join(s.Out, "skaffold.yaml")
	var err error
	sk := func(args ...string) error {
		cmd := exec.Command("skaffold", append(args, "-f", config)...)
		cmd.Dir = s.Root
		return command.Run(cmd)
	}
	if action == "render" {
		return sk("render", "--offline", "--digest-source=none")
	}
	args := []string{action, "-m", "local-dev", "--kube-context", s.Context}
	if len(s.Plan.Releases) > 0 {
		args = append(args, "--label", "bothy.dev/workspace="+s.Owner)
		if s.Native &&
			slices.ContainsFunc(s.Plan.Build, func(name string) bool { _, ok := s.Plan.Releases[name]; return ok }) {
			// Cached builds skip the hook that imports a Helm image into Apple nodes.
			args = append(args, "--cache-artifacts=false")
		}
	}
	if s.Native && len(s.Plan.Build) > 0 {
		if err = images.StartRegistry(&s.Target); err != nil {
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

// Hook runs a Skaffold callback with the saved plan and any manifests on stdin.
func Hook(args []string, stdin io.Reader) error {
	if len(args) == 0 {
		return errors.New("missing hook")
	}
	path := os.Getenv("DEV_SELECTION")
	s := Stack{
		Target: cluster.Target{
			Root: os.Getenv("BOTHY_ROOT"),
			Dir:  filepath.Dir(os.Getenv("KUBECONFIG")),
			Out:  filepath.Dir(path),
			Backend: os.Getenv(
				"BOTHY_CLUSTER",
			),
			Cluster:   os.Getenv("SELECTED_CLUSTER_NAME"),
			Namespace: os.Getenv("K8S_NAMESPACE"),
			Owner:     os.Getenv("BOTHY_WORKSPACE"),
		},
	}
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
		return ministack.Apply(&s.Target, s.Plan.AWS, s.Plan.Functions, "lambdas")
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
		_ = resp.Body.Close()
		digest := resp.Header.Get("Docker-Content-Digest")
		if resp.StatusCode != http.StatusOK || !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(digest) {
			return fmt.Errorf("cannot resolve local Helm image %s:%s (%s)", repo, tag, resp.Status)
		}
		return images.Load(&s.Target, map[string]string{args[1]: repo + "@" + digest})
	case len(args) == 1 && args[0] == "load":
		return s.load(stdin)
	default:
		if len(args) < 3 || !slices.Contains(s.Plan.Build, args[0]) || (args[1] != "cgo" && args[1] != "apple") {
			return errors.New("invalid build hook")
		}
		return images.Build(&s.Target, args[1:])
	}
}

func (s *Stack) load(input io.Reader) error {
	dec := yaml.NewDecoder(input)
	refs := map[string]string{}
	for _, name := range s.Plan.Build {
		if _, chart := s.Plan.Releases[name]; !chart {
			refs[name] = ""
		}
	}
	for {
		var d struct {
			Kind     string
			Metadata struct{ Name string }
			Spec     struct {
				Template struct {
					Spec struct {
						Containers []struct{ Name, Image string }
					}
				}
			}
		}
		err := dec.Decode(&d)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if d.Kind == "Deployment" {
			for _, c := range d.Spec.Template.Spec.Containers {
				if _, built := refs[c.Name]; built && c.Name == d.Metadata.Name {
					refs[c.Name] = c.Image
				}
			}
		}
	}
	return images.Load(&s.Target, refs)
}
