package stack

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	for file, contents := range map[string]string{
		"bothy.yaml": `name: shop
projects:
  api: {image: ghcr.io/example/api, context: ../src, port: 80}
  worker: {image: busybox}
  other: {image: redis, deploy: false}
profiles: {quick: [api], full: ["*"]}
addons:
  postgres: {databases: [orders]}
  mail: {file: mail.yaml}
secrets: {one: secret.env}
`,
		"bothy.local.yaml": "projects: {api: {port: 9090}}",
		"mail.yaml":        "image: axllent/mailpit:v1.27.0\nports: [{port: 8025, localPort: 8025}]",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name                     string
		opt                      Options
		ok, local, worker, other bool
	}{
		{"published", Options{Published: true}, true, false, true, false},
		{"saved", Options{Sources: map[string]string{"api": "local"}}, true, true, true, false},
		{"selected", Options{Services: []string{"api"}, Profile: "quick", Sources: map[string]string{"api": "published"}}, true, true, false, false},
		{"all", Options{Profile: "full"}, true, false, true, true},
		{"missing profile", Options{Profile: "no"}, false, false, false, false},
		{"missing project", Options{Services: []string{"no"}}, false, false, false, false},
		{"conflict", Options{Services: []string{"api"}, Published: true}, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.opt
			o.File = filepath.Join(dir, "bothy.yaml")
			c, err := Read(o.File, false)
			if err != nil {
				t.Fatal(err)
			}
			err = c.Resolve(o)
			if tc.ok != (err == nil) {
				t.Fatal(err)
			}
			if !tc.ok {
				return
			}
			api := c.Projects["api"]
			if *api.Build != tc.local || *c.Projects["worker"].Deploy != tc.worker || *c.Projects["other"].Deploy != tc.other {
				t.Fatal(c.Projects)
			}
			if api.Context != filepath.Join(dir, "../src") || api.Ports[0].Local != 9090 || api.Image == "" {
				t.Fatal(api)
			}
			if c.Secrets["one"] != filepath.Join(dir, "secret.env") || !reflect.DeepEqual(c.Databases, []string{"orders"}) || c.Addons["mail"].Ports[0].Port != 8025 {
				t.Fatal(c)
			}
		})
	}
}

func TestReadInvalid(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	for _, spec := range []string{
		"projects: {api: null}",
		"projects: {api: {build: 1}}",
		"projects: {api: {bogus: true}}",
		"projects: {api: {image: test}}\njobs: {api: {image: test}}",
		"projects: {api: {image: test}}\naddons: [unknown]",
		"projects: {api: {image: test}}\naddons: {api: {image: a}}",
		"projects: {api: {image: test}}\naddons: {../bad: {image: a}}",
		"projects: {api: {image: test, port: 80, ports: []}}",
		"projects: {api: {image: test}}\naddons: {postgres: {databases: [one]}}\ndatabases: [two]",
	} {
		if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := Read(file, false)
		if err == nil && c.Resolve(Options{File: file}) == nil {
			t.Errorf("accepted %s", spec)
		}
	}
}
