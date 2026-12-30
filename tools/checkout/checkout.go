// Command checkout runs Make targets against the repository checkout.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/config"
)

func main() {
	const privateMask = 0o077
	syscall.Umask(privateMask)
	args := os.Args[1:]
	var err error
	switch {
	case len(args) > 0 && args[0] == "_hook":
		err = stack.Hook(args[1:], os.Stdin)
	case len(args) == 1:
		err = run(args[0])
	default:
		err = errors.New("expected a Make target")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "checkout:", err)
		os.Exit(1)
	}
}

const prepare = "dev-prepare"

func selectCluster(s *cluster.Target) error {
	if b, e := os.ReadFile(filepath.Join(s.Dir, "cluster")); e == nil {
		if _, err := fmt.Sscan(string(b), &s.Backend, &s.Cluster); err != nil {
			return err
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if v := os.Getenv("CLUSTER"); v != "" {
		s.Backend = v
	}
	if v := os.Getenv("CLUSTER_NAME"); v != "" {
		s.Cluster = v
	}
	if v := os.Getenv("K8S_NAMESPACE"); v != "" {
		s.Namespace = v
	}
	return nil
}

func configPath() (string, error) {
	const defaultConfig = "configs/dev.yaml"
	file := os.Getenv("DEV_CONFIG")
	for _, name := range []string{"cgo.yaml", "overlay.yaml", "smoke.yaml", "stack.yaml"} {
		legacy := filepath.Join("examples", name)
		if strings.TrimPrefix(file, "./") != legacy {
			continue
		}
		if _, err := os.Lstat(legacy); errors.Is(err, os.ErrNotExist) {
			return filepath.Join("examples/checkout", name), nil
		}
	}
	if file != "" && file != defaultConfig {
		return file, nil
	}
	if _, err := os.Lstat(defaultConfig); !errors.Is(err, os.ErrNotExist) {
		return defaultConfig, err
	}
	if _, err := os.Lstat("dev.yaml"); file == "" && !errors.Is(err, os.ErrNotExist) {
		return "dev.yaml", err
	}
	data, err := os.ReadFile(defaultConfig + ".example")
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(defaultConfig, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	return defaultConfig, errors.Join(err, f.Close())
}

func configure(s *stack.Stack, watch bool) error {
	file, err := configPath()
	if err != nil {
		return err
	}
	c, err := config.Read(file, true)
	if err != nil {
		return err
	}
	opt := config.Options{Checkout: true, File: file}
	for flag := range strings.FieldsSeq(os.Getenv("DEV_FLAGS")) {
		if flag != "--published" {
			return fmt.Errorf("unknown DEV_FLAGS option %s", flag)
		}
		opt.Published = true
	}
	if err = c.Resolve(opt); err != nil {
		return err
	}
	return s.Configure(c, watch, nil)
}

func run(action string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	s := stack.Stack{
		Target: cluster.Target{
			Commands:  command.Executor{Stdout: os.Stdout, Stderr: os.Stderr},
			Root:      root,
			Dir:       filepath.Join(root, ".bothy"),
			Backend:   "kind",
			Cluster:   "bothy",
			Namespace: "bothy",
		},
	}
	if err := selectCluster(&s.Target); err != nil {
		return err
	}
	overlays := filepath.Join(root, "deployments/k8s/overlays")
	s.Out = filepath.Join(overlays, ".local-dev")
	if action != "dev-config" && action != prepare {
		s.Out, err = os.MkdirTemp(overlays, ".bothy-")
		if err != nil {
			return err
		}
		defer func() {
			if err := os.RemoveAll(s.Out); err != nil {
				fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
			}
		}()
	}
	if err = s.Bind(); err != nil {
		return err
	}
	switch action {
	case "delete-cluster":
		return s.Delete()
	case "disk-usage":
		s.DiskUsage()
		return nil
	}
	if err = configure(&s, action == "dev" || action == "run"); err != nil {
		return err
	}
	switch action {
	case "dev-config":
		return nil
	case "setup":
		return s.Setup()
	case "render", "build":
		return s.Skaffold(action)
	case "dev", "run", prepare:
		if err = s.Reclaim(); err != nil {
			return err
		}
		if err = s.Prepare(); err != nil || action == prepare {
			return err
		}
		return s.Skaffold(action)
	default:
		return s.Addon(action)
	}
}
