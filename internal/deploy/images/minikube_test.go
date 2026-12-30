package images

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestLoadMinikube(t *testing.T) {
	const (
		list    = "minikube image ls -p team"
		inspect = "docker image inspect --format={{.Id}} web:build"
	)
	digest := strings.Repeat("a", 64)
	load := "minikube image load --daemon -p team web:" + digest
	for _, tc := range []struct {
		name, available, id, failAt string
		commands                    []string
	}{
		{"profile daemon", "docker.io/library/web:build", "", "", []string{list}},
		{"cached", "docker.io/library/web:" + digest, "sha256:" + digest, "", []string{list, inspect}},
		{"host daemon", "docker.io/library/other:build", "sha256:" + digest, "", []string{list, inspect, load}},
		{"lookup failed", "", "", list, []string{list}},
		{"inspect failed", "", "", inspect, []string{list, inspect}},
		{"load failed", "", "sha256:" + digest, load, []string{list, inspect, load}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			failed := errors.New("command failed")
			record := func(cmd *exec.Cmd) error {
				line := strings.Join(cmd.Args, " ")
				calls = append(calls, line)
				if line == tc.failAt {
					return failed
				}
				return nil
			}
			s := cluster.Target{
				Backend:   cluster.Existing,
				ImageMode: cluster.ImageMinikube,
				Cluster:   "team",
				Context:   "team",
			}
			s.Commands = &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				if cmd.Args[0] == "docker" {
					return tc.id, record(cmd)
				}
				return tc.available, record(cmd)
			}, RunFunc: record}
			err := LoadMinikube(&s, "web", "web:build")
			if (tc.failAt == "") != (err == nil) || !slices.Equal(calls, tc.commands) {
				t.Fatalf("load: %v, commands %q", err, calls)
			}
		})
	}
}

func TestLoadMinikubeRejectsOtherTargets(t *testing.T) {
	s := cluster.Target{Backend: cluster.Existing, ImageMode: cluster.ImageMinikube, Cluster: "team", Context: "team"}
	for _, ref := range []string{"", "web", "web:", "web:-all", "other:build"} {
		if LoadMinikube(&s, "web", ref) == nil {
			t.Fatalf("accepted %s", ref)
		}
	}
	s.Context = "other"
	if LoadMinikube(&s, "web", "web:build") == nil {
		t.Fatal("accepted a different profile")
	}
	s.Context = s.Cluster
	s.ImageMode = cluster.ImageLocal
	if LoadMinikube(&s, "web", "web:build") == nil {
		t.Fatal("accepted an unrelated runtime")
	}
	if Load(&s, map[string]string{"web": "web:build"}) == nil {
		t.Fatal("accepted direct node import")
	}
	if _, err := PreloadImage(&s, Preload{}); err == nil {
		t.Fatal("accepted direct node preload")
	}
}
