package postgres

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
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
				return "", nil
			case strings.Contains(args, " wait pod/bothy-pg-"):
				return "0\n" + tc.output, nil
			case strings.Contains(args, " delete pod/bothy-pg-"):
				return "", nil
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
	target := cluster.Target{Commands: commands, Root: "../../..", Context: "kind-local", Namespace: "bothy-test"}
	got, err := Volume(&target, current, legacy)
	if got != tc.want || (err != nil) != (tc.want == "") ||
		(len(commands.RunCalls()) == 1) != (tc.create != "") {
		t.Fatalf("overlay %q, error %v, writes %d", got, err, len(commands.RunCalls()))
	}
}
func TestVolumeFailure(t *testing.T) {
	failed := errors.New("kubectl failed")
	// A failed wait still requires deleting the probe.
	for _, tc := range []struct{ failAt, wantCalls int }{{1, 1}, {2, 2}, {3, 3}, {4, 5}, {5, 5}, {6, 6}} {
		failAt := tc.failAt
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
					return "0\n" + server19 + "empty", nil
				}
			},
			RunFunc: func(*exec.Cmd) error { calls++; return failed },
		}
		target := cluster.Target{Commands: commands, Root: "../../.."}
		if got, err := Volume(
			&target,
			"postgres",
			".postgres-16",
		); got != "" || !errors.Is(err, failed) ||
			calls != tc.wantCalls {
			t.Fatalf("step %d: %s, %v after %d calls", failAt, got, err, calls)
		}
	}
}

func TestVersionProbeLifecycle(t *testing.T) {
	var calls [][]string
	failed := errors.New("wait failed")
	commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		args := cmd.Args[5:]
		calls = append(calls, args)
		if args[0] == "wait" {
			return "", failed
		}
		return "", nil
	}}
	target := cluster.Target{Commands: commands, Context: "kind-test", Namespace: "bothy-test"}
	if _, _, err := versions(&target, newImage, true); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if len(calls) != 3 {
		t.Fatal(calls)
	}
	run, wait, cleanup := calls[0], calls[1], calls[2]
	pod := "pod/" + run[1]
	if run[0] != "run" || slices.Contains(run, "--attach") || slices.Contains(run, "--rm") ||
		!strings.Contains(strings.Join(run, " "), "/dev/termination-log") {
		t.Fatal(run)
	}
	if wait[0] != "wait" || wait[1] != pod ||
		!strings.Contains(strings.Join(wait, " "), "state.terminated.exitCode") ||
		cleanup[0] != "delete" ||
		cleanup[1] != pod {
		t.Fatal(calls)
	}
}

func TestVersions(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		want      string
	}{
		{"already exited", "0\n" + server19 + "16", ""},
		{"nonzero", "1\n" + server19 + "16", "failed"},
		{"missing", "0\n", "missing"},
		{"partial", "0\n" + server19, "cannot verify"},
		{"ambiguous", "0\n" + server19 + "16\nempty", "cannot verify"},
		{"malformed", "0\n" + server19 + "PRIVATE", "cannot verify"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				if cmd.Args[5] == "wait" {
					return tc.out, nil
				}
				return "", nil
			}}
			target := cluster.Target{Commands: commands, Context: "kind-test", Namespace: "bothy-test"}
			server, disk, err := versions(&target, newImage, true)
			if tc.want == "" {
				if err != nil || server != "19" || disk != "16" {
					t.Fatal(server, disk, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal(err)
			}
		})
	}
}
