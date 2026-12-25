package postgres

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/tests/mocks"
)

const (
	current  = "postgres"
	legacy   = ".postgres-16"
	postgis  = "postgis/postgis:16-3.5"
	newImage = "postgres:19-alpine"
	server19 = "postgres (PostgreSQL) 19.1\n"
	server16 = "postgres (PostgreSQL) 16.12 (Debian)\n"
)

type volumeCase struct {
	name, claim, image, output, want, create string
}

func TestVolume(t *testing.T) {
	for _, tc := range []volumeCase{
		{"fresh", "", newImage, server19 + "empty", current, "19"},
		{"override", "", postgis, server16 + "empty", current, "16"},
		{"legacy", "postgres-data:", newImage, server19 + "empty", legacy, ""},
		{"retained", "postgres-data:16", newImage, server19 + "16", legacy, ""},
		{"mislabelled", "postgres-data:19:", newImage, server19 + "16", "", ""},
		{"removed override", "postgres-data:16:true", newImage, server19 + "16", "", ""},
		{"same major but custom", "postgres-data:19:true", newImage, server19 + "19", "", ""},
		{"retained override", "postgres-data:16:true", postgis, server16 + "16", current, ""},
		{"mislabelled with override", "postgres-data:19", postgis, server16 + "16", current, ""},
		{"incompatible override", "postgres-data:19", postgis, server16 + "19", "", ""},
		{"current", "postgres-data:19", newImage, server19 + "19", current, ""},
		{"unsupported", "postgres-data:18", newImage, server19 + "18", "", ""},
		{"unreadable", "postgres-data:19", newImage, server19 + "broken", "", ""},
		{"unverified image", "", postgis, "unknown", "", ""},
		{"invalid response", "other:19", newImage, server19 + "empty", "", ""},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc volumeCase) run(t *testing.T) {
	t.Helper()
	commands := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			args := strings.Join(cmd.Args, " ")
			switch {
			case cmd.Args[1] == "kustomize":
				image := tc.image
				if strings.HasSuffix(args, legacy) && image == newImage {
					image = "postgres:16-alpine"
				}
				return fmt.Sprintf(
					"kind: Service\n---\nkind: Deployment\nmetadata: {name: postgres}\nspec: {template: {spec: {containers: [{name: postgres, image: %s}]}}}",
					image,
				), nil
			case strings.Contains(args, " get pvc "):
				return tc.claim, nil
			case strings.Contains(args, " run bothy-pg-"):
				if !strings.Contains(args, "--image="+tc.image) ||
					strings.Contains(args, `"readOnly":true`) != (tc.claim != "") {
					t.Fatalf("unsafe probe %s", args)
				}
				return tc.output, nil
			default:
				t.Fatalf("unexpected command %s", args)
				return "", nil
			}
		},
		RunFunc: func(cmd *exec.Cmd) error {
			if tc.create == "" ||
				strings.Join(cmd.Args, " ") != "kubectl --context kind-local -n bothy-test create -f -" {
				t.Fatalf("unexpected creation %v", cmd.Args)
			}
			body, err := io.ReadAll(cmd.Stdin)
			if strings.Contains(string(body), `"bothy.dev/postgres-custom":"true"`) != (tc.image == postgis) {
				t.Fatalf("incorrect image marker: %s", body)
			}
			if err != nil || !strings.Contains(string(body), `"bothy.dev/postgres-major":"`+tc.create+`"`) {
				t.Fatalf("invalid claim %s (%v)", body, err)
			}
			return nil
		},
	}
	target := cluster.Target{Commands: commands, Root: "../..", Context: "kind-local", Namespace: "bothy-test"}
	got, err := Volume(&target, current, legacy)
	if got != tc.want || (err != nil) != (tc.want == "") ||
		(len(commands.RunCalls()) == 1) != (tc.create != "") {
		t.Fatalf("overlay %q, error %v, writes %d", got, err, len(commands.RunCalls()))
	}
}
func TestVolumeFailure(t *testing.T) {
	failed := errors.New("kubectl failed")
	for failAt := 1; failAt <= 4; failAt++ {
		calls := 0
		commands := &mocks.MockRunner{
			OutputFunc: func(*exec.Cmd) (string, error) {
				calls++
				if calls == failAt {
					return "", failed
				}
				switch calls {
				case 1:
					return "", nil
				case 2:
					return "kind: Deployment\nmetadata: {name: postgres}\nspec: {template: {spec: {containers: [{name: postgres, image: postgres:19}]}}}", nil
				default:
					return "postgres (PostgreSQL) 19.1\nempty", nil
				}
			},
			RunFunc: func(*exec.Cmd) error { calls++; return failed },
		}
		target := cluster.Target{Commands: commands, Root: "../.."}
		if got, err := Volume(
			&target,
			"postgres",
			".postgres-16",
		); got != "" || !errors.Is(err, failed) ||
			calls != failAt {
			t.Fatalf("step %d: %s, %v after %d calls", failAt, got, err, calls)
		}
	}
}
