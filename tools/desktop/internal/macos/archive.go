package macos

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

const archivePattern = "dist/bothy-desktop_darwin_%s.zip"

// VerifiedArchives returns checksums keyed by Go architecture for a single release.
func VerifiedArchives(ctx context.Context, version string) (map[string]string, error) {
	sums := map[string]string{}
	for _, arch := range []string{"arm64", "amd64"} {
		archive := fmt.Sprintf(archivePattern, arch)
		if _, err := os.Stat(archive); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		digest, err := verifyArchive(ctx, archive, version, arch)
		if err != nil {
			return nil, fmt.Errorf("verify %s: %w", archive, err)
		}
		sums[arch] = digest
	}
	if len(sums) == 0 {
		return nil, errors.New("provide a signed, notarized desktop ZIP for this version in dist")
	}
	return sums, nil
}

func verifyArchive(ctx context.Context, archive, version, arch string) (string, error) {
	dir, err := os.MkdirTemp("dist", "verify-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	app := filepath.Join(dir, "Bothy.app")
	plist := filepath.Join(app, "Contents", "Info.plist")
	if arch == "amd64" {
		arch = "x86_64"
	}
	for _, cmd := range []*exec.Cmd{
		exec.CommandContext(ctx, ditto, "-x", "-k", archive, dir),
		exec.CommandContext(ctx, codesign, "--verify", "--deep", "--strict", app),
		exec.CommandContext(ctx, xcrun, "stapler", "validate", app),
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
