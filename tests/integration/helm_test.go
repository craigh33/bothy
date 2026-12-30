//go:build integration

package integration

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
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/config"
)

func copyHelmExample(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(root, "examples/helm"))); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(dir, "site"), os.DirFS(filepath.Join(root, "examples/site"))); err != nil {
		t.Fatal(err)
	}
	return dir
}

type helmCase struct {
	name, project, want string
	local               bool
}

func TestConfigureHelm(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("requires helm")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []helmCase{
		{"chart", "helm: {chart: chart, values: [values/common.yaml, values/local.yaml]}", "", false},
		{"build", "context: site, build: false, helm: {chart: chart}", "", true},
		{"published", "image: registry:5000/nginx:dev, helm: {chart: chart, release: edge}", "", false},
		{"port", "helm: {chart: chart}, port: 9090", "TCP port 9090", false},
		{"missing", "helm: {chart: chart, values: [missing.yaml]}", "missing.yaml", false},
		{"typo", "image: nginx, helm: {chart: chart, tagKey: other}", "did not use", false},
		{"deployment", "helm: {chart: chart, deployment: other}", "helm.deployment", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.configure(t, root)
		})
	}
}

func (tc helmCase) configure(t *testing.T, root string) {
	dir := copyHelmExample(t, root)
	file := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(file, []byte("projects: {web: {"+tc.project+"}}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	opt := config.Options{File: file}
	if tc.name == "chart" || tc.local {
		opt.Services = []string{"web"}
	}
	if err = cfg.Resolve(opt); err != nil {
		t.Fatal(err)
	}
	s := stack.Stack{
		Target: cluster.Target{
			Commands:  command.Executor{Stdout: os.Stdout, Stderr: os.Stderr},
			Root:      root,
			Owner:     "test",
			Namespace: "bothy-test",
			Out:       filepath.Join(dir, "out"),
			Backend:   "kind",
		},
	}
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
	if release.Service != release.Name+"-site" || release.Deployment != release.Service ||
		slices.Contains(s.Plan.Build, "web") != tc.local {
		t.Fatal(s.Plan)
	}
	tc.checkPipeline(t, dir, s.Out, release.Name)
}

func (tc helmCase) checkPipeline(t *testing.T, dir, out, releaseName string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(out, "skaffold.yaml"))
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
	if r.ChartPath != filepath.Join(dir, "chart") || r.Namespace != "bothy-test" ||
		strings.Contains(string(data), "kubectl:") {
		t.Fatal(string(data))
	}
	switch tc.name {
	case "chart":
		if len(r.Set) > 0 ||
			!slices.Equal(
				r.Values,
				[]string{filepath.Join(dir, "values/common.yaml"), filepath.Join(dir, "values/local.yaml")},
			) {
			t.Fatal(r)
		}
	case "build":
		if r.Set["image.repository"] != "web" {
			t.Fatal(r)
		}
	case "published":
		if r.Set["image.repository"] != "registry:5000/nginx" || r.Set["image.tag"] != "dev" ||
			releaseName != "edge" {
			t.Fatal(r)
		}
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
	if data, err := exec.Command("helm", "package", filepath.Join(root, "examples/helm/chart"), "-d", dir).
		CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	pkg := "storefront-0.1.0.tgz"
	archive, err := os.ReadFile(filepath.Join(dir, pkg))
	if err != nil {
		t.Fatal(err)
	}

	server := chartServer(pkg, archive)
	defer server.Close()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(
		ca,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	t.Setenv("HELM_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("HELM_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("DOCKER_CONFIG", filepath.Join(dir, "docker"))
	for _, tc := range []pullCase{
		{"repository", "storefront", server.URL, "0.1.0"},
		{"oci", "oci://" + server.Listener.Addr().String() + "/charts/storefront", "", "0.1.0"},
		{"mismatch", server.URL + "/" + pkg, "", "0.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.pull(t, root, pkg)
		})
	}
}

type pullCase struct {
	name, chart, repo, version string
}

func (tc pullCase) pull(t *testing.T, root, pkg string) {
	h := &config.Helm{
		Chart:   tc.chart,
		Repo:    tc.repo,
		Version: tc.version,
		Values:  []string{"values/common.yaml", "values/local.yaml"},
	}
	c := config.Config{Projects: map[string]*config.Project{"web": {Helm: h}}}
	if err := c.Resolve(config.Options{File: filepath.Join(root, "examples/helm/bothy.yaml")}); err != nil {
		t.Fatal(err)
	}
	s := stack.Stack{Target: cluster.Target{
		Commands: command.Executor{Stdout: os.Stdout, Stderr: os.Stderr}, Out: t.TempDir(), Namespace: "bothy-test"}}
	patch := &manifest.Environment{
		Deployment: "web-site",
		Container:  "storefront",
		Variables:  []any{map[string]any{"name": "MODE", "value": "local"}},
	}
	release, target, err := helm.Chart(&s.Target, "web", c.Projects["web"], nil, patch)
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
	patch.Container = "unknown"
	s.Out = t.TempDir()
	if _, _, err = helm.Chart(
		&s.Target,
		"web",
		c.Projects["web"],
		nil,
		patch,
	); err == nil ||
		!strings.Contains(err.Error(), "missing Deployment") {
		t.Fatal("remote patch ignored", err)
	}
}

func chartServer(pkg string, archive []byte) *httptest.Server {
	// Serve the same small package as a chart repository and a read-only OCI
	// registry. CI exercises the real Helm client without external downloads.
	metadata := []byte(`{"apiVersion":"v2","name":"storefront","version":"0.1.0"}`)
	layer := fmt.Sprintf("sha256:%x", sha256.Sum256(archive))
	meta := fmt.Sprintf("sha256:%x", sha256.Sum256(metadata))
	manifest := []byte(fmt.Sprintf(`{
      "schemaVersion":2,
      "mediaType":"application/vnd.oci.image.manifest.v1+json",
      "config":{"mediaType":"application/vnd.cncf.helm.config.v1+json","digest":"%s","size":%d},
      "layers":[{"mediaType":"application/vnd.cncf.helm.chart.content.v1.tar+gzip","digest":"%s","size":%d}]
    }`, meta, len(metadata), layer, len(archive)))
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(manifest))
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		switch r.URL.Path {
		case "/index.yaml":
			_, _ = fmt.Fprint(
				w,
				"apiVersion: v1\nentries:\n  storefront:\n    - name: storefront\n      version: 0.1.0\n      urls: [storefront-0.1.0.tgz]\n",
			)
			return
		case "/v2/", "/v2":
			body = []byte("{}")
		case "/v2/charts/storefront/manifests/0.1.0", "/v2/charts/storefront/manifests/" + digest:
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			body = manifest
		case "/v2/charts/storefront/blobs/" + meta:
			body = metadata
		case "/" + pkg, "/v2/charts/storefront/blobs/" + layer:
			body = archive
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Docker-Content-Digest", fmt.Sprintf("sha256:%x", sha256.Sum256(body)))
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	}))
}

func TestHelmEnvironment(t *testing.T) {
	for _, tool := range []string{"helm", "skaffold"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("requires Helm and Skaffold")
		}
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := copyHelmExample(t, root)
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, root, "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "empty"))
	const override = `projects:
  web:
    context: ./site
    helm: {deployment: web-site}
    devPatch: {deployment: web-site, container: storefront}
    env: {MODE: development}
`
	if err := os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), []byte(override), 0600); err != nil {
		t.Fatal(err)
	}
	rendered := runKind(t, dir, bin, "render", "--runtime", "kind")
	if strings.Count(rendered, "value: development") != 1 || !strings.Contains(rendered, "image: nginx:stable-alpine") {
		t.Fatal("offline rendering lost the environment or image", rendered)
	}
	file := filepath.Join(dir, "bothy.yaml")
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(config.Options{File: file, Services: []string{"web"}}); err != nil {
		t.Fatal(err)
	}
	s := stack.Stack{
		Target: cluster.Target{
			Root:      root,
			Out:       t.TempDir(),
			Binary:    bin,
			Namespace: "bothy-test",
			Owner:     "test",
			Backend:   "kind",
			Commands:  command.Executor{},
		},
	}
	if err = s.Configure(cfg, true, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Out, helm.Renderer)
	pipeline, err := os.ReadFile(filepath.Join(s.Out, "skaffold.yaml"))
	if err != nil || strings.Count(string(pipeline), path) != 2 {
		t.Fatal("missing install and upgrade renderer", err)
	}
	artifacts := filepath.Join(dir, "builds.json")
	if err = os.WriteFile(
		artifacts,
		[]byte(`{"builds":[{"imageName":"web","tag":"example.com/ci/web:proof"}]}`),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	source := runKind(
		t,
		dir,
		"helm",
		"template",
		"web",
		"chart",
		"--set-string",
		"image.repository=web",
		"--set-string",
		"image.tag=dev",
	)
	cmd := exec.Command(
		"skaffold",
		"filter",
		"--label=bothy.dev/workspace=test",
		"--post-renderer",
		path,
		"--build-artifacts",
		artifacts,
	)
	cmd.Dir = s.Out
	cmd.Stdin = strings.NewReader(source)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	for _, want := range []string{"value: development", "image: example.com/ci/web:proof", "bothy.dev/workspace: test"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
}
