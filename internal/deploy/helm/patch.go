package helm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/host/store"
)

// Renderer is the generated entry point for Helm's post-renderer protocol.
const Renderer = "bothy-helm-environment"

// PreparePatch checks tool compatibility and stages the development settings beside the renderer.
func PreparePatch(s *cluster.Target, patch manifest.Environment) (string, error) {
	ctx := context.Background()
	hv, err := s.Commands.Output(exec.CommandContext(ctx, "helm", "version", "--short"))
	hv = strings.TrimSpace(hv)
	if err != nil || semver.Major(hv) != "v3" || semver.Compare(hv, "v3.19.0") < 0 {
		return "", errors.New("development patches require Helm 3.19 or later in the 3.x series")
	}
	sv, err := s.Commands.Output(exec.CommandContext(ctx, "skaffold", "version"))
	sv = strings.TrimSpace(sv)
	if err != nil || semver.Major(sv) != "v2" || semver.Compare(sv, "v2.25.0") < 0 {
		return "", errors.New("development patches require Skaffold 2.25 or later in the 2.x series")
	}
	if !filepath.IsAbs(s.Binary) || !filepath.IsAbs(s.Out) {
		return "", errors.New("missing renderer path")
	}
	path := filepath.Join(s.Out, Renderer)
	if err := store.Save(path+".json", patch); err != nil {
		return "", err
	}
	if err := os.Symlink(s.Binary, path); err != nil {
		return "", err
	}
	return path, nil
}

// PostRender consumes the stream passed by Skaffold to the generated executable.
func PostRender(path string, in io.Reader, out io.Writer) error {
	var settings manifest.Environment
	data, err := os.ReadFile(path + ".json")
	if err != nil || json.Unmarshal(data, &settings) != nil {
		return errors.New("cannot read Helm development settings")
	}
	patched, err := settings.Apply(in)
	if err != nil {
		return err
	}
	_, err = out.Write(patched)
	return err
}
