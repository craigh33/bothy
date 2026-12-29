package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"
)

type workload struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string
	Metadata   struct{ Name string }
	Spec       struct {
		Template struct{ Spec struct{ Containers []object } }
	}
}

// DevelopmentPatch targets an exact Deployment and container in a local overlay.
// A JSON Patch test also protects the target if the source changes during dev.
func DevelopmentPatch(rendered, deployment, container string, env []any) ([]map[string]any, error) {
	stream := yaml.NewDecoder(strings.NewReader(rendered))
	var selected []object
	for {
		var resource workload
		err := stream.Decode(&resource)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("cannot decode development overlay")
		}
		if resource.APIVersion != "apps/v1" || resource.Kind != "Deployment" || resource.Metadata.Name != deployment {
			continue
		}
		if selected != nil {
			return nil, fmt.Errorf("ambiguous Deployment %s", deployment)
		}
		selected = resource.Spec.Template.Spec.Containers
		if len(selected) == 0 {
			return nil, fmt.Errorf("no containers in Deployment %s", deployment)
		}
	}
	index := -1
	for i, item := range selected {
		if item["name"] != container {
			continue
		}
		if index != -1 {
			return nil, fmt.Errorf("ambiguous container %s", container)
		}
		index = i
	}
	if index < 0 {
		return nil, fmt.Errorf("missing Deployment %s or container %s", deployment, container)
	}
	return environmentPatch(selected[index], index, deployment, env)
}

func environmentPatch(current object, index int, deployment string, values []any) ([]object, error) {
	env, ok := current["env"].([]any)
	if !ok && current["env"] != nil {
		return nil, errors.New("expected a list of environment variables")
	}
	taken := map[string]bool{}
	env = append(env, values...)
	for _, entry := range env {
		item, _ := entry.(object)
		name, _ := item["name"].(string)
		if name == "" || taken[name] {
			return nil, fmt.Errorf("missing or duplicate environment variable %q", name)
		}
		taken[name] = true
	}
	path := fmt.Sprintf("/spec/template/spec/containers/%d", index)
	patch, err := json.Marshal([]object{
		{"op": "test", "path": path, "value": current},
		{"op": "add", "path": path + "/env", "value": env},
	})
	if err != nil {
		return nil, errors.New("cannot encode development environment")
	}
	return []object{
		{
			"target": object{"group": "apps", "version": "v1", "kind": "Deployment", "name": deployment},
			"patch":  string(patch),
		},
	}, nil
}
