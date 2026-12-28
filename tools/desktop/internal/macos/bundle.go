// Package macos builds and verifies Bothy Desktop bundles and release archives.
package macos

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	appDir   = "dist/Bothy.app"
	contents = appDir + "/Contents"
	desktop  = "bothy-desktop"
)

//go:embed Info.plist
var plist string

// Bundle packages the desktop executable with its matching CLI and icon.
func Bundle(ctx context.Context, version string) error {
	if err := os.RemoveAll(appDir); err != nil {
		return err
	}
	for _, dir := range []string{"MacOS", "Helpers", "Resources"} {
		if err := os.MkdirAll(filepath.Join(contents, dir), 0o750); err != nil {
			return err
		}
	}
	info := strings.ReplaceAll(plist, "@VERSION@", version)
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
	return icon(ctx)
}

func icon(ctx context.Context) error {
	const source = "internal/desktop/assets/Icon.png"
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
