package project

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPreview(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, "Dockerfile"),
		[]byte("FROM scratch\nEXPOSE 9090/tcp\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	compose := []byte(
		"services:\n  worker: {image: busybox}\n  api: {build: ., ports: ['9000:8000'], environment: {MODE: preview}}\n",
	)
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), compose, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, image, compose string
		port                 int
		want                 []ServicePreview
	}{
		{"dockerfile", "", "", 0, []ServicePreview{{Name: "app", Ports: []int{9090}}}},
		{"override", "", "", 5000, []ServicePreview{{Name: "app", Ports: []int{5000}}}},
		{"image", "redis", "", 6379, []ServicePreview{{Name: "web", Image: "redis", Ports: []int{6379}}}},
		{"compose", "", "compose.yaml", 0, []ServicePreview{{Name: "api", Ports: []int{8000}}, {Name: "worker", Image: "busybox"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Preview(dir, tc.image, tc.compose, tc.port)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(dir, "bothy.yaml")); !os.IsNotExist(err) {
		t.Fatal("preview touched destination", err)
	}
}
