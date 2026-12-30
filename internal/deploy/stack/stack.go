// Package stack coordinates the deployment plan, add-ons and Skaffold lifecycle.
package stack

import (
	"slices"

	"github.com/craigh33/bothy/internal/cloud/ministack"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/deploy/images"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/project/config"
)

type object = map[string]any

const (
	namespaceField  = "namespace"
	nameField       = "name"
	apiVersionField = "apiVersion"
	kindField       = "kind"
	metadataField   = "metadata"
	appLabel        = "app"
	imageField      = "image"
	pathsField      = "paths"
	afterHook       = "after"
	commandField    = "command"
	specField       = "spec"
)

// Stack pairs a deployment target with the plan for the current launch.
type Stack struct {
	cluster.Target

	Plan Plan
}

// Plan records the selected resources and build steps for Skaffold hooks.
type Plan struct {
	Resources map[string]*config.CloudResources `json:"resources,omitempty"`

	HelmPatch  *manifest.Environment      `json:"-"`
	Releases   map[string]helm.Release    `json:"releases,omitempty"`
	Presets    []string                   `json:"presets,omitempty"`
	Build      []string                   `json:"build"`
	Addons     []string                   `json:"addons"`
	Extensions []string                   `json:"extensions,omitempty"`
	Stages     []string                   `json:"stages"`
	Databases  []string                   `json:"databases"`
	Flags      map[string]bool            `json:"flags"`
	Secrets    map[string]string          `json:"secrets"`
	AWS        config.AWSConfig           `json:"aws"`
	Functions  map[string]config.Function `json:"functions"`
	Preload    []images.Preload           `json:"preload"`
}

// Setup prepares the cluster, verifies the namespace and provisions add-ons.
func (s *Stack) Setup() error {
	if err := s.SetupNamespace(); err != nil {
		return err
	}
	return s.Provision()
}

// SetupNamespace establishes the cleanup target before provisioning workloads.
func (s *Stack) SetupNamespace() error {
	if err := s.Target.Setup(); err != nil {
		return err
	}
	return s.Addon(namespaceField)
}

// Provision installs the selected services in the verified namespace.
func (s *Stack) Provision() error {
	for _, name := range slices.Concat(s.Plan.Addons, s.Plan.Extensions) {
		if err := s.Addon(name); err != nil {
			return err
		}
	}
	return nil
}

// Prepare stages Lambda artifacts and pins preloaded images before deployment.
func (s *Stack) Prepare() error {
	for _, f := range s.Plan.Functions {
		if f.Artifact != nil {
			if err := ministack.Apply(&s.Target, s.Plan.AWS, s.Plan.Functions, "stage"); err != nil {
				return err
			}
			break
		}
	}
	for _, item := range s.Plan.Preload {
		digest, err := images.PreloadImage(&s.Target, item)
		if err != nil {
			return err
		}
		if err = manifest.Resolve(item.Dir, digest, ""); err != nil {
			return err
		}
	}
	return nil
}
