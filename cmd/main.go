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
	const privateMask = 0o077
	syscall.Umask(privateMask)
	if err := cli.Run(os.Args[1:], version); err != nil {
		fmt.Fprintln(os.Stderr, "bothy:", err)
		os.Exit(1)
	}
}
