// Package homebrew generates the Bothy Desktop cask from verified release archives.
package homebrew

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/craigh33/bothy/tools/desktop/internal/macos"
)

const (
	arm   = "arm64"
	intel = "amd64"
)

// WriteCask pins the available architectures to the checksums of their final ZIPs.
func WriteCask(ctx context.Context, version string) error {
	sums, err := macos.VerifiedArchives(ctx, version)
	if err != nil {
		return err
	}
	return os.WriteFile("dist/bothy-desktop.rb", []byte(caskDefinition(version, sums)), 0o600)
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

%s  depends_on formula: %%w[docker docker-buildx docker-compose helm@3 kind kubernetes-cli kustomize skaffold]
  depends_on :macos

  app "Bothy.app"
end
`, target, constraint)
	return out.String()
}
