package preview

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// Gateway pins the platform's HTTPS listener and authorisation proxy in one namespace.
type Gateway struct {
	Domain    string `json:"domain"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	UID       string `json:"uid"`
	Listener  string `json:"listener"`
	Proxy     string `json:"proxy"`
	ProxyUID  string `json:"proxyUID"`
	Port      uint16 `json:"port"`
}

var label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

func (g Gateway) valid() bool {
	for part := range strings.SplitSeq(g.Domain, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return g.UID != "" && g.ProxyUID != "" && g.Port != 0 && label.MatchString(g.Namespace) &&
		label.MatchString(g.Name) && label.MatchString(g.Listener) && label.MatchString(g.Proxy)
}

// Route identifies one generation of a stable HTTPRoute.
type Route struct {
	Gateway    Gateway
	Name       string
	Generation uint64
	Claim      string
}

// Manifest routes only to the trusted proxy. Every handover changes the
// annotations, so a pending delete cannot match a newer resourceVersion.
func (r Route) Manifest() map[string]any {
	const name = "name"
	g := r.Gateway
	return map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute",
		"metadata": map[string]any{
			name: r.Name, "namespace": g.Namespace,
			"annotations": map[string]string{
				"bothy.dev/generation": strconv.FormatUint(r.Generation, 10),
				"bothy.dev/run":        r.Claim,
			},
		},
		"spec": map[string]any{
			"hostnames":  []string{r.Name + "." + g.Domain},
			"parentRefs": []any{map[string]string{name: g.Name, "sectionName": g.Listener}},
			"rules": []any{map[string]any{
				"backendRefs": []any{map[string]any{name: g.Proxy, "port": g.Port}},
			}},
		},
	}
}

// Version holds Kubernetes preconditions for a single write.
type Version struct {
	UID             string `json:"uid"`
	ResourceVersion string `json:"resourceVersion"`
}

// Observation reports the actual binding and ownership in the platform namespace.
type Observation struct {
	Route   Route
	Version Version
	Ready   bool
}

// Routes must reject unexpected specs, filters, ownership and deletion in progress.
// Lookup returns a zero Observation only for NotFound. Ready requires current
// Accepted and ResolvedRefs conditions for the pinned parent and controller.
// Put creates only with an empty version. Updates and deletes require both
// preconditions and must never retry against a different version.
type Routes interface {
	Lookup(ctx context.Context, gateway Gateway, name string) (Observation, error)
	Put(ctx context.Context, route Route, expected Version) error
	Delete(ctx context.Context, route Route, expected Version) error
}
