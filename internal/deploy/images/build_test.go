package images

import (
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

func TestCheckPush(t *testing.T) {
	const registry = "registry.example.test/team"
	for _, tc := range []struct {
		name, mode, image string
		push, ok          bool
	}{
		{"local", cluster.ImageLocal, "web:tag", false, true},
		{"unrequested", cluster.ImageLocal, "web:tag", true, false},
		{"Minikube", cluster.ImageMinikube, "web:tag", false, true},
		{"published only", "", "web:tag", false, false},
		{"registry", cluster.ImageRegistry, registry + "/web:tag", true, true},
		{"wrong path", cluster.ImageRegistry, registry + "-other/web:tag", true, false},
		{"missing push", cluster.ImageRegistry, registry + "/web:tag", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := cluster.Target{Backend: cluster.Existing, ImageMode: tc.mode, Registry: registry}
			if err := checkPush(&s, tc.image, tc.push); (err == nil) != tc.ok {
				t.Fatalf("checkPush = %v", err)
			}
		})
	}
}
