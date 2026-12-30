package compose

import (
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

func TestStop(t *testing.T) {
	i := Instance{
		Owner:      "ours",
		Project:    "bothy-a",
		Containers: []string{"recorded"},
		Networks:   []string{"network-id"},
		Volumes:    []string{"named"},
	}
	for _, tc := range []struct {
		name, id, owner string
		stop            bool
	}{
		{"same", "recorded", "ours", true},
		{"replaced", "other", "ours", false},
		{"foreign", "recorded", "other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var actions []string
			r := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				args := cmd.Args[1:]
				switch args[1] {
				case "ls":
					return map[string]string{"container": tc.id, "network": "network-id", "volume": "named"}[args[0]], nil
				case "inspect":
					return tc.owner, nil
				default:
					actions = append(actions, strings.Join(args, " "))
					return "", nil
				}
			}}
			e := Engine{Runner: r}
			current := i
			err := e.Stop(t.Context(), &current)
			if !tc.stop {
				if !errors.Is(err, ErrOwnership) || len(actions) != 0 {
					t.Fatal(err, actions)
				}
				return
			}
			if err != nil ||
				!slices.Equal(
					actions,
					[]string{"container stop recorded", "container rm recorded", "network rm network-id"},
				) {
				t.Fatal(err, actions)
			}
		})
	}
}

func TestConnect(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	r := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		if slices.Contains(cmd.Args, "show") {
			return "remote", nil
		}
		return "tcp://example.com", nil
	}}
	if _, err := Connect(t.Context(), r); err == nil {
		t.Fatal("accepted remote engine")
	}
}

func TestResolve(t *testing.T) {
	p := Plan{Project: "bothy-test", Services: []Service{{Name: "api", Enabled: true}}}
	for _, model := range []string{
		`{"name":"other","services":{"api":{"image":"busybox"}}}`,
		`{"name":"bothy-test","services":{"api":{"image":"busybox","privileged":true}}}`,
		`{"name":"bothy-test","services":{"api":{"image":"busybox","ports":[{"target":8080,"published":"80"}]}}}`,
		`{"name":"bothy-test","services":{"api":{"image":"busybox","volumes":[{"type":"bind","source":"/PRIVATE"}]}}}`,
		`{"name":"bothy-test","services":{"api":{"image":"busybox"}},"volumes":{"data":{"name":"foreign"}}}`,
	} {
		r := &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) { return model, nil }}
		e := Engine{Runner: r}
		if _, err := e.Resolve(
			t.Context(),
			".",
			Spec{},
			p,
			"test",
		); err == nil ||
			strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal(err)
		}
	}
}

func TestResolveDollars(t *testing.T) {
	r := &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) {
		return `{"name":"bothy-test","services":{"api":{"image":"busybox",
        "command":["echo $$HOME $$$$"],"environment":{"VALUE":"a$$b"},
        "healthcheck":{"test":["CMD-SHELL","test -n $$READY"]}}}}`, nil
	}}
	p := Plan{Project: "bothy-test", Services: []Service{{Name: "api", Enabled: true}}}
	s := Spec{Links: map[string][]Link{"api": {{Variable: "URL", URL: "https://example.org/$value/$$"}}}}
	e := Engine{Runner: r}
	data, err := e.Resolve(t.Context(), ".", s, p, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"echo $$HOME $$$$"`, `"a$$b"`, `"test -n $$READY"`, `"https://example.org/$$value/$$$$"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s in %s", want, data)
		}
	}
}

func TestApplyLinks(t *testing.T) {
	fields := map[string]json.RawMessage{"environment": json.RawMessage(`{"URL":"original"}`)}
	m := model{Services: map[string]map[string]json.RawMessage{"api": fields}}
	links := map[string][]Link{"api": {{Alias: "payments", Variable: "URL", URL: "https://team.example.com"}}}
	if err := m.applyLinks(links); err == nil || string(fields["environment"]) != `{"URL":"original"}` {
		t.Fatal("overwrote existing variables")
	}
}

func TestFunctionPort(t *testing.T) {
	data := json.RawMessage(`[{"target":8080,"host_ip":"127.0.0.1","protocol":"tcp"}]`)
	if !validPorts(data, 8080) || validPorts(data, 80) || validPorts(nil, 8080) {
		t.Fatal("required binding ignored")
	}
}
