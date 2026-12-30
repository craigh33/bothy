// Command bothy runs applications and their dependencies in local Kubernetes workspaces.
package main

import (
	"fmt"
	"os"
	"syscall"

	"github.com/craigh33/bothy/internal/cli"
	"github.com/craigh33/bothy/internal/host/command"
)

var version = "dev"

func main() {
	const privateMask = 0o077
	syscall.Umask(privateMask)
	app := cli.App{Version: version, Commands: command.Executor{Stdout: os.Stdout, Stderr: os.Stderr}}
	if err := app.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bothy:", err)
		os.Exit(1)
	}
}
