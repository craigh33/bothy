package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	arm   = "arm64"
	intel = "amd64"
)

func cask(ctx context.Context, version string) error {
	sums := map[string]string{}
	for _, arch := range []string{arm, intel} {
		archive := "dist/bothy-desktop_darwin_" + arch + ".zip"
		if _, err := os.Stat(archive); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		digest, err := verifyArchive(ctx, archive, version, arch)
		if err != nil {
			return fmt.Errorf("verify %s: %w", archive, err)
		}
		sums[arch] = digest
	}
	if len(sums) == 0 {
		return errors.New("provide a signed, notarized desktop ZIP for this version in dist")
	}
	return os.WriteFile("dist/bothy-desktop.rb", []byte(caskDefinition(version, sums)), 0o600)
}

func verifyArchive(ctx context.Context, archive, version, arch string) (string, error) {
	dir, err := os.MkdirTemp("dist", "verify-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	app := filepath.Join(dir, "Bothy.app")
	plist := filepath.Join(app, "Contents", "Info.plist")
	if arch == intel {
		arch = "x86_64"
	}
	for _, cmd := range []*exec.Cmd{
		exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", archive, dir),
		exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", app),
		exec.CommandContext(ctx, "/usr/bin/xcrun", "stapler", "validate", app),
		exec.CommandContext(ctx, "/usr/sbin/spctl", "--assess", "--type", "execute", app),
	} {
		if out, e := cmd.CombinedOutput(); e != nil {
			return "", fmt.Errorf("%s: %w: %s", cmd.Path, e, out)
		}
	}
	for _, path := range []string{"MacOS/bothy-desktop", "Helpers/bothy"} {
		target := filepath.Join(app, "Contents", path)
		out, e := exec.CommandContext(ctx, "/usr/bin/lipo", "-archs", target).Output()
		if e != nil {
			return "", e
		}
		if strings.TrimSpace(string(out)) != arch {
			return "", fmt.Errorf("expected %s for %s", arch, path)
		}
	}
	for key, want := range map[string]string{
		"CFBundleShortVersionString": version,
		"CFBundleIdentifier":         "com.github.craigh33.bothy",
		"CFBundleExecutable":         desktop,
	} {
		value, e := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", key, "raw", plist).Output()
		if e != nil {
			return "", e
		}
		if strings.TrimSpace(string(value)) != want {
			return "", fmt.Errorf("expected %s %s", key, want)
		}
	}
	file, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func caskDefinition(version string, sums map[string]string) string {
	var out strings.Builder
	out.WriteString("cask \"bothy-desktop\" do\n")
	target, constraint := "#{arch}", ""
	if len(sums) == 2 {
		out.WriteString("  arch arm: \"arm64\", intel: \"amd64\"\n\n")
		fmt.Fprintf(&out, "  version %q\n  sha256 arm:   %q,\n         intel: %q\n", version, sums[arm], sums[intel])
	} else {
		target, constraint = arm, "  depends_on arch: :arm64\n"
		if sums[intel] != "" {
			target, constraint = intel, "  depends_on arch: :x86_64\n"
		}
		fmt.Fprintf(&out, "  version %q\n  sha256 %q\n", version, sums[target])
	}
	fmt.Fprintf(&out, `
  url "https://github.com/craigh33/bothy/releases/download/v#{version}/bothy-desktop_darwin_%s.zip"
  name "Bothy"
  desc "Manage local Kubernetes development workspaces"
  homepage "https://github.com/craigh33/bothy"

%s  depends_on formula: %%w[kind kubernetes-cli kustomize skaffold]
  depends_on :macos

  app "Bothy.app"
end
`, target, constraint)
	return out.String()
}
