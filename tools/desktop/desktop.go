// Command desktop packages the native Bothy app and its matching CLI.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/tools/desktop/internal/homebrew"
	"github.com/craigh33/bothy/tools/desktop/internal/macos"
)

const (
	macOS         = "darwin"
	packageAction = "package"
	signingCheck  = "signing-check"
	notarize      = "notarize"
	bundleVersion = "0.0.0"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: desktop package|signing-check|notarize|cask")
		os.Exit(2)
	}
	if err := run(context.Background(), os.Args[1], os.Getenv("VERSION")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func stableTag(tag string) bool {
	return tag != "" && tag != "v"+bundleVersion && semver.Canonical(tag) == tag && semver.Prerelease(tag) == ""
}

func run(ctx context.Context, action, tag string) error {
	version := strings.TrimPrefix(tag, "v")
	switch {
	case action == packageAction && tag == "dev":
		version = bundleVersion
	case action != signingCheck && !stableTag(tag):
		return errors.New("set VERSION to a stable release tag such as v1.2.3")
	}
	switch {
	case action == signingCheck || action == notarize:
		if runtime.GOOS != macOS {
			return errors.New("desktop signing requires macOS")
		}
		tools := command.Executor{Stdout: os.Stdout, Stderr: os.Stderr}
		profile := cmp.Or(os.Getenv("NOTARY_PROFILE"), "bothy")
		signer, err := macos.CheckSigning(ctx, tools, profile, os.Getenv("IDENTITY"))
		if err != nil {
			return err
		}
		if action == signingCheck {
			fmt.Fprintln(os.Stderr, "Developer ID Application and notary profile ready.")
			return nil
		}
		if err = signer.Notarize(ctx, tag); err != nil {
			return err
		}
		return homebrew.WriteCask(ctx, version)
	case action == "cask" && runtime.GOOS == macOS:
		return homebrew.WriteCask(ctx, version)
	case action == packageAction && runtime.GOOS == macOS:
		return macos.Bundle(ctx, version)
	case action == packageAction && runtime.GOOS == "linux":
		file := "dist/bothy-desktop_linux_" + runtime.GOARCH + ".tar.gz"
		cmd := exec.CommandContext(ctx, "tar", "-czf", file, "LICENSE.md",
			"-C", "dist/desktop", "bothy", "bothy-desktop")
		cmd.Stderr = os.Stderr
		return cmd.Run()
	default:
		return fmt.Errorf("unsupported desktop action %q on %s", action, runtime.GOOS)
	}
}
