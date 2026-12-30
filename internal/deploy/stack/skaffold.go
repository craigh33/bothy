package stack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/cloud/ministack"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/images"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/host/command"
)

const (
	hookCommand  = "_hook"
	appModule    = "local-dev"
	skaffoldFile = "skaffold.yaml"
	devAction    = "dev"
)

// Skaffold runs the requested action against the generated Skaffold configuration.
func (s *Stack) Skaffold(action string) error {
	switch action {
	case "render":
		return s.render(os.Stdout)
	case "delete":
		return s.deleteApp()
	}
	return s.runSkaffold(context.Background(), action, devSession{})
}

type devSession struct {
	reload bool
	ready  func()
}

// Dev runs ordinary Skaffold dev with its usual cleanup and pruning behaviour.
// It calls ready when the dev process starts. Workloads can still be deploying.
func (s *Stack) Dev(ctx context.Context, ready func()) error {
	return s.runSkaffold(ctx, devAction, devSession{ready: ready})
}

// Watch runs a single dev session, leaving deployments in place for the next configuration.
// It closes ready when the dev process starts after the prerequisite jobs succeed.
// It waits for Skaffold to exit before returning the cancellation or process error.
func (s *Stack) Watch(ctx context.Context, ready chan<- struct{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	session := devSession{reload: true}
	if ready != nil {
		session.ready = func() { close(ready) }
	}
	return s.runSkaffold(ctx, devAction, session)
}

func (s *Stack) runSkaffold(ctx context.Context, action string, session devSession) error {
	file := filepath.Join(s.Out, skaffoldFile)
	sk := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "skaffold")
		cmd.Args = append(cmd.Args, args...)
		cmd.Args = append(cmd.Args, "-f", file)
		cmd.Dir = s.Root
		if action == devAction {
			return s.runInterruptible(ctx, cmd, session)
		}
		return s.Commands.Run(cmd)
	}
	args := []string{action, "-m", appModule, "--kube-context", s.Context}
	if len(s.Plan.Releases) > 0 {
		args = append(args, "--label", "bothy.dev/workspace="+s.Owner)
	}
	if s.Attempt.ID != "" {
		args = append(args, "--label", "bothy.dev/attempt="+s.Attempt.ID, "--label", "bothy.dev/run="+s.Attempt.Claim)
	}
	buildArgs, err := s.buildFlags()
	if err != nil {
		return err
	}
	args = append(args, buildArgs...)
	if action == devAction || action == "run" {
		for _, stage := range s.Plan.Stages {
			if err = sk("run", "-m", stage, "--kube-context", s.Context); err != nil {
				return err
			}
		}
	}
	if action == devAction {
		args = append(args, "--port-forward=off")
		if len(s.Plan.Releases) > 0 {
			// File notifications can miss chart and values paths outside the generated workspace.
			args = append(args, "--trigger=polling")
		}
		if session.reload {
			args = append(args, "--cleanup=false")
		}
		if s.Native || session.reload {
			args = append(args, "--no-prune")
		}
	}
	return sk(args...)
}

func (s *Stack) runInterruptible(ctx context.Context, cmd *exec.Cmd, session devSession) error {
	const interruptExit = 128 + int(syscall.SIGINT)
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	if session.reload {
		cmd.WaitDelay = 10 * time.Second
	}
	var err error
	if cmd.Args[1] == devAction && session.ready != nil {
		err = s.Commands.RunStarted(cmd, session.ready)
	} else {
		err = s.Commands.Run(cmd)
	}
	if err == nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if ctx.Err() != nil && errors.As(err, &exit) {
		status, _ := exit.Sys().(syscall.WaitStatus)
		if exit.ExitCode() == interruptExit || status.Signal() == syscall.SIGINT {
			return ctx.Err()
		}
	}
	return err
}

func (s *Stack) deleteApp() error {
	// Skaffold renders again during delete. Exclude builds, prerequisite jobs and image loading hooks.
	data, err := fs.ReadFile(os.DirFS(s.Out), skaffoldFile)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var app object
		if err = dec.Decode(&app); err != nil {
			return fmt.Errorf("read Skaffold application module: %w", err)
		}
		meta, _ := app[metadataField].(object)
		if meta[nameField] != appModule {
			continue
		}
		delete(app, "build")
		manifests, _ := app["manifests"].(object)
		delete(manifests, "hooks")
		deploy, _ := app["deploy"].(object)
		if s.Context == "" || deploy["kubeContext"] != s.Context {
			return errors.New("Skaffold cleanup requires the selected Kubernetes context")
		}
		kubectl, _ := deploy["kubectl"].(object)
		delete(kubectl, "hooks")
		file := filepath.Join(s.Out, "delete.yaml")
		if err = manifest.Write(file, app); err != nil {
			return err
		}
		cmd := exec.CommandContext(context.Background(), "skaffold", "delete", "-m", appModule, "--kube-context")
		cmd.Args = append(cmd.Args, s.Context, "-f", file)
		cmd.Dir = s.Root
		return s.Commands.Run(cmd)
	}
}

func (s *Stack) render(out io.Writer) error {
	// Skaffold also prints progress to stdout. Keep it out of the YAML stream.
	const manifests = "rendered.yaml"
	cmd := exec.CommandContext(context.Background(), "skaffold", "render", "--offline", "--digest-source=none")
	file := filepath.Join(s.Out, skaffoldFile)
	cmd.Args = append(cmd.Args, "--output", filepath.Join(s.Out, manifests), "-f", file)
	cmd.Dir = s.Root
	cmd.Stdout = os.Stderr
	if err := s.Commands.Run(cmd); err != nil {
		return err
	}
	data, err := fs.ReadFile(os.DirFS(s.Out), manifests)
	if err != nil {
		return err
	}
	if patch := s.Plan.HelmPatch; patch != nil {
		data, err = patch.Apply(bytes.NewReader(data))
		if err != nil {
			return err
		}
	}
	_, err = out.Write(data)
	return err
}

func (s *Stack) buildFlags() ([]string, error) {
	if len(s.Plan.Build) == 0 {
		return nil, nil
	}
	if s.Backend == cluster.Existing {
		return existingBuildFlags(&s.Target)
	}
	if !s.Native {
		return nil, nil
	}
	if err := images.StartRegistry(&s.Target); err != nil {
		return nil, err
	}
	args := []string{"--default-repo", s.Registry}
	if slices.ContainsFunc(s.Plan.Build, func(name string) bool { _, ok := s.Plan.Releases[name]; return ok }) {
		// Cached builds skip the hook that imports a Helm image into Apple nodes.
		args = append(args, "--cache-artifacts=false")
	}
	return args, nil
}

func existingBuildFlags(target *cluster.Target) ([]string, error) {
	switch target.ImageMode {
	case cluster.ImageLocal:
		return []string{"--digest-source=tag"}, nil
	case cluster.ImageMinikube:
		// A cache hit skips the load hook, even if the profile was recreated.
		return []string{"--digest-source=tag", "--cache-artifacts=false"}, nil
	case cluster.ImageRegistry:
		if target.Registry == "" {
			return nil, errors.New("local builds require --registry PREFIX")
		}
		return []string{"--default-repo", target.Registry}, nil
	default:
		return nil, errors.New(
			"this context needs a published image, use --published or specify --registry PREFIX for local builds",
		)
	}
}

func (s *Stack) bindHook(path string) error {
	if s.Backend == cluster.Existing {
		s.Dir = os.Getenv("BOTHY_CLUSTER_DIR")
		s.ClusterID = os.Getenv("BOTHY_CLUSTER_ID")
		s.Kubeconfig = os.Getenv("KUBECONFIG")
		s.Context = os.Getenv("EXPECTED_K8S_CONTEXT")
		s.ImageMode = os.Getenv("BOTHY_IMAGE_MODE")
		s.Registry = os.Getenv("BOTHY_LOCAL_REGISTRY")
		if s.ClusterID == "" || s.Cluster != s.Context {
			return errors.New("missing or inconsistent Kubernetes target for hook")
		}
	}
	if !filepath.IsAbs(path) || !filepath.IsAbs(s.Root) || !filepath.IsAbs(s.Dir) {
		return errors.New("missing Bothy deployment settings")
	}
	if err := s.Bind(); err != nil {
		return err
	}
	if runner := os.Getenv("BOTHY_RUNNER"); runner != "" {
		if err := json.Unmarshal([]byte(runner), &s.Attempt); err != nil {
			return errors.New("invalid runner claim")
		}
		s.CheckoutID = os.Getenv("BOTHY_RUNNER_CHECKOUT")
		if err := s.GuardAttempt(); err != nil {
			return err
		}
	}
	return nil
}

// Hook runs a Skaffold callback with the saved plan and any manifests on stdin.
func Hook(args []string, stdin io.Reader) error {
	if len(args) == 0 {
		return errors.New("missing hook")
	}
	path := os.Getenv("DEV_SELECTION")
	s := Stack{
		Target: cluster.Target{
			Commands:  command.Executor{Stdout: os.Stdout, Stderr: os.Stderr},
			Root:      os.Getenv("BOTHY_ROOT"),
			Dir:       filepath.Dir(os.Getenv("KUBECONFIG")),
			Out:       filepath.Dir(path),
			Backend:   os.Getenv("BOTHY_CLUSTER"),
			Cluster:   os.Getenv("SELECTED_CLUSTER_NAME"),
			Namespace: os.Getenv("K8S_NAMESPACE"),
			Owner:     os.Getenv("BOTHY_WORKSPACE"),
		},
	}
	if err := s.bindHook(path); err != nil {
		return err
	}
	data, err := fs.ReadFile(os.DirFS(s.Out), filepath.Base(path))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &s.Plan); err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "lambdas":
		return ministack.Apply(&s.Target, s.Plan.AWS, s.Plan.Functions, "lambdas")
	case len(args) == 2 && args[0] == "load-minikube" && slices.Contains(s.Plan.Build, args[1]):
		return images.LoadMinikube(&s.Target, args[1], os.Getenv("SKAFFOLD_IMAGE"))
	case len(args) == 2 && args[0] == "load-helm":
		return s.loadHelm(args[1])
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

func (s *Stack) loadHelm(name string) error {
	if _, ok := s.Plan.Releases[name]; !ok || !s.Native || !slices.Contains(s.Plan.Build, name) {
		return errors.New("invalid Helm build hook")
	}
	// Build hooks receive a tag. The Apple kubelet looks up the digest
	// Skaffold's post-renderer will put in the Helm release.
	repo := s.Registry + "/" + name
	tag, ok := strings.CutPrefix(os.Getenv("SKAFFOLD_IMAGE"), repo+":")
	if !ok || !regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$").MatchString(tag) {
		return errors.New("unexpected Helm build image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	endpoint := url.URL{Scheme: "http", Host: s.Registry, Path: "/v2/" + name + "/manifests/" + tag}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, endpoint.String(), nil)
	if err != nil {
		return err
	}
	client := http.Client{
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	digest := resp.Header.Get("Docker-Content-Digest")
	if resp.StatusCode != http.StatusOK || !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(digest) {
		return fmt.Errorf("cannot resolve local Helm image %s:%s (%s)", repo, tag, resp.Status)
	}
	return images.Load(&s.Target, map[string]string{name: repo + "@" + digest})
}
