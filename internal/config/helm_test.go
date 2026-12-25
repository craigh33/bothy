package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestResolveHelm(t *testing.T) {
	for _, tc := range []struct{ name, spec, want string }{
		{"chart", "helm: {}", "helm.chart"},
		{"overlay", "helm: {chart: .}, overlay: deploy", "overlay"},
		{"runtime", "helm: {chart: .}, env: {MODE: dev}", "helm.values"},
		{"connection", "helm: {chart: .}, connect: [postgres]", "helm.values"},
		{"keys", "helm: {chart: ., imageKey: image, tagKey: tag}", "helm.imageKey"},
		{"release", "helm: {chart: ., release: BAD}", "helm.release"},
		{"values", "helm: {chart: ., values: ['']}", "helm.values[0]"},
		{"missing version", "helm: {chart: web, repo: https://charts.example.test}", "helm.version"},
		{"floating", "helm: {chart: oci://registry.example.test/charts/web, version: latest}", "helm.version"},
		{"range", "helm: {chart: team/web, version: '^1.0.0'}", "helm.version"},
		{"partial", "helm: {chart: team/web, version: '1.2'}", "helm.version"},
		{"local pin", "helm: {chart: ./chart, version: 1.2.3}", "helm.version"},
		{"two sources", "helm: {chart: oci://registry.example.test/charts/web, repo: https://charts.example.test, version: 1.2.3}", "bare chart"},
		{"http", "helm: {chart: web, repo: http://charts.example.test, version: 1.2.3}", "HTTPS"},
		{"credentials", "helm: {chart: web, repo: https://user@charts.example.test, version: 1.2.3}", "credentials"},
		{"query", "helm: {chart: 'https://charts.example.test/web.tgz?key=value', version: 1.2.3}", "query"},
		{"oci tag", "helm: {chart: oci://registry.example.test/apps/web:1.2.3, version: 1.2.3}", "helm.version"},
		{"remote values", "helm: {chart: ./chart, values: [https://charts.example.test/web.yaml]}", "local file"},
		{"unknown", "helm: {chart: ., value: []}", "field value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bothy.yaml")
			if err := os.WriteFile(file, []byte("projects: {web: {"+tc.spec+"}}"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Read(file, false)
			if err == nil {
				err = cfg.Resolve(Options{File: file})
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s, got %v", tc.want, err)
			}
		})
	}
}

func TestResolveRemoteCharts(t *testing.T) {
	for _, chart := range []string{"team/web", "oci://registry.example.test:5000/apps/web", "https://charts.example.test/web.tgz"} {
		dir := t.TempDir()
		file := filepath.Join(dir, "bothy.yaml")
		spec := "projects: {web: {helm: {chart: " + chart + ", version: 1.2.3-rc.1+build.2, values: [common.yaml]}}}"
		if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "bothy.local.yaml"),
			[]byte("projects: {web: {helm: {values: [a.yaml, b.yaml]}}}"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		cfg, err := Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = cfg.Resolve(Options{File: file, Services: []string{"web"}}); err != nil {
			t.Fatal(err)
		}
		p := cfg.Projects["web"]
		if *p.Build || p.Helm.Chart != chart ||
			!slices.Equal(p.Helm.Values, []string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")}) {
			t.Fatal(p.Helm)
		}
	}
}

func TestResolveHelmSources(t *testing.T) {
	for _, tc := range []struct {
		name, context  string
		opt            Options
		build, invalid bool
	}{
		{"watch", "", Options{Services: []string{"web"}}, false, false},
		{"stale", "", Options{Sources: map[string]string{"web": "local"}}, false, true},
		{"published", "", Options{Published: true, Sources: map[string]string{"web": "local"}}, false, false},
		{"selected build", "src", Options{Services: []string{"web"}}, true, false},
		{"saved build", "src", Options{Sources: map[string]string{"web": "local"}}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := false
			p := &Project{Helm: &Helm{Chart: "./chart"}, Context: tc.context, Build: &build}
			cfg := Config{Projects: map[string]*Project{"web": p}}
			err := cfg.Resolve(tc.opt)
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "bothy use default web") {
					t.Fatalf("wanted recovery instructions, got %v", err)
				}
				return
			}
			if err != nil || !*p.Deploy || *p.Build != tc.build {
				t.Fatalf("got %+v, %v, want build=%t", p, err, tc.build)
			}
		})
	}
}
