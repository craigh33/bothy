// Package images builds, imports and preloads images on local cluster nodes.
package images

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/manifest"
	"github.com/craigh33/bothy/internal/store"
)

type registryInfo struct {
	Configuration struct{ Labels map[string]string }
	Status        struct {
		State    string
		Networks []struct{ Network, IPv4Address string }
	}
}

// StartRegistry starts or verifies the local registry used by Apple Container.
func StartRegistry(s *cluster.Target) error {
	const label = "dev.bothy.build-registry"
	data, err := exec.Command("container", "inspect", cluster.RegistryName).Output()
	if err != nil {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		cache := filepath.Join(home, "Library/Caches/Bothy/registry")
		if err = os.MkdirAll(cache, 0700); err != nil {
			return err
		}
		cfg := filepath.Join(s.Root, "deployments/assets/zot")
		if err = command.Run(
			exec.Command(
				"container",
				"create",
				"--name",
				cluster.RegistryName,
				"--label",
				label+"="+s.Registry,
				"--cpus",
				"1",
				"--memory",
				"512m",
				"--volume",
				cfg+":/etc/bothy:ro",
				"--volume",
				cache+":/var/lib/zot",
				"--publish",
				s.Registry+":5000",
				"ghcr.io/project-zot/zot-linux-arm64:v2.1.23",
				"serve",
				"/etc/bothy/config.json",
			),
		); err != nil {
			return err
		}
		data, err = exec.Command("container", "inspect", cluster.RegistryName).Output()
		if err != nil {
			return err
		}
	}
	var info []registryInfo
	if err = json.Unmarshal(data, &info); err != nil {
		return err
	}
	if len(info) != 1 || info[0].Configuration.Labels[label] != s.Registry {
		return errors.New("another container owns the Bothy registry name")
	}
	if info[0].Status.State != "running" {
		if err = command.Run(exec.Command("container", "start", cluster.RegistryName)); err != nil {
			return err
		}
	}
	client := http.Client{Timeout: time.Second}
	for range 20 {
		resp, e := client.Get("http://" + s.Registry + "/v2/")
		if e == nil {
			_ = resp.Body.Close()
			if resp.StatusCode/100 == 2 {
				return nil
			}
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("registry not ready at %s", s.Registry)
}

// AppleBuild serializes native builds and cleans the builder after each attempt.
func AppleBuild(publish string, args ...string) (err error) {
	lock, err := store.Lock(fmt.Sprintf("/tmp/bothy-apple-builder-%d.lock", os.Getuid()), false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	defer func() {
		prune := exec.Command("container", "exec", "buildkit", "buildctl", "prune", "--all", "--keep-storage", "20000")
		prune.Stdout = io.Discard
		err = errors.Join(
			err,
			command.Run(prune),
			command.Run(exec.Command("container", "clean", "buildkit")),
			command.Run(exec.Command("container", "builder", "stop")),
		)
	}()
	if publish != "" {
		args = append([]string{"--tag", publish}, args...)
	}
	if err = command.Run(exec.Command("container", append([]string{"build"}, args...)...)); err != nil {
		return err
	}
	if publish != "" {
		return errors.Join(
			command.Run(exec.Command("container", "image", "push", "--scheme", "http", publish)),
			command.Run(exec.Command("container", "image", "delete", publish)),
		)
	}
	return nil
}

// Build runs the selected custom build hook for a local image.
func Build(s *cluster.Target, args []string) error {
	image, context, platform := os.Getenv("IMAGE"), os.Getenv("BUILD_CONTEXT"), os.Getenv("PLATFORMS")
	if image == "" || context == "" {
		return errors.New("missing Skaffold image or build context")
	}
	if platform == "" {
		platform = "linux/arm64"
	}
	memory := os.Getenv("APPLE_BUILDER_MEMORY")
	if memory == "" {
		memory = "6g"
	}
	if s.Native && (os.Getenv("PUSH_IMAGE") != "true" || !strings.HasPrefix(image, s.Registry+"/")) {
		return errors.New("expected a Bothy local registry image")
	}
	if args[0] == "apple" {
		if !s.Native {
			return errors.New("expected the Apple image backend")
		}
		flags := []string{"--platform", platform, "--memory", memory, "--file", config.ResolvePath(context, args[1])}
		return AppleBuild(image, append(append(flags, args[2:]...), context)...)
	}
	if platform != "linux/arm64" && platform != "linux/amd64" {
		return errors.New("CGO builds require one Linux ARM64 or AMD64 platform")
	}
	arch := strings.TrimPrefix(platform, "linux/")
	runtime, builder := "ko.local/bothy-libvips:"+arch, "bothy-ko-libvips:"+arch
	root := filepath.Join(s.Root, "deployments/assets")
	df := filepath.Join(root, "ko-libvips.Dockerfile")
	if s.Native {
		if err := AppleBuild(
			"",
			"--memory",
			memory,
			"--platform",
			platform,
			"--target",
			"cgo",
			"--tag",
			builder,
			"--file",
			df,
			root,
		); err != nil {
			return err
		}
	} else {
		for _, target := range []struct{ name, tag string }{{"runtime", runtime}, {"builder", builder}} {
			if err := command.Run(
				exec.Command(
					"docker",
					"build",
					"--platform",
					platform,
					"--target",
					target.name,
					"--tag",
					target.tag,
					"--file",
					df,
					root,
				),
			); err != nil {
				return err
			}
		}
	}
	tmp, err := os.MkdirTemp("", "bothy-ko-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	for _, name := range []string{"go.mod", "go.sum"} {
		b, err := os.ReadFile(filepath.Join(context, name))
		if name == "go.sum" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(tmp, name), b, 0600); err != nil {
			return err
		}
	}
	download := exec.Command("go", "mod", "download")
	download.Dir = tmp
	download.Env = append(os.Environ(), "GOWORK=off")
	if err = command.Run(download); err != nil {
		return err
	}
	cache, err := command.Output(exec.Command("go", "env", "GOMODCACHE"))
	if err != nil {
		return err
	}
	if err = os.MkdirAll(cache, 0755); err != nil {
		return err
	}
	opts := []string{
		"--platform",
		platform,
		"--volume",
		cache + ":/go/pkg/mod:ro",
		"--workdir",
		"/workspace",
		"--env",
		"CGO_ENABLED=1",
		"--env",
		"GOWORK=off",
		"--env",
		"GOMODCACHE=/go/pkg/mod",
		"--env",
		"GOPROXY=off",
		"--env",
		"GOFLAGS=-mod=readonly",
	}
	main := args[1]
	if s.Native {
		dir := filepath.Join(tmp, "image")
		if err = os.Mkdir(dir, 0700); err != nil {
			return err
		}
		opts = append(
			opts,
			"--volume",
			context+":/workspace:ro",
			"--volume",
			dir+":/out",
			builder,
			"go",
			"build",
			"-buildvcs=false",
			"-trimpath",
			"-o",
			"/out/lambda",
			main,
		)
		if err = command.Run(exec.Command("container", append([]string{"run", "--rm"}, opts...)...)); err != nil {
			return err
		}
		return AppleBuild(image, "--memory", memory, "--platform", platform, "--target", "apple-runtime", "--file", df, dir)
	}
	ko := filepath.Join(tmp, "ko.yaml")
	if err = manifest.Write(
		ko,
		object{"builds": []object{{"main": main, "env": []string{"CGO_ENABLED=1", "GOWORK=off", "GOFLAGS=-mod=readonly"}}}},
	); err != nil {
		return err
	}
	opts = append(
		opts,
		"--volume",
		"/var/run/docker.sock:/var/run/docker.sock",
		"--env",
		"KO_CONFIG_PATH=/ko-config.yaml",
		"--env",
		"KO_DEFAULTBASEIMAGE="+runtime,
		"--env",
		"KO_DOCKER_REPO=ko.local/bothy-cgo",
		builder,
		"ko",
		"build",
		"--bare",
		"--platform",
		platform,
		"--tags",
		image[strings.LastIndex(image, ":")+1:],
		main,
	)
	id, err := command.Output(exec.Command("docker", append([]string{"create"}, opts...)...))
	if err != nil {
		return err
	}
	defer func() {
		if err := exec.Command("docker", "rm", "--force", id).Run(); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	for _, pair := range [][2]string{{context + "/.", "/workspace"}, {ko, "/ko-config.yaml"}} {
		if err = command.Run(exec.Command("docker", "cp", pair[0], id+":"+pair[1])); err != nil {
			return err
		}
	}
	ref, err := command.Output(exec.Command("docker", "start", "--attach", id))
	if err != nil {
		return err
	}
	code, err := command.Output(exec.Command("docker", "inspect", "--format", "{{.State.ExitCode}}", id))
	if err != nil {
		return err
	}
	if code != "0" {
		return fmt.Errorf("ko build failed with status %s", code)
	}
	return command.Run(exec.Command("docker", "tag", ref, image))
}
