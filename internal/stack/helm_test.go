package stack

import (
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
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
		if err := os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), []byte("projects: {web: {helm: {values: [a.yaml, b.yaml]}}}"), 0600); err != nil {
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
		if *p.Build || p.Helm.Chart != chart || !slices.Equal(p.Helm.Values, []string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")}) {
			t.Fatal(p.Helm)
		}
	}
}

func TestConfigureHelm(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("requires helm")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, project, want string
		local               bool
	}{
		{"chart", "helm: {chart: chart, values: [values/common.yaml, values/local.yaml]}", "", false},
		{"build", "context: site, build: false, helm: {chart: chart}", "", true},
		{"published", "image: registry:5000/nginx:dev, helm: {chart: chart, release: edge}", "", false},
		{"port", "helm: {chart: chart}, port: 9090", "TCP port 9090", false},
		{"missing", "helm: {chart: chart, values: [missing.yaml]}", "missing.yaml", false},
		{"typo", "image: nginx, helm: {chart: chart, tagKey: other}", "did not use", false},
		{"deployment", "helm: {chart: chart, deployment: other}", "helm.deployment", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(filepath.Join(root, "examples/helm"))); err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(filepath.Join(dir, "site"), os.DirFS(filepath.Join(root, "examples/site"))); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "bothy.yaml")
			if err := os.WriteFile(file, []byte("projects: {web: {"+tc.project+"}}"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Read(file, false)
			if err != nil {
				t.Fatal(err)
			}
			opt := Options{File: file}
			if tc.name == "chart" || tc.local {
				opt.Services = []string{"web"}
			}
			if err = cfg.Resolve(opt); err != nil {
				t.Fatal(err)
			}
			s := Stack{Root: root, Owner: "test", Namespace: "bothy-test", Out: filepath.Join(dir, "out"), Backend: "kind"}
			err = s.Configure(cfg, true, nil)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected %s, got %v", tc.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			release := s.Plan.Releases["web"]
			if release.Service != release.Name+"-site" || release.Deployment != release.Service || slices.Contains(s.Plan.Build, "web") != tc.local {
				t.Fatal(s.Plan)
			}
			data, err := os.ReadFile(filepath.Join(s.Out, "skaffold.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var pipeline struct {
				Deploy struct {
					Helm struct {
						Releases []struct {
							ChartPath string            `yaml:"chartPath"`
							Values    []string          `yaml:"valuesFiles"`
							Set       map[string]string `yaml:"setValues"`
							Namespace string
						}
					}
				}
			}
			if err = yaml.Unmarshal(data, &pipeline); err != nil || len(pipeline.Deploy.Helm.Releases) != 1 {
				t.Fatal(err, string(data))
			}
			r := pipeline.Deploy.Helm.Releases[0]
			if r.ChartPath != filepath.Join(dir, "chart") || r.Namespace != "bothy-test" || strings.Contains(string(data), "kubectl:") {
				t.Fatal(string(data))
			}
			switch tc.name {
			case "chart":
				if len(r.Set) > 0 || !slices.Equal(r.Values, []string{filepath.Join(dir, "values/common.yaml"), filepath.Join(dir, "values/local.yaml")}) {
					t.Fatal(r)
				}
			case "build":
				if r.Set["image.repository"] != "web" {
					t.Fatal(r)
				}
			case "published":
				if r.Set["image.repository"] != "registry:5000/nginx" || r.Set["image.tag"] != "dev" || release.Name != "edge" {
					t.Fatal(r)
				}
			}
		})
	}
}

func TestPullHelm(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Helm subprocess uses SSL_CERT_FILE for the test CA on Linux")
	}
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("requires helm")
	}
	dir := t.TempDir()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := exec.Command("helm", "package", filepath.Join(root, "examples/helm/chart"), "-d", dir).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	pkg := "storefront-0.1.0.tgz"
	archive, err := os.ReadFile(filepath.Join(dir, pkg))
	if err != nil {
		t.Fatal(err)
	}

	// Serve the same small package as a chart repository and a read-only OCI
	// registry. CI exercises the real Helm client without external downloads.
	config := []byte(`{"apiVersion":"v2","name":"storefront","version":"0.1.0"}`)
	layer := fmt.Sprintf("sha256:%x", sha256.Sum256(archive))
	meta := fmt.Sprintf("sha256:%x", sha256.Sum256(config))
	manifest := []byte(fmt.Sprintf(`{
      "schemaVersion":2,
      "mediaType":"application/vnd.oci.image.manifest.v1+json",
      "config":{"mediaType":"application/vnd.cncf.helm.config.v1+json","digest":"%s","size":%d},
      "layers":[{"mediaType":"application/vnd.cncf.helm.chart.content.v1.tar+gzip","digest":"%s","size":%d}]
    }`, meta, len(config), layer, len(archive)))
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(manifest))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		switch r.URL.Path {
		case "/index.yaml":
			fmt.Fprint(w, "apiVersion: v1\nentries:\n  storefront:\n    - name: storefront\n      version: 0.1.0\n      urls: [storefront-0.1.0.tgz]\n")
			return
		case "/v2/", "/v2":
			body = []byte("{}")
		case "/v2/charts/storefront/manifests/0.1.0", "/v2/charts/storefront/manifests/" + digest:
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			body = manifest
		case "/v2/charts/storefront/blobs/" + meta:
			body = config
		case "/" + pkg, "/v2/charts/storefront/blobs/" + layer:
			body = archive
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Docker-Content-Digest", fmt.Sprintf("sha256:%x", sha256.Sum256(body)))
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Write(body)
	}))
	defer server.Close()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	t.Setenv("HELM_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("HELM_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("DOCKER_CONFIG", filepath.Join(dir, "docker"))
	for _, tc := range []struct{ name, chart, repo, version string }{
		{"repository", "storefront", server.URL, "0.1.0"},
		{"oci", "oci://" + server.Listener.Addr().String() + "/charts/storefront", "", "0.1.0"},
		{"mismatch", server.URL + "/" + pkg, "", "0.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &Helm{Chart: tc.chart, Repo: tc.repo, Version: tc.version, Values: []string{"values/common.yaml", "values/local.yaml"}}
			c := Config{Projects: map[string]*Project{"web": {Helm: h}}}
			if err := c.Resolve(Options{File: filepath.Join(root, "examples/helm/bothy.yaml")}); err != nil {
				t.Fatal(err)
			}
			s := Stack{Out: t.TempDir(), Namespace: "bothy-test"}
			release, target, err := s.chart("web", c.Projects["web"], nil)
			if tc.name == "mismatch" {
				if err == nil || !strings.Contains(err.Error(), "does not match helm.version") {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if target.Deployment != "web-site" || release["chartPath"] != filepath.Join(s.Out, "charts", "web", pkg) ||
				!slices.Equal(release["valuesFiles"].([]string), h.Values) {
				t.Fatal(target, release)
			}
		})
	}
}
