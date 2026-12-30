package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/infrastructure"
)

func TestReviewInfrastructure(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ProjectFile)
	input := filepath.Join(dir, "environment.yaml")
	path := infrastructure.Path(file)
	cfg, err := Read(file, false)
	if err != nil || cfg.Resolve(Options{File: file}) == nil {
		t.Fatal("missing binding", err)
	}
	r, err := ReviewInfrastructure(file, input, "")
	if err != nil || len(r.Changes) != 5 || r.Applied || r.ReviewID == "" {
		t.Fatal(r, err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("preview wrote settings")
	}
	override := filepath.Join(dir, ".bothy", "bothy.local.yaml")
	const local = "projects: {api: {port: 8088}}"
	if err = os.WriteFile(override, []byte(local), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReviewInfrastructure(file, input, r.ReviewID); err == nil {
		t.Fatal("accepted stale review")
	}
	r, err = ReviewInfrastructure(file, input, "")
	if err != nil {
		t.Fatal(err)
	}
	if r, err = ReviewInfrastructure(file, input, r.ReviewID); err != nil || !r.Applied {
		t.Fatal(r, err)
	}
	if got, err := os.ReadFile(override); err != nil || string(got) != local {
		t.Fatal("override changed")
	}
	if err = os.WriteFile(path, []byte("hand edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReviewInfrastructure(file, input, ""); err == nil {
		t.Fatal("overwrote hand edits")
	}
}

func TestResolveInfrastructure(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ProjectFile)
	input := filepath.Join(dir, "environment.yaml")
	r, err := ReviewInfrastructure(file, input, "")
	if err != nil || len(r.Changes) != 5 || r.Applied || r.ReviewID == "" {
		t.Fatal(r, err)
	}
	if r, err = ReviewInfrastructure(file, input, r.ReviewID); err != nil || !r.Applied {
		t.Fatal(r, err)
	}
	cfg, err := Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(Options{File: file}); err != nil || !slices.Equal(cfg.Databases, []string{"shop"}) ||
		!slices.Equal(
			cfg.AWS.Buckets,
			[]string{"shop-dev-receipts"},
		) || !slices.Equal(cfg.AWS.Queues, []string{"shop-dev-orders"}) ||
		cfg.Connections["payments"].Endpoint.URL != "https://payments.dev.example.com" || cfg.Connections["orders"].Secret != "" {
		t.Fatal("failed to map local and linked resources", err)
	}
	if r, err = ReviewInfrastructure(file, input, ""); err != nil || len(r.Changes) != 0 || r.ReviewID != "" {
		t.Fatal(r, err)
	}
}
func TestReviewInfrastructureChanges(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ProjectFile)
	input := filepath.Join(dir, "environment.yaml")
	r, err := ReviewInfrastructure(file, input, "")
	if err != nil || len(r.Changes) != 5 || r.Applied || r.ReviewID == "" {
		t.Fatal(r, err)
	}
	if r, err = ReviewInfrastructure(file, input, r.ReviewID); err != nil || !r.Applied {
		t.Fatal(r, err)
	}
	env, err := infrastructure.Read(input)
	if err != nil {
		t.Fatal(err)
	}
	env.Resources["jobs"] = infrastructure.Resource{Type: infrastructure.Queue, Name: "renamed"}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReviewInfrastructure(file, input, ""); err == nil {
		t.Fatal("reused revision")
	}
	if err = os.WriteFile(input, []byte(strings.Replace(string(data), "build-482", "build-483", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = ReviewInfrastructure(file, input, "")
	if err != nil || len(r.Changes) != 1 || r.Changes[0].Resource != "jobs" ||
		!slices.Equal(r.Changes[0].Fields, []string{"name"}) ||
		!slices.Equal(r.Changes[0].Consumers, []string{"api", "worker"}) {
		t.Fatal(r, err)
	}
	if _, err = ReviewInfrastructure(file, input, r.ReviewID); err != nil {
		t.Fatal(err)
	}
	if _, err = ReviewInfrastructure(file, input, r.ReviewID); err == nil {
		t.Fatal("replayed review")
	}
	r, err = ReviewInfrastructure(file, "", "")
	if err != nil || len(r.Changes) != 1 || r.Source.Revision != "build-482" {
		t.Fatal(r, err)
	}
	if _, err = ReviewInfrastructure(file, "", r.ReviewID); err != nil {
		t.Fatal(err)
	}
}
func TestInfrastructureTargets(t *testing.T) {
	e, err := infrastructure.Read("../../examples/infrastructure/environment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Read("../../examples/infrastructure/.bothy/bothy.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Infrastructure.Resources["orders"] = infrastructure.Mapping{Mode: "linked", Variable: "DATABASE_URL"}
	cfg.Infrastructure.Resources["receipts"] = infrastructure.Mapping{Mode: "omit"}
	if err = cfg.bind(
		&e,
	); err != nil || len(cfg.Databases) != 0 || len(cfg.AWS.Buckets) != 0 ||
		cfg.Connections["orders"].Keys["DATABASE_URL"] != "uri" {
		t.Fatal("wrong owners", err)
	}
	if cfg.bind(&e) == nil {
		t.Fatal("duplicate connection accepted")
	}
}
