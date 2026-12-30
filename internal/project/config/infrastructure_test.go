package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/infrastructure"
)

func TestReviewInfrastructure(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, checkout.DefaultFile)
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
	if err := os.CopyFS(dir, os.DirFS("../../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, checkout.DefaultFile)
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
	if err := os.CopyFS(dir, os.DirFS("../../../examples/infrastructure")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, checkout.DefaultFile)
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
	e, err := infrastructure.Read("../../../examples/infrastructure/environment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Read("../../../examples/infrastructure/.bothy/bothy.yaml", false)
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

func TestCloudBindings(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../../examples/infrastructure/cloud")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, checkout.DefaultFile)
	input := filepath.Join(dir, "environment.yaml")
	review, err := ReviewInfrastructure(file, input, "")
	if err != nil || len(review.Changes) != 5 {
		t.Fatal(review, err)
	}
	for _, change := range review.Changes {
		if !slices.Equal(change.Consumers, []string{"web"}) {
			t.Fatal(change)
		}
	}
	if _, err = ReviewInfrastructure(file, input, review.ReviewID); err != nil {
		t.Fatal(err)
	}
	cfg, err := Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(Options{File: file}); err != nil {
		t.Fatal(err)
	}
	resources := cfg.LocalResources()
	if len(resources) != 3 || !slices.Equal(resources[GCS].Buckets, []string{"uploads"}) ||
		!slices.Equal(resources[PubSub].Topics, []string{"orders"}) ||
		resources[PubSub].Subscriptions["worker"] != "orders" ||
		!slices.Equal(resources[Azurite].Containers, []string{"receipts"}) ||
		!slices.Equal(resources[Azurite].Queues, []string{"retries"}) || cfg.AWS.Configured() {
		t.Fatal(resources)
	}
	for _, report := range []any{review, resources, cfg.Imported} {
		data, err := json.Marshal(report)
		if err != nil || strings.Contains(string(data), "shared-") {
			t.Fatal("reported remote name", err)
		}
	}
	if again, err := ReviewInfrastructure(
		file,
		input,
		"",
	); err != nil || len(again.Changes) > 0 ||
		again.ReviewID != "" {
		t.Fatal(again, err)
	}
}

func TestCloudBindingConflicts(t *testing.T) {
	for _, tc := range []struct{ example, name, from, to string }{
		{"cloud", "missing", "topic: events", "topic: absent"},
		{"cloud", "wrong kind", "topic: events", "topic: uploads"},
		{"cloud", "wrong field", "type: gcp.storage.bucket", "type: gcp.storage.bucket, topic: events"},
		{"cloud", "omitted", "events: {mode: local, name: orders}", "events: {mode: omit}"},
		{"cloud", "duplicate", "name: cloud", "name: cloud\naddons: {gcs: {resources: {buckets: [uploads]}}}"},
		{"cloud", "image", "name: cloud", "name: cloud\naddons: {pubsub: {image: example/pubsub}}"},
		{"notifications", "missing destinations", "aws.sns.subscription, topic: events, queue: jobs", "aws.sns.subscription"},
		{"notifications", "missing queue", "queue: jobs", "queue: absent"},
		{"notifications", "wrong queue type", "queue: jobs", "queue: events"},
		{"notifications", "omitted topic", "mode: local, name: orders", "mode: omit"},
		{"notifications", "omitted queue", "mode: local, name: receipts", "mode: omit"},
		{"notifications", "wrong topic", "topic: events", "topic: jobs"},
		{"notifications", "unsupported name", "delivery: {mode: local}", "delivery: {mode: local, name: route}"},
		{"notifications", "invalid override", "name: receipts", "name: invalid.queue"},
		{"notifications", "topic collision", "name: notifications", "name: notifications\naws: {topics: [orders]}"},
		{"notifications", "queue collision", "name: notifications", "name: notifications\naws: {queues: [receipts]}"},
		{"notifications", "route collision", "name: notifications", "name: notifications\naws: {subscriptions: [{topic: orders, queue: receipts}]}"},
	} {
		t.Run(tc.example+"/"+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(
				dir,
				os.DirFS(filepath.Join("../../../examples/infrastructure", tc.example)),
			); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, checkout.DefaultFile)
			input := filepath.Join(dir, "environment.yaml")
			for _, path := range []string{file, input} {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(
					path,
					[]byte(strings.Replace(string(data), tc.from, tc.to, 1)),
					0600,
				); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := ReviewInfrastructure(file, input, ""); err == nil {
				t.Fatal("accepted conflicting binding")
			}
		})
	}
}

func TestChangedSubscription(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../../examples/infrastructure/cloud")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, checkout.DefaultFile)
	input := filepath.Join(dir, "environment.yaml")
	settings, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	settings = []byte(strings.Replace(string(settings), "    uploads:", "    returns: {mode: local}\n    uploads:", 1))
	if err = os.WriteFile(file, settings, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	original := string(data) + "  returns: {type: gcp.pubsub.topic}\n"
	if err = os.WriteFile(input, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := ReviewInfrastructure(file, input, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReviewInfrastructure(file, input, r.ReviewID); err != nil {
		t.Fatal(err)
	}
	changed := strings.NewReplacer("topic: events", "topic: returns", "build-482", "build-483").Replace(original)
	if err = os.WriteFile(input, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = ReviewInfrastructure(file, input, "")
	if err != nil || len(r.Changes) != 1 || r.Changes[0].Resource != "worker" ||
		!slices.Equal(r.Changes[0].Fields, []string{"topic"}) {
		t.Fatal(r, err)
	}
}

func TestNotificationBindings(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../../examples/infrastructure/notifications")); err != nil {
		t.Fatal(err)
	}
	file, input := filepath.Join(dir, checkout.DefaultFile), filepath.Join(dir, "environment.yaml")
	review, err := ReviewInfrastructure(file, input, "")
	if err != nil || len(review.Changes) != 3 || review.ReviewID == "" {
		t.Fatal(review, err)
	}
	for _, change := range review.Changes {
		if !slices.Equal(change.Consumers, []string{"web"}) {
			t.Fatal(change)
		}
	}
	if _, err = ReviewInfrastructure(file, input, review.ReviewID); err != nil {
		t.Fatal(err)
	}
	cfg, err := Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(Options{File: file}); err != nil {
		t.Fatal(err)
	}
	aws := cfg.AWS
	if !slices.Equal(aws.Topics, []string{"orders"}) || !slices.Equal(aws.Queues, []string{"receipts"}) ||
		len(
			aws.Subscriptions,
		) != 1 || aws.Subscriptions[0].Topic != "orders" || aws.Subscriptions[0].Queue != "receipts" {
		t.Fatal(aws)
	}
	data, err := json.Marshal([]any{review, cfg.Imported, aws})
	if err != nil || strings.Contains(string(data), "shared-") {
		t.Fatal("leaked upstream names", err)
	}
	if again, err := ReviewInfrastructure(
		file,
		input,
		"",
	); err != nil || len(again.Changes) != 0 ||
		again.ReviewID != "" {
		t.Fatal(again, err)
	}
}
