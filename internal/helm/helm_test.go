package helm

import (
	"strings"
	"testing"
)

func TestChartResources(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{"namespace", "kind: Deployment\nmetadata: {name: app, namespace: other}", "targets namespace other"},
		{"cluster hook", "kind: ClusterRole\nmetadata: {name: role, annotations: {helm.sh/hook: pre-install}}", "cluster-scoped ClusterRole/role"},
		{"namespace hook", "kind: Service\nmetadata: {namespace: other, annotations: {helm.sh/hook: test}}", "targets namespace other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resources chartResources
			if err := resources.read(tc.doc, "bothy-unit"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}
