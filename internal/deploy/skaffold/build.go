package skaffold

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

// Build describes a selected local artifact without exposing its source contents.
type Build struct {
	Module     string `json:"module"`
	Image      string `json:"image"`
	Context    string `json:"context"`
	Dockerfile string `json:"dockerfile"`
	Push       bool   `json:"push"`
}

type buildSpec struct {
	Local     struct{ Push *bool }
	TagPolicy *struct {
		InputDigest *struct{} `yaml:"inputDigest"`
	} `yaml:"tagPolicy"`
	Artifacts []struct {
		Image, Context string
		Docker         *struct{ Dockerfile string }
	}
}

var buildPath = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*$`)

func (p *Plan) builds(name string, spec *buildSpec, sum io.Writer) error {
	if kind, ok := strings.CutPrefix(p.Context, "kind-"); !ok || !config.Name.MatchString(kind) {
		return errors.New("local team builds require a named kind- context")
	}
	if spec.Local.Push == nil || *spec.Local.Push || len(spec.Artifacts) == 0 {
		return errors.New("team builds require build.local.push: false and Dockerfile artifacts")
	}
	if spec.TagPolicy != nil && spec.TagPolicy.InputDigest == nil {
		return errors.New("only the inputDigest tag policy is supported for team builds")
	}
	for _, a := range spec.Artifacts {
		if !config.Name.MatchString(a.Image) || a.Docker == nil ||
			slices.ContainsFunc(p.Builds, func(b Build) bool { return b.Image == a.Image }) {
			return errors.New("each team Dockerfile requires a unique unqualified image name")
		}
		build := Build{Module: name, Image: a.Image, Context: a.Context, Dockerfile: a.Docker.Dockerfile}
		if build.Dockerfile == "" {
			build.Dockerfile = "Dockerfile"
		}
		data, err := build.inspect(p.dir)
		if err != nil {
			return err
		}
		if _, err = sum.Write(data); err != nil {
			return err
		}
		p.Builds = append(p.Builds, build)
	}
	return nil
}

func (b Build) inspect(dir string) ([]byte, error) {
	if !buildPath.MatchString(b.Context) || !buildPath.MatchString(b.Dockerfile) {
		return nil, errors.New("use a dedicated local build directory and a relative Dockerfile inside it")
	}
	data, err := localFile(dir, filepath.Join(b.Context, b.Dockerfile))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("expected a nonempty regular Dockerfile beneath the build directory without symlinks")
	}
	return data, filepath.WalkDir(filepath.Join(dir, b.Context), checkBuildEntry)
}

func checkBuildEntry(_ string, entry fs.DirEntry, err error) error {
	if err != nil || entry.Name() == ".git" || !entry.IsDir() && !entry.Type().IsRegular() {
		return errors.New(
			"team build contexts must contain only regular files and directories without .git or symlinks",
		)
	}
	return nil
}

func (p *Plan) localBuilder(ctx context.Context, runner cluster.Runner, file string) error {
	for _, key := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "BUILDKIT_HOST", "BUILDX_BUILDER", "KIND_EXPERIMENTAL_PROVIDER"} {
		if os.Getenv(key) != "" {
			return errors.New("remove Docker, BuildKit and Kind overrides before running local team builds")
		}
	}
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	const fields = `jsonpath={.clusters[0].name}{"|"}{.clusters[0].cluster.server}{"|"}{.clusters[0].cluster.proxy-url}`
	cmd := exec.CommandContext(
		probe,
		"kubectl",
		"--kubeconfig",
		file,
		"--context",
		p.Context,
		"config",
		"view",
		"--minify",
		"-o",
		fields,
	)
	raw, err := runner.Output(cmd)
	values := strings.Split(strings.TrimSpace(raw), "|")
	if err != nil || len(values) != 3 || values[0] != p.Context || values[2] != "" {
		return errors.New("expected a matching Kind cluster without a kubeconfig proxy")
	}
	server, err := url.Parse(values[1])
	if err != nil || server.Scheme != "https" || server.User != nil || !net.ParseIP(server.Hostname()).IsLoopback() {
		return errors.New("local team builds require a loopback Kind API server")
	}
	docker := exec.CommandContext(probe, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	host, err := runner.Output(docker)
	if err != nil || !strings.HasPrefix(strings.TrimSpace(host), "unix:///") {
		return errors.New("local team builds require a local Docker socket")
	}
	return nil
}
