package config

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
  worker: {image: busybox, repo: https://example.org/worker.git, ref: main}
  other: {image: redis, deploy: false}
profiles: {quick: [api], full: ["*"]}
addons:
  postgres: {databases: [orders]}
  mail: {file: mail.yaml}
secrets: {one: secret.env}
`,
		"bothy.local.yaml": "projects: {api: {port: 9090, httpPort: 9090}}",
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
			if *api.Build != tc.local || *c.Projects["worker"].Deploy != tc.worker ||
				*c.Projects["other"].Deploy != tc.other {
				t.Fatal(c.Projects)
			}
			checkResolvedProject(t, dir, c)
		})
	}
}

func checkResolvedProject(t *testing.T, dir string, c Config) {
	t.Helper()
	api := c.Projects["api"]
	if api.Context != filepath.Join(dir, "../src") || api.HTTPPort != 9090 ||
		c.Projects["worker"].Context != filepath.Join(dir, "../worker") ||
		api.Ports[0].Local != 9090 ||
		api.Image == "" {
		t.Fatal(api)
	}
	if c.Secrets["one"] != filepath.Join(dir, "secret.env") || !reflect.DeepEqual(c.Databases, []string{"orders"}) ||
		c.Addons["mail"].Ports[0].Port != 8025 {
		t.Fatal(c)
	}
}

func TestReadInvalid(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	for _, spec := range []string{
		"projects: {api: null}",
		"projects: {api: {image: app, connect: [azurite], env: {AZURE_STORAGE_CONNECTION_STRING: custom}}}",
		"projects: {api: {image: app, connect: [pubsub], env: {PUBSUB_EMULATOR_HOST: custom}}}",
		"projects: {api: {image: app, connect: [gcs], env: {STORAGE_EMULATOR_HOST: custom}}}",
		"projects: {api: {image: app}}\naddons: {gcs: {ports: [{port: 8080}]}}",
		"projects: {api: {image: app}}\naddons: {pubsub: {container: {command: [sh]}}}",
		"projects: {api: {connect: [unknown]}}",
		"projects: {api: {connect: [mysql, mysql]}}",
		"projects: {api: {connect: [postgres, postgis]}}",
		"projects: {api: {connect: [postgres], overlay: ./api}}",
		"projects: {api: {connect: [mysql], env: {MYSQL_HOST: remote}}}",
		"projects: {api: {connect: [mysql], container: {env: [{name: MYSQL_PASSWORD, value: custom}]}}}",
		"projects: {api: {connect: [mysql]}}\naddons: {mysql: {image: example/custom}}",
		"projects: {api: {image: web}}\naddons: {mysql: {env: {MYSQL_USER: admin}}}",
		"projects: {api: {image: web}}\naddons: {mysql: {ports: [{port: 3306}, {port: 3306}]}}",
		"projects: {api: {image: web}}\naddons: {postgis: {ports: [{port: 9000}]}}",
		"projects: {api: {image: web}}\naddons: {rabbitmq: {ports: [{port: 5672, protocol: UDP}]}}",
		"projects: {api: {image: web}}\naddons: {kafka: {ports: [{port: 9092, localPort: 9092}]}}",
		"projects: {api: {ref: missing}}",
		"projects: {api: {image: a, httpPort: 80}}",
		"projects: {api: {image: a, port: 8080, httpPort: 80}}",
		"projects: {api: {image: a, ports: [{port: 80}], httpPort: 80}}",
		"projects: {api: {image: a, ports: [{port: 80, localPort: 8080, protocol: UDP}], httpPort: 80}}",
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

func TestResolvePresets(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	for _, spec := range []string{"[redis, nats, mailpit]", "{redis: {ports: []}, nats: {image: my-nats}, mailpit: {}}"} {
		if err := os.WriteFile(file, []byte("projects: {web: {image: web}}\naddons: "+spec), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(Options{File: file}); err != nil {
			t.Fatal(err)
		}
		if c.Addons["mailpit"].Ports[1].Local != 8025 || c.Addons["mailpit"].Ports[0].Local != 0 {
			t.Fatal(c.Addons)
		}
		if spec[0] == '[' {
			if c.Addons["redis"].Ports[0].Port != 6379 || c.Addons["nats"].Ports[0].Port != 4222 {
				t.Fatal(c.Addons)
			}
		} else if len(c.Addons["redis"].Ports) != 0 || c.Addons["nats"].Image != "my-nats" || c.Addons["nats"].Ports != nil {
			t.Fatal(c.Addons)
		}
	}
}

func TestResolveConnections(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte(`projects:
  web: {image: nginx}
  api: {image: web, connect: [postgres, redis]}
jobs:
  seed: {image: seed, when: [api], connect: [rabbitmq]}
  disabled: {image: seed, deploy: false, connect: [mysql]}
profiles: {frontend: [web], full: ["*"]}
addons: {redis: {ports: []}}
`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"frontend", "full"} {
		c, err := Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(Options{File: file, Profile: profile}); err != nil {
			t.Fatal(err)
		}
		if c.Projects["web"].Container != nil || *c.Jobs["disabled"].Deploy {
			t.Fatal("unexpected web settings or disabled job")
		}
		if profile == "frontend" {
			if len(c.Addons) != 1 || c.Addons["redis"].Image == "" || *c.Jobs["seed"].Deploy {
				t.Fatalf("unexpected add-ons for frontend: %v", c.Addons)
			}
			continue
		}
		_, pg := c.Addons["postgres"]
		if len(c.Addons) != 3 || !pg || !c.Addons["rabbitmq"].Preset || !*c.Jobs["seed"].Deploy ||
			!reflect.DeepEqual(c.Addons["redis"].Ports, []Port{{Port: 6379}}) {
			t.Fatal(c.Addons)
		}
	}
}

func TestResolveServiceOverrides(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const yaml = `projects:
  api: {context: ., connect: [redis]}
  web: {image: nginx, deploy: false}
profiles: {quick: [api], full: ["*"]}
jobs:
  seed: {image: busybox, when: [api], connect: [rabbitmq]}
`
	if err := os.WriteFile(file, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, profile string
		watch         []string
		published     bool
	}{
		{"project defaults", "", nil, false},
		{"profile", "quick", nil, false},
		{"wildcard", "full", nil, false},
		{"published", "quick", nil, true},
		{"explicit watch", "quick", []string{"api"}, false},
	} {
		cfg, err := Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		opt := Options{
			File: file, Profile: tc.profile, Services: tc.watch, Published: tc.published,
			Enabled: map[string]bool{"api": false, "web": true, "removed": true},
			Sources: map[string]string{"web": "local"},
		}
		if err := cfg.Resolve(opt); err != nil {
			t.Fatal(err)
		}
		watched := len(tc.watch) != 0
		api, web := cfg.Projects["api"], cfg.Projects["web"]
		if *api.Deploy != watched || *api.Build != watched || *cfg.Jobs["seed"].Deploy != watched {
			t.Errorf("%s: expected only an explicit watch to start api and seed", tc.name)
		}
		if !*web.Deploy || *web.Build != (!watched && !tc.published) {
			t.Errorf("%s: source choice changed the enabled state or lost precedence", tc.name)
		}
		for _, name := range []string{"redis", "rabbitmq"} {
			if _, ok := cfg.Addons[name]; ok != watched {
				t.Errorf("%s: unexpected connection %s: %t", tc.name, name, ok)
			}
		}
	}
}

func TestValidateDeployment(t *testing.T) {
	target := &DevPatch{Deployment: "web", Container: "app"}
	env := map[string]string{"MODE": "local"}
	for _, tc := range []struct {
		name string
		p    Project
		job  bool
	}{
		{"no overlay", Project{DevPatch: target, Env: env}, false},
		{"job", Project{Overlay: "local", DevPatch: target, Env: env}, true},
		{"wrong target", Project{Overlay: "local", DevPatch: &DevPatch{Deployment: "other", Container: "app"}, Env: env}, false},
		{"missing container", Project{Overlay: "local", DevPatch: &DevPatch{Deployment: "web"}, Env: env}, false},
		{"pod", Project{Overlay: "local", DevPatch: target, Env: env, Pod: object{}}, false},
		{"empty", Project{Overlay: "local", DevPatch: target}, false},
		{"chart", Project{Overlay: "local", DevPatch: target, Env: env, Helm: &Helm{}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.p.validateDeployment("web", ".", tc.job); err == nil {
				t.Fatal("accepted invalid patch")
			}
		})
	}
}
