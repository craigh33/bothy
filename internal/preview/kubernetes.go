package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// Kubernetes operates on the platform's HTTPRoutes through a platform-supplied
// authenticated transport. The project cannot select the API server or controller.
type Kubernetes struct {
	Server     string
	Controller string
	Transport  http.RoundTripper
}

var _ Routes = Kubernetes{}
var claimPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

const (
	apiVersion = "gateway.networking.k8s.io/v1"
	routeKind  = "HTTPRoute"
)

func (k Kubernetes) request(ctx context.Context, method, namespace, name string, body any) ([]byte, error) {
	server, err := url.Parse(k.Server)
	if err != nil || server.Scheme != "https" || server.Hostname() == "" || server.User != nil ||
		server.RawQuery != "" || server.Fragment != "" || k.Transport == nil || k.Controller == "" {
		return nil, ErrDenied
	}
	if !label.MatchString(namespace) ||
		(name == "" && method != http.MethodPost) ||
		(name != "" && !label.MatchString(name)) {
		return nil, ErrDenied
	}
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		input = bytes.NewReader(data)
	}
	endpoint := server.JoinPath(
		"apis",
		apiVersion,
		"namespaces",
		url.PathEscape(namespace),
		"httproutes",
		url.PathEscape(name),
	)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), input)
	if err != nil {
		return nil, ErrDenied
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := k.Transport.RoundTrip(req)
	if err != nil {
		return nil, errors.Join(ErrDenied, ctx.Err())
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound && method == http.MethodGet {
		return nil, nil
	}
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return nil, ErrConflict
	case http.StatusOK, http.StatusAccepted, http.StatusCreated:
		const limit = 1 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || len(data) > limit {
			return nil, ErrDenied
		}
		return data, nil
	default:
		return nil, fmt.Errorf("%w: HTTPRoute API returned %d", ErrDenied, resp.StatusCode)
	}
}

// Put creates once or replaces exactly the version observed by the service.
func (k Kubernetes) Put(ctx context.Context, r Route, expected Version) error {
	if !r.Gateway.valid() || !label.MatchString(r.Name) || !claimPattern.MatchString(r.Claim) || r.Generation == 0 {
		return ErrDenied
	}
	manifest := r.Manifest()
	if expected == (Version{}) {
		_, err := k.request(ctx, http.MethodPost, r.Gateway.Namespace, "", manifest)
		return err
	}
	if expected.UID == "" || expected.ResourceVersion == "" {
		return ErrConflict
	}
	meta, ok := manifest["metadata"].(map[string]any)
	if !ok {
		return ErrDenied
	}
	meta["uid"], meta["resourceVersion"] = expected.UID, expected.ResourceVersion
	_, err := k.request(ctx, http.MethodPut, r.Gateway.Namespace, r.Name, manifest)
	return err
}

// Delete never retries against a replacement route.
func (k Kubernetes) Delete(ctx context.Context, r Route, expected Version) error {
	if !r.Gateway.valid() || expected.UID == "" || expected.ResourceVersion == "" {
		return ErrConflict
	}
	_, err := k.request(ctx, http.MethodDelete, r.Gateway.Namespace, r.Name, map[string]any{
		"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{
			"uid": expected.UID, "resourceVersion": expected.ResourceVersion,
		},
	})
	return err
}

type routeDocument struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Namespace         string            `json:"namespace"`
		Name              string            `json:"name"`
		UID               string            `json:"uid"`
		ResourceVersion   string            `json:"resourceVersion"`
		Generation        int64             `json:"generation"`
		Annotations       map[string]string `json:"annotations"`
		DeletionTimestamp *string           `json:"deletionTimestamp"`
		OwnerReferences   []json.RawMessage `json:"ownerReferences"`
	} `json:"metadata"`
	Spec   json.RawMessage `json:"spec"`
	Status struct {
		Parents []routeParent `json:"parents"`
	} `json:"status"`
}

// Lookup accepts only the expected listener, single hostname and sole proxy backend.
func (k Kubernetes) Lookup(ctx context.Context, g Gateway, name string) (Observation, error) {
	if !g.valid() {
		return Observation{}, ErrDenied
	}
	data, err := k.request(ctx, http.MethodGet, g.Namespace, name, nil)
	if err != nil || data == nil {
		return Observation{}, err
	}
	var doc routeDocument
	if json.Unmarshal(data, &doc) != nil || doc.Kind != routeKind || doc.APIVersion != apiVersion {
		return Observation{}, ErrConflict
	}
	meta := doc.Metadata
	if meta.Name != name || meta.Namespace != g.Namespace || meta.Generation < 1 || meta.UID == "" ||
		meta.ResourceVersion == "" ||
		meta.DeletionTimestamp != nil ||
		len(meta.OwnerReferences) != 0 ||
		len(meta.Annotations) != 2 {
		return Observation{}, ErrConflict
	}
	generation, err := strconv.ParseUint(meta.Annotations["bothy.dev/generation"], 10, 64)
	claim := meta.Annotations["bothy.dev/run"]
	if err != nil || generation == 0 || !claimPattern.MatchString(claim) {
		return Observation{}, ErrConflict
	}
	route := Route{Gateway: g, Name: name, Generation: generation, Claim: claim}
	if !route.matches(doc.Spec) {
		return Observation{}, ErrConflict
	}
	parents := doc.Status.Parents
	return Observation{
		Route: route, Version: Version{UID: meta.UID, ResourceVersion: meta.ResourceVersion},
		Ready: len(parents) == 1 && parents[0].ready(g, k.Controller, meta.Generation),
	}, nil
}

type gatewayRef struct {
	Group       string `json:"group"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	SectionName string `json:"sectionName"`
}

func (p gatewayRef) matches(g Gateway) bool {
	return p.Name == g.Name && p.SectionName == g.Listener && (p.Namespace == "" || p.Namespace == g.Namespace) &&
		(p.Group == "" || p.Group == "gateway.networking.k8s.io") && (p.Kind == "" || p.Kind == "Gateway")
}

type routeParent struct {
	ParentRef      gatewayRef `json:"parentRef"`
	ControllerName string     `json:"controllerName"`
	Conditions     []struct {
		Type               string `json:"type"`
		Status             string `json:"status"`
		ObservedGeneration int64  `json:"observedGeneration"`
	} `json:"conditions"`
}

func (p routeParent) ready(g Gateway, controller string, generation int64) bool {
	if p.ControllerName != controller || !p.ParentRef.matches(g) {
		return false
	}
	accepted, resolved := false, false
	for _, c := range p.Conditions {
		if c.Type != "Accepted" && c.Type != "ResolvedRefs" {
			continue
		}
		if c.ObservedGeneration != generation || c.Status != "True" {
			return false
		}
		if c.Type == "Accepted" {
			accepted = true
		} else {
			resolved = true
		}
	}
	return accepted && resolved
}

// Gateway API may default the path prefix, weight, group and kind. Reject any
// extra match, filter, backend or attachment instead of ignoring unknown fields.
func (r Route) matches(data []byte) bool {
	var spec struct {
		Hostnames  []string     `json:"hostnames"`
		ParentRefs []gatewayRef `json:"parentRefs"`
		Rules      []struct {
			Matches []struct {
				Path struct {
					Type  string `json:"type"`
					Value string `json:"value"`
				} `json:"path"`
			} `json:"matches"`
			BackendRefs []struct {
				Group     string `json:"group"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
				Port      uint16 `json:"port"`
				Weight    *int   `json:"weight"`
			} `json:"backendRefs"`
		} `json:"rules"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&spec) != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return false
	}
	g := r.Gateway
	if len(spec.Hostnames) != 1 || spec.Hostnames[0] != r.Name+"."+g.Domain || len(spec.ParentRefs) != 1 ||
		!spec.ParentRefs[0].matches(g) || len(spec.Rules) != 1 {
		return false
	}
	rule := spec.Rules[0]
	if len(rule.Matches) > 1 || len(rule.BackendRefs) != 1 {
		return false
	}
	if len(rule.Matches) == 1 {
		path := rule.Matches[0].Path
		if path.Type != "PathPrefix" || path.Value != "/" {
			return false
		}
	}
	b := rule.BackendRefs[0]
	return b.Group == "" && (b.Kind == "" || b.Kind == "Service") && b.Name == g.Proxy && b.Port == g.Port &&
		(b.Namespace == "" || b.Namespace == g.Namespace) && (b.Weight == nil || *b.Weight == 1)
}
