// Package images builds, imports and preloads images on local cluster nodes.
package images

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	platformFlag = "--platform"
	envFlag      = "--env"
)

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
	ctx := context.Background()
	defer func() {
		prune := exec.CommandContext(
			ctx,
			"container",
			"exec",
			"buildkit",
			"buildctl",
			"prune",
			"--all",
			"--keep-storage",
			"20000",
		)
		prune.Stdout = io.Discard
		err = errors.Join(
			err,
			command.Run(prune),
			command.Run(exec.CommandContext(ctx, "container", "clean", "buildkit")),
			command.Run(exec.CommandContext(ctx, "container", "builder", "stop")),
		)
	}()
	if publish != "" {
		args = append([]string{"--tag", publish}, args...)
	}
	build := exec.CommandContext(ctx, "container", "build")
	build.Args = append(build.Args, args...)
	if err = command.Run(build); err != nil {
		return err
	}
	if publish != "" {
		push := exec.CommandContext(ctx, "container", "image", "push", "--scheme", "http")
		push.Args = append(push.Args, publish)
		remove := exec.CommandContext(ctx, "container", "image", "delete")
		remove.Args = append(remove.Args, publish)
		return errors.Join(command.Run(push), command.Run(remove))
	}
	return nil
}

type cgoBuild struct {
	image, dir, main             string
	platform, memory             string
	runtime, builder, dockerfile string
}

// Build runs the selected custom build hook for a local image.
func Build(s *cluster.Target, args []string) error {
	image, dir, platform := os.Getenv("IMAGE"), os.Getenv("BUILD_CONTEXT"), os.Getenv("PLATFORMS")
	if image == "" || dir == "" {
		return errors.New("missing Skaffold image or build context")
	}
	if platform == "" {
		platform = "linux/arm64"
	}
	memory := os.Getenv("APPLE_BUILDER_MEMORY")
	if memory == "" {
		memory = "6g"
	}
	if err := checkPush(s, image, os.Getenv("PUSH_IMAGE") == "true"); err != nil {
		return err
	}
	if args[0] == "apple" {
		if !s.Native {
			return errors.New("expected the Apple image backend")
		}
		flags := []string{platformFlag, platform, "--memory", memory, "--file", config.ResolvePath(dir, args[1])}
		return AppleBuild(image, append(append(flags, args[2:]...), dir)...)
	}
	if platform != "linux/arm64" && platform != "linux/amd64" {
		return errors.New("CGO builds require one Linux ARM64 or AMD64 platform")
	}
	arch := strings.TrimPrefix(platform, "linux/")
	build := cgoBuild{
		image: image, dir: dir, main: args[1],
		platform: platform, memory: memory,
		runtime: "ko.local/bothy-libvips:" + arch, builder: "bothy-ko-libvips:" + arch,
		dockerfile: filepath.Join(s.Root, "deployments/assets/ko-libvips.Dockerfile"),
	}
	ctx := context.Background()
	if err := build.baseImages(ctx, s.Native); err != nil {
		return err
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
	cache, err := moduleCache(ctx, dir, tmp)
	if err != nil {
		return err
	}
	opts := []string{
		platformFlag, platform, "--volume", cache + ":/go/pkg/mod:ro", "--workdir", "/workspace",
		envFlag, "CGO_ENABLED=1",
		envFlag, "GOWORK=off",
		envFlag, "GOMODCACHE=/go/pkg/mod",
		envFlag, "GOPROXY=off",
		envFlag, "GOFLAGS=-mod=readonly",
	}
	if s.Native {
		return build.apple(ctx, tmp, opts)
	}
	if err = build.docker(ctx, tmp, opts); err != nil {
		return err
	}
	if s.Backend == cluster.Existing && s.ImageMode == cluster.ImageRegistry {
		push := exec.CommandContext(ctx, "docker", "push")
		push.Args = append(push.Args, image)
		return s.Commands.Run(push)
	}
	return nil
}

func checkPush(s *cluster.Target, image string, push bool) error {
	if s.Backend == cluster.Existing {
		switch s.ImageMode {
		case cluster.ImageRegistry:
		case cluster.ImageLocal, cluster.ImageMinikube:
			if push {
				return errors.New("refusing to push a local build without --registry")
			}
			return nil
		default:
			return errors.New("local builds are disabled for this context")
		}
	} else if !s.Native {
		return nil
	}
	if !push || s.Registry == "" || !strings.HasPrefix(image, s.Registry+"/") {
		return errors.New("expected a build for the selected registry")
	}
	return nil
}

func (b cgoBuild) baseImages(ctx context.Context, native bool) error {
	root := filepath.Dir(b.dockerfile)
	if native {
		return AppleBuild("", "--memory", b.memory, platformFlag, b.platform, "--target", "cgo",
			"--tag", b.builder, "--file", b.dockerfile, root)
	}
	for _, target := range []struct{ name, tag string }{{"runtime", b.runtime}, {"builder", b.builder}} {
		build := exec.CommandContext(ctx, "docker", "build")
		build.Args = append(build.Args, platformFlag, b.platform, "--target", target.name,
			"--tag", target.tag, "--file", b.dockerfile, root)
		if err := command.Run(build); err != nil {
			return err
		}
	}
	return nil
}

func moduleCache(ctx context.Context, dir, tmp string) (string, error) {
	source := os.DirFS(dir)
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := fs.ReadFile(source, name)
		if name == "go.sum" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		dst, err := os.OpenFile(filepath.Join(tmp, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return "", err
		}
		_, err = dst.Write(data)
		if err = errors.Join(err, dst.Close()); err != nil {
			return "", err
		}
	}
	download := exec.CommandContext(ctx, "go", "mod", "download")
	download.Dir = tmp
	download.Env = append(os.Environ(), "GOWORK=off")
	if err := command.Run(download); err != nil {
		return "", err
	}
	cache, err := command.Output(exec.CommandContext(ctx, "go", "env", "GOMODCACHE"))
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(cache, 0750); err != nil {
		return "", err
	}
	return cache, nil
}

func (b cgoBuild) apple(ctx context.Context, tmp string, opts []string) error {
	dir := filepath.Join(tmp, "image")
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	run := exec.CommandContext(ctx, "container", "run", "--rm")
	run.Args = append(run.Args, opts...)
	run.Args = append(run.Args,
		"--volume", b.dir+":/workspace:ro", "--volume", dir+":/out",
		b.builder, "go", "build", "-buildvcs=false", "-trimpath", "-o", "/out/lambda", b.main,
	)
	if err := command.Run(run); err != nil {
		return err
	}
	return AppleBuild(b.image, "--memory", b.memory, platformFlag, b.platform, "--target", "apple-runtime",
		"--file", b.dockerfile, dir)
}

func (b cgoBuild) docker(ctx context.Context, tmp string, opts []string) error {
	ko := filepath.Join(tmp, "ko.yaml")
	if err := manifest.Write(
		ko,
		object{
			"builds": []object{
				{"main": b.main, "env": []string{"CGO_ENABLED=1", "GOWORK=off", "GOFLAGS=-mod=readonly"}},
			},
		},
	); err != nil {
		return err
	}
	create := exec.CommandContext(ctx, "docker", "create")
	create.Args = append(create.Args, opts...)
	create.Args = append(create.Args,
		"--volume", "/var/run/docker.sock:/var/run/docker.sock",
		envFlag, "KO_CONFIG_PATH=/ko-config.yaml",
		envFlag, "KO_DEFAULTBASEIMAGE="+b.runtime,
		envFlag, "KO_DOCKER_REPO=ko.local/bothy-cgo",
		b.builder, "ko", "build", "--bare", platformFlag, b.platform,
		"--tags", b.image[strings.LastIndex(b.image, ":")+1:], b.main,
	)
	id, err := command.Output(create)
	if err != nil {
		return err
	}
	defer func() {
		remove := exec.CommandContext(context.WithoutCancel(ctx), "docker", "rm", "--force")
		remove.Args = append(remove.Args, id)
		if err := remove.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	for _, pair := range [][2]string{{b.dir + "/.", "/workspace"}, {ko, "/ko-config.yaml"}} {
		cp := exec.CommandContext(ctx, "docker", "cp")
		cp.Args = append(cp.Args, pair[0], id+":"+pair[1])
		if err = command.Run(cp); err != nil {
			return err
		}
	}
	start := exec.CommandContext(ctx, "docker", "start", "--attach")
	start.Args = append(start.Args, id)
	ref, err := command.Output(start)
	if err != nil {
		return err
	}
	inspect := exec.CommandContext(ctx, "docker", "inspect", "--format", "{{.State.ExitCode}}")
	inspect.Args = append(inspect.Args, id)
	code, err := command.Output(inspect)
	if err != nil {
		return err
	}
	if code != "0" {
		return fmt.Errorf("ko build failed with status %s", code)
	}
	tag := exec.CommandContext(ctx, "docker", "tag")
	tag.Args = append(tag.Args, ref, b.image)
	return command.Run(tag)
}
