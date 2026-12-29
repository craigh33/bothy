package preview

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRouteMatches(t *testing.T) {
	r := Route{
		Gateway: Gateway{
			Name:      "shared",
			Domain:    "dev.example",
			Listener:  "https",
			Namespace: "platform",
			Proxy:     "gate",
			Port:      8443,
		},
		Name: "pr-42-shop",
	}
	expected, err := json.Marshal(r.Manifest()["spec"])
	if err != nil || !r.matches(expected) {
		t.Fatal("rejected original route", err)
	}
	const spec = `{"hostnames":["pr-42-shop.dev.example"],
 "parentRefs":[{"group":"gateway.networking.k8s.io","kind":"Gateway","name":"shared","sectionName":"https"}],
 "rules":[{"matches":[{"path":{"type":"PathPrefix","value":"/"}}],
 "backendRefs":[{"name":"gate","kind":"Service","group":"","port":8443,"weight":1}]}]}`
	if !r.matches([]byte(spec)) {
		t.Fatal("rejected defaulted fields")
	}
	for _, tc := range []struct{ key, value string }{
		{"pr-42-shop", "other"}, {"shared", "wrong"}, {"https", "http"}, {"gate\"", "app\""},
		{"8443", "80"}, {`"weight":1`, `"weight":0`}, {`"value":"/"`, `"value":"/other"`},
		{`"matches"`, `"filters":[],"matches"`}, {`"port":8443`, `"namespace":"other","port":8443`},
	} {
		changed := strings.Replace(spec, tc.key, tc.value, 1)
		if !json.Valid([]byte(changed)) || r.matches([]byte(changed)) {
			t.Errorf("accepted %s", changed)
		}
	}
}

func TestRouteParentReady(t *testing.T) {
	g := Gateway{Name: "shared", Listener: "https", Namespace: "platform"}
	const parent = `{"parentRef":{"name":"shared","sectionName":"https"},"controllerName":"gateway.example/controller",
 "conditions":[{"type":"Accepted","status":"True","observedGeneration":3},{"type":"ResolvedRefs","status":"True","observedGeneration":3}]}`
	var p routeParent
	if err := json.Unmarshal([]byte(parent), &p); err != nil {
		t.Fatal(err)
	}
	if !p.ready(g, p.ControllerName, 3) || p.ready(g, p.ControllerName, 4) || p.ready(g, "other", 3) {
		t.Fatal("wrong controller or observation")
	}
	for _, tc := range []struct{ key, value string }{{"True", "False"}, {"Accepted", "Unknown"}, {"ResolvedRefs", "Unknown"}, {"https", "other"}} {
		var changed routeParent
		if err := json.Unmarshal(
			bytes.Replace([]byte(parent), []byte(tc.key), []byte(tc.value), 1),
			&changed,
		); err != nil {
			t.Fatal(err)
		}
		if changed.ready(g, p.ControllerName, 3) {
			t.Error("accepted", tc.key, tc.value)
		}
	}
}
