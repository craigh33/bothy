// Command release packages the CLI and verifies the tested tree for GitHub Actions.
package main

import (
	"fmt"
	"os"
	"regexp"

	"github.com/craigh33/bothy/internal/release"
)

func main() {
	if len(os.Args) != 2 || !regexp.MustCompile("^(prepare|tag|attach|package)$").MatchString(os.Args[1]) {
		fmt.Fprintln(os.Stderr, "expected prepare, tag, attach or package")
		os.Exit(2)
	}
	if err := release.Run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
