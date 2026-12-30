package mongodb

import (
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestProvision(t *testing.T) {
	seen := map[string]bool{}
	for _, owner := range []string{"first", "second"} {
		stored := provisionFixture(t, owner)
		admin, app := stored[config.MongoAdminSecret], stored[config.MongoSecretName]
		if len(admin) != 2 || len(app) != 2 ||
			app[config.MongoURI] != "mongodb://bothy:"+app["password"]+"@mongodb:27017/app?replicaSet=bothy&authSource=app" {
			t.Fatal("unexpected MongoDB credential scope")
		}
		for _, value := range []string{app["password"], admin["root"], admin["keyfile"]} {
			if value == "" || seen[value] {
				t.Fatal("missing or reused credential")
			}
			seen[value] = true
		}
	}
}

func provisionFixture(t *testing.T, owner string) map[string]map[string]string {
	t.Helper()
	stored := map[string]map[string]string{}
	w := cluster.Target{Backend: "kind", Context: "kind-local", Owner: owner, Namespace: "bothy-" + owner}
	w.Commands = &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		if !slices.Equal(cmd.Args[:5], []string{"kubectl", "--context", "kind-local", "-n", w.Namespace}) {
			t.Fatal(cmd.Args)
		}
		if cmd.Args[5] == "get" {
			return "", nil
		}
		if cmd.Args[5] != "create" || cmd.Stdin == nil {
			t.Fatal("expected creation over stdin")
		}
		var resource struct {
			Metadata struct {
				Name   string            `json:"name"`
				Labels map[string]string `json:"labels"`
			} `json:"metadata"`
			Immutable  bool              `json:"immutable"`
			StringData map[string]string `json:"stringData"`
		}
		if err := json.NewDecoder(cmd.Stdin).Decode(&resource); err != nil {
			t.Fatal(err)
		}
		if resource.Metadata.Labels[ownerLabel] != owner {
			t.Fatal("missing owner")
		}
		if resource.Metadata.Name == claimName {
			return "uid-" + owner, nil
		}
		if !resource.Immutable || resource.Metadata.Labels[claimLabel] != "uid-"+owner {
			t.Fatal("credentials not pinned to storage")
		}
		stored[resource.Metadata.Name] = resource.StringData
		return "", nil
	}}
	if err := Provision(&w); err != nil {
		t.Fatal(err)
	}
	return stored
}

func TestRetainedData(t *testing.T) {
	const (
		bound   = "uid:shop:Bound:"
		present = "id:uid:true:"
	)
	for _, tt := range []struct {
		name, volume, client, admin string
	}{
		{"valid", bound, present, present},
		{"missing client", bound, "", present},
		{"missing bootstrap", bound, present, ""},
		{"missing claim", "", present, present},
		{"lost", "uid:shop:Lost:", present, present},
		{"pending", "uid:shop:Pending:", present, present},
		{"terminating", bound + "soon", present, present},
		{"other owner", "uid:other:Bound:", present, present},
		{"replaced claim", "new:shop:Bound:", present, present},
		{"unbound credential", bound, present, "id::true:"},
		{"modified secret", bound, "id:uid:false:", present},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := cluster.Target{Backend: "kind", Owner: "shop", Namespace: "bothy-shop"}
			w.Commands = &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				if cmd.Args[5] != "get" || cmd.Stdin != nil {
					t.Fatal("attempted mutation of retained resources")
				}
				return map[string]string{
					claimName: tt.volume, config.MongoSecretName: tt.client, config.MongoAdminSecret: tt.admin,
				}[cmd.Args[7]], nil
			}}
			if err := Provision(&w); (err == nil) != (tt.name == "valid") {
				t.Fatal(err)
			}
		})
	}
}

func TestProvisionErrors(t *testing.T) {
	w := cluster.Target{
		Backend:   cluster.Existing,
		Owner:     "shop",
		Namespace: "bothy-shop",
		Commands:  &mocks.MockRunner{},
	}
	if err := Provision(&w); err == nil {
		t.Fatal("accepted a team cluster")
	}
	w.Backend = "kind"
	for _, fail := range []int{1, 4, 5} {
		calls := 0
		w.Commands = &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) {
			calls++
			if calls == fail {
				return "", errors.New("raw-response")
			}
			if calls == 4 {
				return "uid", nil
			}
			return "", nil
		}}
		if err := Provision(
			&w,
		); err == nil || calls != fail ||
			fail == 5 && strings.Contains(err.Error(), "raw-response") {
			t.Fatal("provision did not stop safely")
		}
	}
}
