// Package manifest writes generated YAML and pins images and function versions in overlays.
package manifest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/deployments"
)

type object = map[string]any

// Write writes a sequence of YAML documents, creating the parent directory.
func Write(path string, docs ...object) error {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	for _, doc := range docs {
		if err := enc.Encode(doc); err != nil {
			return err
		}
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0600)
}

// Resolve updates an overlay with a pinned image digest or Lambda version.
func Resolve(dir, digest, version string) error {
	path := filepath.Join(dir, "kustomization.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var k object
	if err = yaml.Unmarshal(data, &k); err != nil {
		return err
	}
	const images, generators = "images", "configMapGenerator"
	for _, key := range []string{images, generators} {
		if key == images && digest == "" || key == generators && version == "" {
			continue
		}
		values, _ := k[key].([]any)
		if len(values) != 1 {
			return fmt.Errorf("expected a single %s entry", key)
		}
		item, ok := values[0].(object)
		if !ok {
			return fmt.Errorf("invalid %s", key)
		}
		if key == images {
			delete(item, "newTag")
			item["digest"] = digest
		} else {
			item["literals"] = []string{"version=" + version}
		}
	}
	return Write(path, k)
}

// Claim loads a built-in volume template, leaving storage selection to
// Kubernetes on clusters where Bothy does not provision the storage class.
func Claim(root, service string, useDefault bool) (map[string]any, error) {
	path := filepath.Join(root, deployments.LocalOverlay, service, "resources/pvc.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pvc object
	if err = yaml.Unmarshal(data, &pvc); err != nil {
		return nil, err
	}
	spec, ok := pvc["spec"].(object)
	if !ok {
		return nil, fmt.Errorf("invalid storage claim for %s", service)
	}
	if useDefault {
		delete(spec, "storageClassName")
	}
	return pvc, nil
}
