package macos

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

func TestCheckSigning(t *testing.T) {
	const fingerprint = "ABCDEF1234567890ABCDEF1234567890ABCDEF12"
	const label = "Developer ID Application: Example (TEAM)"
	const id = `  1) ` + fingerprint + ` "` + label + `"`
	const second = `  2) 0000000000000000000000000000000000000000 "Developer ID Application: Another (TEAM)"`
	both := id + "\n" + second + "\n     2 valid identities found"
	unavailable := errors.New("unknown keychain profile")
	for _, tc := range []struct {
		name, identities, requested string
		profileErr                  error
		want                        string
	}{
		{"automatic", id, "", nil, fingerprint},
		{"by name", both, label, nil, fingerprint},
		{"by fingerprint", both, strings.ToLower(fingerprint), nil, fingerprint},
		{"ambiguous", both, "", nil, ""},
		{"installer", strings.Replace(id, "Application", "Installer", 1), "", nil, ""},
		{"ad hoc", id, "-", nil, ""},
		{"missing", "", "", nil, ""},
		{"bad profile", id, "", unavailable, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				switch strings.Join(cmd.Args, " ") {
				case "/usr/bin/security find-identity -v -p codesigning":
					return tc.identities, nil
				case "/usr/bin/xcrun notarytool history --keychain-profile bothy":
					return "", tc.profileErr
				default:
					t.Fatalf("unexpected signing check: %q", cmd.Args)
					return "", nil
				}
			}}
			s, err := CheckSigning(t.Context(), runner, "bothy", tc.requested)
			if tc.want != "" {
				if err != nil || s == nil || s.identity != tc.want {
					t.Fatalf("signer %v, err %v", s, err)
				}
			} else if s != nil || err == nil || tc.profileErr != nil && !errors.Is(err, tc.profileErr) {
				t.Fatalf("expected identity or profile error, got %v", err)
			}
			if tc.want == "" && tc.profileErr == nil && len(runner.OutputCalls()) != 1 {
				t.Fatal("contacted Apple without a unique identity")
			}
		})
	}
}

func TestBuildSource(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ name, commit, status string }{
		{"wrong tag", "different", ""}, {"changed file", "head", " M main.go"}, {"new file", "head", "?? example.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				switch strings.Join(cmd.Args, " ") {
				case "git rev-parse HEAD":
					return "head", nil
				case "git rev-parse --verify refs/tags/v1.2.3^{commit}":
					return tc.commit, nil
				case "git status --porcelain --untracked-files=all":
					return tc.status, nil
				default:
					t.Fatalf("unexpected check %v", cmd.Args)
					return "", nil
				}
			}}
			s := Signer{tools: runner}
			if err := s.Notarize(t.Context(), "v1.2.3"); err == nil {
				t.Fatal("signed an unreviewed build")
			}
		})
	}
}

func TestSignRejection(t *testing.T) {
	for _, tc := range []struct{ name, response string }{
		{"rejected", `{"id":"submission","status":"Invalid"}`},
		{"pending", `{"id":"submission","status":"In Progress"}`},
		{"missing ID", `{"status":"Accepted"}`},
		{"bad JSON", "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &mocks.MockRunner{
				OutputFunc: func(*exec.Cmd) (string, error) { return tc.response, nil },
				RunFunc: func(cmd *exec.Cmd) error {
					if slices.Contains(cmd.Args, "staple") {
						t.Fatal("stapled without acceptance")
					}
					return nil
				},
			}
			s := Signer{tools: runner, profile: "test", identity: "signer"}
			if err := s.sign(t.Context(), t.TempDir()); err == nil {
				t.Fatal("accepted invalid response")
			}
		})
	}
}

func TestNotarize(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("dist", 0700); err != nil {
		t.Fatal(err)
	}
	var steps []string
	runner := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			switch cmd.Args[1] {
			case "status":
				return "", nil
			case "rev-parse":
				return "head", nil
			}
			args := cmd.Args
			args[3] = filepath.Base(args[3])
			steps = append(steps, strings.Join(args, " "))
			return `{"id":"submission","status":"Accepted"}`, nil
		},
		RunFunc: func(cmd *exec.Cmd) error {
			args := cmd.Args
			if args[0] == "make" && !slices.Contains(cmd.Env, "VERSION=v1.2.3") {
				t.Fatal("wrong version")
			}
			if args[0] == ditto {
				path := args[len(args)-1]
				args[len(args)-1] = filepath.Base(path)
				if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
					return err
				}
			}
			steps = append(steps, strings.Join(args, " "))
			return nil
		},
	}
	s := Signer{tools: runner, profile: "test", identity: "signer"}
	if err := s.Notarize(t.Context(), "v1.2.3"); err != nil {
		t.Fatal(err)
	}
	const sign = "/usr/bin/codesign --force --options runtime --timestamp --sign signer "
	const zip = "/usr/bin/ditto -c -k --keepParent dist/Bothy.app "
	want := []string{
		"make desktop-package",
		"dist/Bothy.app/Contents/MacOS/bothy-desktop --check-bundle",
		sign + "--identifier com.github.craigh33.bothy.cli dist/Bothy.app/Contents/Helpers/bothy",
		sign + "dist/Bothy.app",
		"/usr/bin/codesign --verify --deep --strict dist/Bothy.app",
		zip + "submission.zip",
		"/usr/bin/xcrun notarytool submit submission.zip --keychain-profile test --wait --output-format json",
		"/usr/bin/xcrun stapler staple dist/Bothy.app",
		zip + "stapled.zip",
	}
	if !slices.Equal(steps, want) {
		t.Fatalf("got %v, want %v", steps, want)
	}
	out, err := os.ReadFile("dist/bothy-desktop_darwin_" + runtime.GOARCH + ".zip")
	if err != nil || string(out) != "stapled.zip" {
		t.Fatalf("wrong final archive: %s %v", out, err)
	}
	if err = s.Notarize(t.Context(), "v1.2.3"); err == nil || len(steps) != len(want) {
		t.Fatal("attempted to overwrite a release")
	}
}
