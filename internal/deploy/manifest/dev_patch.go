package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Environment adds variables to a single development container.
type Environment struct {
	Deployment string `json:"deployment"`
	Container  string `json:"container"`
	Variables  []any  `json:"variables"`
}

// DevelopmentPatch tests the original target again whenever Kustomize rebuilds.
func DevelopmentPatch(rendered, deployment, container string, env []any) ([]map[string]any, error) {
	e := Environment{Deployment: deployment, Container: container, Variables: env}
	_, target, index, err := e.selectContainer(strings.NewReader(rendered))
	if err != nil {
		return nil, err
	}
	merged, err := e.variables(target)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/spec/template/spec/containers/%d", index)
	patch, err := json.Marshal([]object{
		{"op": "test", "path": path, "value": target},
		{"op": "add", "path": path + "/env", "value": merged},
	})
	if err != nil {
		return nil, errors.New("cannot encode development environment")
	}
	return []object{{
		"target": object{"group": "apps", "version": "v1", "kind": "Deployment", "name": deployment},
		"patch":  string(patch),
	}}, nil
}

// Apply handles a Helm stream before Skaffold replaces images and attaches labels.
// Complete validation before returning any output to Helm.
func (e Environment) Apply(input io.Reader) ([]byte, error) {
	docs, target, _, err := e.selectContainer(input)
	if err != nil {
		return nil, err
	}
	merged, err := e.variables(target)
	if err != nil {
		return nil, err
	}
	target["env"] = merged
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	for _, doc := range docs {
		if err := encoder.Encode(doc); err != nil {
			return nil, errors.New("cannot write patched resources")
		}
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func (e Environment) selectContainer(input io.Reader) ([]object, object, int, error) {
	stream := yaml.NewDecoder(input)
	var docs []object
	var selected object
	for {
		var doc object
		err := stream.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, 0, errors.New("cannot decode development manifests")
		}
		if doc == nil {
			continue
		}
		docs = append(docs, doc)
		meta, _ := doc["metadata"].(object)
		annotations, _ := meta["annotations"].(object)
		if doc["apiVersion"] != "apps/v1" || doc["kind"] != "Deployment" || meta["name"] != e.Deployment ||
			annotations["helm.sh/hook"] != nil {
			continue
		}
		if selected != nil {
			return nil, nil, 0, fmt.Errorf("ambiguous Deployment %s", e.Deployment)
		}
		selected = doc
	}
	spec, _ := selected["spec"].(object)
	template, _ := spec["template"].(object)
	pod, _ := template["spec"].(object)
	containers, _ := pod["containers"].([]any)
	index := -1
	var target object
	for i, raw := range containers {
		item, _ := raw.(object)
		if item["name"] != e.Container {
			continue
		}
		if index != -1 {
			return nil, nil, 0, fmt.Errorf("ambiguous container %s", e.Container)
		}
		index, target = i, item
	}
	if index < 0 {
		return nil, nil, 0, fmt.Errorf("missing Deployment %s or container %s", e.Deployment, e.Container)
	}
	return docs, target, index, nil
}

func (e Environment) variables(current object) ([]any, error) {
	env, ok := current["env"].([]any)
	if !ok && current["env"] != nil {
		return nil, errors.New("expected a list of environment variables")
	}
	taken := map[string]bool{}
	env = append(env, e.Variables...)
	for _, entry := range env {
		item, _ := entry.(object)
		name, _ := item["name"].(string)
		if name == "" || taken[name] {
			return nil, fmt.Errorf("missing or duplicate environment variable %q", name)
		}
		taken[name] = true
	}
	return env, nil
}
