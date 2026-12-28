// Command desktop packages the native Bothy app and its matching CLI.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/craigh33/bothy/internal/command"
)

const (
	macOS         = "darwin"
	packageAction = "package"
	appDir        = "dist/Bothy.app"
	contents      = appDir + "/Contents"
	desktop       = "bothy-desktop"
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
		signer := macSigner{
			tools:   command.Executor{Stdout: os.Stdout, Stderr: os.Stderr},
			profile: cmp.Or(os.Getenv("NOTARY_PROFILE"), "bothy"),
		}
		if err := signer.check(ctx, os.Getenv("IDENTITY")); err != nil {
			return err
		}
		if action == signingCheck {
			fmt.Fprintln(os.Stderr, "Developer ID Application and notary profile ready.")
			return nil
		}
		if err := signer.build(ctx, tag); err != nil {
			return err
		}
		return cask(ctx, version)
	case action == "cask" && runtime.GOOS == macOS:
		return cask(ctx, version)
	case action == packageAction && runtime.GOOS == macOS:
		return macBundle(ctx, version)
	case action == packageAction && runtime.GOOS == "linux":
		file := "dist/bothy-desktop_linux_" + runtime.GOARCH + ".tar.gz"
		cmd := exec.CommandContext(ctx, "tar", "-czf", file, "LICENSE.md", "-C", "dist/desktop", "bothy", desktop)
		cmd.Stderr = os.Stderr
		return cmd.Run()
	default:
		return fmt.Errorf("unsupported desktop action %q on %s", action, runtime.GOOS)
	}
}

func macBundle(ctx context.Context, version string) error {
	plist, err := os.ReadFile("tools/desktop/Info.plist")
	if err != nil {
		return err
	}
	if err = os.RemoveAll(appDir); err != nil {
		return err
	}
	for _, dir := range []string{"MacOS", "Helpers", "Resources"} {
		if err = os.MkdirAll(filepath.Join(contents, dir), 0o750); err != nil {
			return err
		}
	}
	info := strings.ReplaceAll(string(plist), "@VERSION@", version)
	file, err := os.Create(contents + "/Info.plist")
	if err != nil {
		return err
	}
	_, err = file.WriteString(info)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	for source, target := range map[string]string{
		"dist/desktop/bothy":         "Helpers/bothy",
		"dist/desktop/bothy-desktop": "MacOS/bothy-desktop",
		"LICENSE.md":                 "Resources/LICENSE.md",
	} {
		cmd := exec.CommandContext(ctx, "/bin/cp", source, filepath.Join(contents, target))
		cmd.Stderr = os.Stderr
		if err = cmd.Run(); err != nil {
			return err
		}
	}
	return macIcon(ctx)
}

func macIcon(ctx context.Context) error {
	const source = "internal/desktop/view/Icon.png"
	dir, err := os.MkdirTemp("dist", "Bothy-*.iconset")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, size := range []int{16, 32, 128, 256, 512} {
		for scale, suffix := range []string{"", "@2x"} {
			name := fmt.Sprintf("icon_%dx%d%s.png", size, size, suffix)
			px := strconv.Itoa(size * (scale + 1))
			cmd := exec.CommandContext(ctx, "/usr/bin/sips", "-z", px, px, source, "--out", filepath.Join(dir, name))
			cmd.Stderr = os.Stderr
			if err = cmd.Run(); err != nil {
				return err
			}
		}
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/iconutil", "-c", "icns", "-o", contents+"/Resources/Icon.icns", dir)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
