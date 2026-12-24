// Command checkout runs Make targets against the repository checkout.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/stack"
)

func main() {
	syscall.Umask(0o077)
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
			Root:      root,
			Dir:       filepath.Join(root, ".bothy"),
			Backend:   "kind",
			Cluster:   "bothy",
			Namespace: "bothy",
		},
	}
	if b, e := os.ReadFile(filepath.Join(s.Dir, "cluster")); e == nil {
		if _, err = fmt.Sscan(string(b), &s.Backend, &s.Cluster); err != nil {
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
	overlays := filepath.Join(root, "deployments/k8s/overlays")
	s.Out = filepath.Join(overlays, ".local-dev")
	if action != "dev-config" && action != "dev-prepare" {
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
	const defaultConfig = "configs/dev.yaml"
	file := os.Getenv("DEV_CONFIG")
	if file == "" || file == defaultConfig {
		_, currentErr := os.Lstat(defaultConfig)
		_, legacyErr := os.Lstat("dev.yaml")
		switch {
		case !errors.Is(currentErr, os.ErrNotExist):
			file = defaultConfig
		case file == "" && !errors.Is(legacyErr, os.ErrNotExist):
			// Use existing settings until the developer moves them to configs/.
			file = "dev.yaml"
		default:
			file = defaultConfig
			data, err := os.ReadFile(file + ".example")
			if err != nil {
				return err
			}
			f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = f.Write(data)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		}
	}
	c, err := config.Read(file, true)
	if err != nil {
		return err
	}
	opt := config.Options{Checkout: true, File: file}
	for _, flag := range strings.Fields(os.Getenv("DEV_FLAGS")) {
		if flag != "--published" {
			return fmt.Errorf("unknown DEV_FLAGS option %s", flag)
		}
		opt.Published = true
	}
	if err = c.Resolve(opt); err != nil {
		return err
	}
	if err = s.Configure(c, action == "dev" || action == "run", nil); err != nil {
		return err
	}
	switch action {
	case "dev-config":
		return nil
	case "setup":
		return s.Setup()
	case "render", "build":
		return s.Skaffold(action)
	case "dev", "run", "dev-prepare":
		if err = s.Reclaim(); err != nil {
			return err
		}
		if err = s.Prepare(); err != nil || action == "dev-prepare" {
			return err
		}
		return s.Skaffold(action)
	default:
		return s.Addon(action)
	}
}
