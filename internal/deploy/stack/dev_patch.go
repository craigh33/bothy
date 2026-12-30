package stack

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/project/config"
)

func (r *renderer) developmentPatch(p *config.Project) ([]object, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "kubectl", "kustomize")
	cmd.Args = append(cmd.Args, config.ResolvePath(r.Root, p.Overlay))
	rendered, err := r.Commands.Output(cmd)
	if err != nil {
		return nil, errors.New("cannot render development overlay, check kubectl kustomize")
	}
	return manifest.DevelopmentPatch(rendered, p.DevPatch.Deployment, p.DevPatch.Container, projectEnvironment(p))
}
