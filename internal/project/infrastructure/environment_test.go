package infrastructure

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	const base = `apiVersion: bothy.dev/v1alpha1
kind: Environment
project: shop
environment: dev
source: {tool: terraform, stack: shop, revision: test, expiresAt: '2099-01-01T00:00:00Z'}
resources:
  api: {type: https, url: https://api.example.com}
`
	file := filepath.Join(t.TempDir(), "test.yaml")
	for name, data := range map[string]string{
		"state":        `{"version":4,"outputs":{"token":"PRIVATE"}}`,
		"plan":         `{"resource_changes":[{"before":"PRIVATE"}]}`,
		"pulumi":       `{"deployment":{"secrets_providers":"PRIVATE"}}`,
		"extra":        base + "token: PRIVATE",
		"credential":   strings.Replace(base, "//api", "//user:PRIVATE@api", 1),
		"query":        strings.Replace(base, ".com", ".com?token=PRIVATE", 1),
		"nested":       base + "  db: {type: postgres.database, password: PRIVATE}",
		"schema":       strings.Replace(base, "v1alpha1", "v9", 1),
		"multiple":     base + "---\n" + base,
		"duplicate":    base + "project: other",
		"oversize":     strings.Repeat("x", maxExport+1),
		"sns arn":      base + "  events: {type: aws.sns.topic, name: 'arn:aws:sns:PRIVATE'}",
		"sns endpoint": base + "  sub: {type: aws.sns.subscription, topic: events, queue: jobs, url: 'https://PRIVATE.invalid'}",
		"sns queue":    base + "  sub: {type: aws.sns.subscription, topic: events, queue: 'PRIVATE/queue'}",
		"extra queue":  base + "  events: {type: gcp.pubsub.topic, queue: jobs}",
		"malformed":    base + " [PRIVATE",
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(file); err == nil || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("unsafe export: %v", err)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	env, err := Read("../../../examples/infrastructure/environment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{
		Tool:        "terraform",
		Environment: "team-dev",
		Stack:       "shop-dev",
		Revision:    "build-482",
		Resources:   map[string]Mapping{},
	}
	if err = p.Check("shop", &env); err == nil || !strings.Contains(err.Error(), "unmapped") {
		t.Fatal(err)
	}
	for name := range env.Resources {
		p.Resources[name] = Mapping{Mode: Omit}
	}
	if err = p.Check("shop", &env); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*Environment){
		"project":     func(e *Environment) { e.Project = "other" },
		"environment": func(e *Environment) { e.Environment = "other" },
		"stack":       func(e *Environment) { e.Source.Stack = "other" },
		"tool":        func(e *Environment) { e.Source.Tool = "pulumi" },
		"pin":         func(e *Environment) { e.Source.Revision = "other" },
		"expired":     func(e *Environment) { e.Source.ExpiresAt = e.Source.ExpiresAt.AddDate(-200, 0, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			e := env
			modify(&e)
			if p.Check("shop", &e) == nil {
				t.Fatal("mismatch accepted")
			}
		})
	}
	p.Resources["missing"] = Mapping{Mode: Local}
	if p.Check("shop", &env) == nil {
		t.Fatal("missing resource accepted")
	}
}

func TestOmittedSNSSubscription(t *testing.T) {
	env, err := Read("../../../examples/infrastructure/notifications/environment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	env.Resources = map[string]Resource{"delivery": {Type: SNSSubscription}}
	policy := Policy{
		Tool:        env.Source.Tool,
		Stack:       env.Source.Stack,
		Environment: env.Environment,
		Resources:   map[string]Mapping{"delivery": {Mode: Omit}},
	}
	if err := policy.Check(env.Project, &env); err != nil {
		t.Fatal(err)
	}
}
