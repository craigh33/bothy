package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

// Helm selects a chart, its values files and the resources Bothy should manage.
type Helm struct {
	Chart         string
	Repo          string
	Version       string
	Values        []string
	Release       string
	Deployment    string
	Service       string
	ImageKey      string `yaml:"imageKey"`
	RepositoryKey string `yaml:"repositoryKey"`
	TagKey        string `yaml:"tagKey"`
}

var chartName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
var chartPath = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)
var helmKey = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)

func (h *Helm) resolve(n, base string) error {
	if h.Chart == "" {
		return fmt.Errorf("%s: helm.chart is required", n)
	}
	if h.Release == "" {
		h.Release = n
	}
	if !Name.MatchString(h.Release) || len(h.Release) > 53 {
		return fmt.Errorf("%s: helm.release must be a lowercase DNS label up to 53 characters", n)
	}
	if h.ImageKey != "" && (h.RepositoryKey != "" || h.TagKey != "") {
		return fmt.Errorf("%s: use helm.imageKey or separate helm.repositoryKey and helm.tagKey", n)
	}
	if h.ImageKey == "" {
		if h.RepositoryKey == "" {
			h.RepositoryKey = "image.repository"
		}
		if h.TagKey == "" {
			h.TagKey = "image.tag"
		}
		if h.TagKey == h.RepositoryKey {
			return fmt.Errorf("%s: helm.tagKey and helm.repositoryKey must differ", n)
		}
	}
	for _, key := range []string{h.ImageKey, h.RepositoryKey, h.TagKey} {
		if key != "" && !helmKey.MatchString(key) {
			return fmt.Errorf("%s: invalid helm image value key %q", n, key)
		}
	}
	if h.Repo == "" && h.Version == "" && !strings.Contains(h.Chart, "://") {
		h.Chart = ResolvePath(base, h.Chart)
	} else {
		// Helm accepts ranges and abbreviated versions. Bothy requires an exact pin.
		v := "v" + strings.TrimPrefix(h.Version, "v")
		if semver.Canonical(v)+semver.Build(v) != v {
			return fmt.Errorf("%s: set helm.version to an exact chart version such as 1.2.3", n)
		}
		source := h.Chart
		if h.Repo != "" {
			if !chartName.MatchString(h.Chart) {
				return fmt.Errorf("%s: helm.repo requires a bare chart name in helm.chart", n)
			}
			source = h.Repo
		}
		u, err := url.Parse(source)
		if err != nil || u.User != nil || strings.ContainsAny(source, "?#") {
			return fmt.Errorf("%s: use a Helm source without credentials, query or fragment", n)
		}
		switch {
		case h.Repo != "":
			if u.Scheme != "https" || u.Hostname() == "" {
				return fmt.Errorf("%s: helm.repo must be an HTTPS repository URL", n)
			}
		case u.Scheme == "oci":
			if u.Hostname() == "" || !chartPath.MatchString(strings.TrimPrefix(u.Path, "/")) {
				return fmt.Errorf("%s: use oci://registry/path/chart in helm.chart and put the version in helm.version", n)
			}
		case u.Scheme == "https":
			if u.Hostname() == "" || !strings.HasSuffix(u.Path, ".tgz") {
				return fmt.Errorf("%s: use an HTTPS chart .tgz URL or set helm.repo and a chart name", n)
			}
		default:
			alias, chart, ok := strings.Cut(h.Chart, "/")
			if !ok || !chartName.MatchString(alias) || !chartName.MatchString(chart) {
				return fmt.Errorf(
					"%s: helm.version requires a remote chart, use helm.repo, alias/chart, an HTTPS .tgz URL or oci://",
					n,
				)
			}
		}
	}
	for i, path := range h.Values {
		if path == "" || strings.Contains(path, "://") {
			return fmt.Errorf("%s: helm.values[%d] must be a local file", n, i)
		}
		h.Values[i] = ResolvePath(base, path)
	}
	return nil
}
