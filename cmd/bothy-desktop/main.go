//go:build desktop

// Command bothy-desktop opens the Bothy workspace dashboard.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"syscall"

	"fyne.io/fyne/v2/app"

	client "github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/platform"
	"github.com/craigh33/bothy/internal/desktop/view"
	"github.com/craigh33/bothy/internal/workspace"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bothy-desktop:", err)
		os.Exit(1)
	}
}

func run() error {
	const mask = 0077
	syscall.Umask(mask)
	var options view.Options
	var file, environment string
	flag.StringVar(&file, "f", "", "open this Bothy configuration")
	flag.StringVar(&environment, "e", "", "workspace environment")
	flag.BoolVar(&options.Smoke, "smoke-test", false, "check the desktop app and exit")
	flag.Parse()
	if flag.NArg() != 0 || file == "" && environment != "" {
		return errors.New("usage: bothy-desktop [-f FILE [-e ENVIRONMENT]]")
	}
	options.Version = version
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	helper, err := platform.Helper(exe)
	if err != nil {
		return fmt.Errorf("find companion executable: %w", err)
	}
	home, err := workspace.Home()
	if err != nil {
		return err
	}
	if err = platform.ConfigurePath(); err != nil {
		return err
	}
	api := client.Client{Home: home, Binary: helper}
	if file != "" {
		project, openErr := client.Project(home, file, environment)
		if openErr != nil {
			return openErr
		}
		options.Project = &project
	}
	if options.Smoke {
		plan, planErr := client.Prepare(workspace.Workspace{Home: home}, "version", nil)
		if planErr != nil {
			return planErr
		}
		result, runErr := api.Run(context.Background(), plan, client.RunOptions{})
		if runErr != nil {
			return runErr
		}
		if result.Output == "" || version != "dev" && result.Output != "bothy "+version {
			return errors.New("missing or incompatible bundled helper version")
		}
	}
	return view.Run(app.NewWithID("com.github.craigh33.bothy"), api, options)
}
