package config

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Connection maps workload environment variables to keys of an existing namespace Secret.
type Connection struct {
	Secret string
	Keys   map[string]string
}

func (r *addonResolver) registerConnections() error {
	if len(r.cfg.Connections) == 0 {
		return nil
	}
	if r.checkout {
		return errors.New("existing connections require a bothy.yaml workspace")
	}
	managed := map[string]bool{}
	for _, svc := range r.services {
		managed[svc.Secret] = svc.Secret != ""
	}
	validSecret := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	validVariable := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	validKey := regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)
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
		if len(ref.Secret) > 253 || !validSecret.MatchString(ref.Secret) || len(ref.Keys) == 0 {
			return fmt.Errorf("%s: provide an existing Secret name and keys", name)
		}
		for variable, key := range ref.Keys {
			if !validVariable.MatchString(variable) || !validKey.MatchString(key) || key == "." ||
				strings.HasPrefix(key, "..") {
				return fmt.Errorf("%s: invalid environment variable or Secret key", name)
			}
		}
		r.services[name] = Service{Secret: ref.Secret, SecretKeys: ref.Keys}
	}
	return nil
}
