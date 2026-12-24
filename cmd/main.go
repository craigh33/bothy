// Command bothy runs applications and their dependencies in local Kubernetes workspaces.
package main

import (
	"fmt"
	"os"
	"syscall"

	"github.com/craigh33/bothy/internal/cli"
)

var version = "dev"

func main() {
	syscall.Umask(0o077)
	if err := cli.Run(os.Args[1:], version); err != nil {
		fmt.Fprintln(os.Stderr, "bothy:", err)
		os.Exit(1)
	}
}
