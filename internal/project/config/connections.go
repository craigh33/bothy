package config

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/compose"
)

const httpsScheme = "https"

// Endpoint supplies a team URL to a workload. Credentials use Secret references.
type Endpoint struct {
	Variable string
	URL      string
	Service  string
}

// Connection supplies an existing endpoint, a Secret reference or both.
type Connection struct {
	Endpoint  *Endpoint
	CheckPath string `yaml:"checkPath"`
	Secret    string
	Keys      map[string]string
}

func (r *addonResolver) registerConnections() error {
	if len(r.cfg.Connections) == 0 {
		return nil
	}
	if r.checkout {
		return errors.New("existing connections require a bothy.yaml workspace")
	}
	// Bootstrap Secrets belong to the servers and are absent from the client catalogue.
	managed := map[string]bool{MongoAdminSecret: true, MySQLSecretName + "-root": true}
	for _, svc := range r.services {
		managed[svc.Secret] = svc.Secret != ""
	}
	for _, name := range slices.Sorted(maps.Keys(r.cfg.Connections)) {
		ref := r.cfg.Connections[name]
		_, service := r.services[name]
		_, addon := r.cfg.Addons[name]
		_, external := r.cfg.External[name]
		if !Name.MatchString(name) || service || addon || external || slices.Contains(Builtins(), name) ||
			r.cfg.Projects[name] != nil ||
			r.cfg.Jobs[name] != nil {
			return fmt.Errorf("connection %q needs a unique name distinct from service names", name)
		}
		if _, local := r.cfg.Secrets[ref.Secret]; local || managed[ref.Secret] {
			return fmt.Errorf("%s: choose a Secret outside Bothy's managed resources", name)
		}
		svc, err := ref.resolve(r.cfg.External)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		r.services[name] = svc
	}
	return nil
}

var (
	validSecret    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	validVariable  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	validKey       = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)
	validCheckPath = regexp.MustCompile(`^/[a-zA-Z0-9_-]+(/[a-zA-Z0-9_-]+)*$`)
)

func (c Connection) resolve(external ExternalWorkloads) (Service, error) {
	if c.CheckPath != "" && !validCheckPath.MatchString(c.CheckPath) {
		return Service{}, errors.New("provide an absolute application checkPath without query parameters")
	}
	svc := Service{Secret: c.Secret, SecretKeys: c.Keys}
	if ep := c.Endpoint; ep != nil {
		if err := ep.validate(external); err != nil {
			return Service{}, err
		}
		svc.Env = map[string]string{ep.Variable: ep.URL}
		if c.Secret == "" && len(c.Keys) == 0 {
			return svc, nil
		}
	}
	if len(c.Secret) > 253 || !validSecret.MatchString(c.Secret) || len(c.Keys) == 0 {
		return Service{}, errors.New("provide an existing Secret name and keys")
	}
	for variable, key := range c.Keys {
		if !validVariable.MatchString(variable) || !validKey.MatchString(key) || key == "." ||
			strings.HasPrefix(key, "..") || svc.Env[variable] != "" {
			return Service{}, errors.New("invalid or duplicate environment variable or Secret key")
		}
	}
	return svc, nil
}

func (e Endpoint) validate(external ExternalWorkloads) error {
	if !validVariable.MatchString(e.Variable) {
		return errors.New("supply an endpoint variable")
	}
	if _, ok := external[e.Service]; e.Service != "" && !ok {
		return errors.New("endpoint service must name an external workload")
	}
	address, err := url.Parse(e.URL)
	if err != nil || address.Scheme != httpsScheme || address.Hostname() == "" || address.User != nil ||
		strings.ContainsAny(e.URL, "?#") || strings.HasSuffix(address.Host, ":") {
		return errors.New("provide an HTTPS endpoint without credentials, a query or a fragment")
	}
	if port := address.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return errors.New("invalid endpoint port")
		}
	}
	return nil
}

func (c *Config) composeConnections() error {
	for name, ref := range c.Connections {
		if !Name.MatchString(name) || ref.Endpoint == nil || ref.Secret != "" || len(ref.Keys) != 0 ||
			ref.CheckPath != "" {
			return errors.New("use a named HTTPS endpoint for Compose connections")
		}
		if err := ref.Endpoint.validate(nil); err != nil {
			return err
		}
	}
	c.Compose.Links = map[string][]compose.Link{}
	for service, aliases := range c.Compose.Connect {
		seen := map[string]bool{}
		for _, alias := range aliases {
			ep := c.Connections[alias].Endpoint
			if ep == nil || seen[ep.Variable] {
				return errors.New("unknown connection or duplicate Compose variable")
			}
			seen[ep.Variable] = true
			c.Compose.Links[service] = append(
				c.Compose.Links[service],
				compose.Link{Alias: alias, Variable: ep.Variable, URL: ep.URL},
			)
		}
	}
	return nil
}
