// Command bothy runs local development stacks from project checkouts.
package main

import (
	"fmt"
	"os"
	"syscall"

	"github.com/craigh33/bothy/internal/cli"
)

var version = "dev"

func main() {
	syscall.Umask(0077)
	if err := cli.Run(os.Args[1:], version); err != nil {
		fmt.Fprintln(os.Stderr, "bothy:", err)
		os.Exit(1)
	}
}
