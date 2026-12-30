package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/cloud/function"
)

const (
	container = "container"
	network   = "network"
	volume    = "volume"
)

// Instance records only resource identities and launch choices.
type Instance struct {
	Functions map[string]function.Target `json:"functions,omitempty"`

	Project    string   `json:"project"`
	Owner      string   `json:"owner"`
	Files      []string `json:"files"`
	Profiles   []string `json:"profiles"`
	Containers []string `json:"containers"`
	Networks   []string `json:"networks"`
	Volumes    []string `json:"volumes"`
}

var ErrOwnership = errors.New(
	"the Compose resources changed or belong to another workspace, inspect the Docker project before retrying",
)

// inspect verifies both Compose project membership and the instance label.
// Names alone are never used as permission to stop a container.
func (e Engine) inspect(ctx context.Context, i *Instance, kind string) ([]string, error) {
	args := []string{kind, "ls", "--filter", "label=com.docker.compose.project=" + i.Project, "--quiet"}
	if kind != volume {
		args = append(args, "--no-trunc")
	}
	if kind == container {
		args = append(args, "--all")
	}
	text, err := e.output(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(text)
	slices.Sort(ids)
	if len(ids) == 0 {
		return ids, nil
	}
	field := ".Labels"
	if kind == container {
		field = ".Config.Labels"
	}
	format := fmt.Sprintf("{{index %s %q}}", field, ownerLabel)
	owners, err := e.output(ctx, nil, append([]string{kind, "inspect", "--format", format}, ids...)...)
	if err != nil {
		return nil, err
	}
	if owners != strings.TrimSpace(strings.Repeat(i.Owner+"\n", len(ids))) || i.Owner == "" {
		return nil, ErrOwnership
	}
	return ids, nil
}

// Inventory rechecks the resources before mutations, including after an interrupted start.
func (e Engine) Inventory(ctx context.Context, i Instance) (Instance, error) {
	var err error
	i.Containers, err = e.inspect(ctx, &i, container)
	if err != nil {
		return Instance{}, err
	}
	i.Networks, err = e.inspect(ctx, &i, network)
	if err != nil {
		return Instance{}, err
	}
	i.Volumes, err = e.inspect(ctx, &i, volume)
	return i, err
}

func (i *Instance) Matches(other Instance) bool {
	return slices.Equal(i.Containers, other.Containers) && slices.Equal(i.Networks, other.Networks) &&
		slices.Equal(i.Volumes, other.Volumes)
}

// Start runs only the checked model, without evaluating the source files again.
func (e Engine) Start(ctx context.Context, i Instance, data []byte) error {
	var spec model
	if json.Unmarshal(data, &spec) != nil || spec.Name != i.Project {
		return ErrOwnership
	}
	for _, kind := range []string{volume, network} {
		names, err := e.output(ctx, nil, kind, "ls", "--format", "{{.Name}}")
		if err != nil {
			return err
		}
		for existing := range strings.Lines(names) {
			name := strings.TrimSpace(existing)
			if strings.HasPrefix(name, i.Project+"_") && (kind != volume || !slices.Contains(i.Volumes, name)) {
				return ErrOwnership
			}
		}
	}
	args := []string{"compose", "--project-name", i.Project, "--file", "-"}
	for _, profile := range i.Profiles {
		args = append(args, "--profile", profile)
	}
	_, err := e.output(ctx, bytes.NewReader(data), append(args, "up", "--detach", "--no-build")...)
	return err
}

// Stop clears IDs after each successful removal so the caller can persist partial progress.
// Named volumes stay in the inventory for the next launch.
func (e Engine) Stop(ctx context.Context, i *Instance) error {
	live, err := e.Inventory(ctx, *i)
	if err != nil {
		return err
	}
	if !i.Matches(live) {
		return ErrOwnership
	}
	if len(live.Containers) > 0 {
		for _, action := range []string{"stop", "rm"} {
			if _, err = e.output(ctx, nil, append([]string{container, action}, live.Containers...)...); err != nil {
				return err
			}
		}
		i.Containers = nil
	}
	if len(live.Networks) > 0 {
		if _, err = e.output(ctx, nil, append([]string{network, "rm"}, live.Networks...)...); err != nil {
			return err
		}
		i.Networks = nil
	}
	return nil
}
