package macos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const (
	xcrun    = "/usr/bin/xcrun"
	codesign = "/usr/bin/codesign"
	ditto    = "/usr/bin/ditto"
)

// Runner executes packaging and signing tools on the host.
type Runner interface {
	Run(*exec.Cmd) error
	Output(*exec.Cmd) (string, error)
}

// Signer holds a verified Developer ID identity and a Keychain profile name.
type Signer struct {
	tools             Runner
	profile, identity string
}

// CheckSigning selects one Developer ID identity and checks access to the notary service.
func CheckSigning(ctx context.Context, tools Runner, profile, requested string) (*Signer, error) {
	identities, err := tools.Output(
		exec.CommandContext(ctx, "/usr/bin/security", "find-identity", "-v", "-p", "codesigning"),
	)
	if err != nil {
		return nil, err
	}
	names := regexp.MustCompile(`(?m)^\s*\d+\) ([a-fA-F0-9]{40}) "(Developer ID Application: .+)"\s*$`)
	var selected string
	for _, match := range names.FindAllStringSubmatch(identities, -1) {
		if requested != "" && requested != match[2] && !strings.EqualFold(requested, match[1]) {
			continue
		}
		if selected != "" && selected != match[1] {
			return nil, errors.New(
				"multiple Developer ID Application identities available, set IDENTITY to the desired fingerprint",
			)
		}
		selected = match[1]
	}
	if selected == "" {
		return nil, errors.New("no matching Developer ID Application certificate and private key in Keychain")
	}
	if profile == "" || strings.HasPrefix(profile, "-") {
		return nil, errors.New("invalid notary profile name")
	}
	cmd := exec.CommandContext(ctx, xcrun, "notarytool", "history", "--keychain-profile")
	cmd.Args = append(cmd.Args, profile)
	if _, err = tools.Output(cmd); err != nil {
		return nil, fmt.Errorf("check notary profile %q with xcrun notarytool store-credentials: %w", profile, err)
	}
	return &Signer{tools: tools, profile: profile, identity: selected}, nil
}

// Notarize builds the checked-out release tag and writes a stapled archive for this Mac.
func (s *Signer) Notarize(ctx context.Context, tag string) error {
	head, err := s.tools.Output(exec.CommandContext(ctx, "git", "rev-parse", "HEAD"))
	if err != nil {
		return err
	}
	release := exec.CommandContext(ctx, "git", "rev-parse", "--verify")
	release.Args = append(release.Args, "refs/tags/"+tag+"^{commit}")
	commit, err := s.tools.Output(release)
	if err != nil || commit != head {
		return fmt.Errorf("check out the release tag %s before signing", tag)
	}
	changes, err := s.tools.Output(exec.CommandContext(ctx, "git", "status", "--porcelain", "--untracked-files=all"))
	if err != nil {
		return err
	}
	if changes != "" {
		return errors.New("signing requires a clean release checkout")
	}

	archive := fmt.Sprintf(archivePattern, runtime.GOARCH)
	if _, err = os.Lstat(archive); err == nil {
		return fmt.Errorf("move the existing %s before signing another build", archive)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	build := exec.CommandContext(ctx, "make", "desktop-package")
	build.Env = append(build.Environ(), "VERSION="+tag, "GOWORK=off")
	if err = s.tools.Run(build); err != nil {
		return err
	}
	if err = s.tools.Run(exec.CommandContext(ctx, contents+"/MacOS/"+desktop, "--check-bundle")); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("dist", "notary-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = s.sign(ctx, dir); err != nil {
		return err
	}
	final := filepath.Join(dir, "stapled.zip")
	if err = s.tools.Run(exec.CommandContext(ctx, ditto, "-c", "-k", "--keepParent", appDir, final)); err != nil {
		return err
	}
	return os.Link(final, archive)
}

func (s *Signer) sign(ctx context.Context, dir string) error {
	zip := filepath.Join(dir, "submission.zip")
	for _, target := range []string{contents + "/Helpers/bothy", appDir} {
		cmd := exec.CommandContext(ctx, codesign, "--force", "--options", "runtime", "--timestamp", "--sign")
		cmd.Args = append(cmd.Args, s.identity)
		if target != appDir {
			cmd.Args = append(cmd.Args, "--identifier", "com.github.craigh33.bothy.cli")
		}
		cmd.Args = append(cmd.Args, target)
		if err := s.tools.Run(cmd); err != nil {
			return err
		}
	}
	for _, cmd := range []*exec.Cmd{
		exec.CommandContext(ctx, codesign, "--verify", "--deep", "--strict", appDir),
		exec.CommandContext(ctx, ditto, "-c", "-k", "--keepParent", appDir, zip),
	} {
		if err := s.tools.Run(cmd); err != nil {
			return err
		}
	}
	submit := exec.CommandContext(
		ctx,
		xcrun,
		"notarytool",
		"submit",
		zip,
		"--keychain-profile",
		s.profile,
		"--wait",
		"--output-format",
		"json",
	)
	out, err := s.tools.Output(submit)
	if err != nil {
		return err
	}
	var result struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err = json.Unmarshal([]byte(out), &result); err != nil {
		return fmt.Errorf("decode notary response: %w", err)
	}
	if result.ID == "" || result.Status != "Accepted" {
		return fmt.Errorf(
			"notary submission %q was not accepted (status %q), inspect it with xcrun notarytool log",
			result.ID,
			result.Status,
		)
	}
	fmt.Fprintln(os.Stderr, "Apple accepted submission", result.ID)
	return s.tools.Run(exec.CommandContext(ctx, xcrun, "stapler", "staple", appDir))
}
