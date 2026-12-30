package images

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

// LoadMinikube makes the local image built by Skaffold available to the selected profile.
func LoadMinikube(s *cluster.Target, name, ref string) error {
	if s.Backend != cluster.Existing || s.ImageMode != cluster.ImageMinikube || s.Cluster == "" ||
		s.Cluster != s.Context {
		return errors.New("expected a Minikube profile matching the selected context")
	}
	tag, ok := strings.CutPrefix(ref, name+":")
	if !ok || !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`).MatchString(tag) {
		return errors.New("unexpected Minikube build image")
	}
	ctx := context.Background()
	// Skaffold can build directly in Minikube's Docker daemon. In that case
	// the image is already available to the profile, but absent on the host.
	list := exec.CommandContext(ctx, "minikube", "image", "ls", "-p")
	list.Args = append(list.Args, s.Cluster)
	output, err := s.Commands.Output(list)
	if err != nil {
		return err
	}
	for item := range strings.FieldsSeq(output) {
		if strings.TrimPrefix(item, "docker.io/library/") == ref {
			return nil
		}
	}
	// The hook receives the input tag. Skaffold deploys the image ID as a tag
	// for locally built artifacts, including Helm's post-rendered image.
	inspect := exec.CommandContext(ctx, "docker", "image", "inspect", "--format={{.Id}}")
	inspect.Args = append(inspect.Args, ref)
	id, err := s.Commands.Output(inspect)
	if err != nil {
		return fmt.Errorf("inspect Minikube build %s: %w", ref, err)
	}
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(id) {
		return errors.New("invalid local image ID")
	}
	image := name + ":" + strings.TrimPrefix(id, "sha256:")
	if slices.Contains(strings.Fields(output), "docker.io/library/"+image) {
		return nil
	}
	load := exec.CommandContext(ctx, "minikube", "image", "load", "--daemon", "-p")
	load.Args = append(load.Args, s.Cluster, image)
	return s.Commands.Run(load)
}
