package stack

import (
	"encoding/base64"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

func TestEnsureNamespace(t *testing.T) {
	var s Stack
	s.Namespace, s.Owner, s.CheckoutID = "bothy-shop", "shop", "current"
	var saved string
	s.Commands = &mocks.MockRunner{
		OutputFunc: func(*exec.Cmd) (string, error) { return saved, nil },
		RunFunc: func(cmd *exec.Cmd) error {
			if cmd.Stdin == nil {
				return nil
			}
			var ns struct {
				Metadata struct {
					Name   string            `json:"name"`
					Labels map[string]string `json:"labels"`
				} `json:"metadata"`
			}
			if err := json.NewDecoder(cmd.Stdin).Decode(&ns); err != nil {
				t.Fatal(err)
			}
			saved = ns.Metadata.Name + " " + ns.Metadata.Labels["bothy.dev/checkout"]
			return nil
		},
	}
	if err := s.ensureNamespace(); err != nil || saved != "bothy-shop current" {
		t.Fatalf("namespace identity %q: %v", saved, err)
	}
	s.CheckoutID = "replacement"
	if err := s.ensureNamespace(); err == nil || !strings.Contains(err.Error(), "retained data") {
		t.Fatalf("reused namespace from another checkout: %v", err)
	}
}

func TestEnsureAzuriteSecret(t *testing.T) {
	var account string
	commands := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			if !strings.Contains(strings.Join(cmd.Args, " "), "get secret bothy-azurite --ignore-not-found") {
				t.Fatalf("unexpected secret lookup %v", cmd.Args)
			}
			if account != "" {
				return "secret/bothy-azurite", nil
			}
			return "", nil
		},
		RunFunc: func(cmd *exec.Cmd) error {
			if !strings.HasSuffix(strings.Join(cmd.Args, " "), "create -f -") {
				t.Fatal("expected credentials on stdin")
			}
			var secret struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
				Fields map[string]string `json:"stringData"`
			}
			if err := json.NewDecoder(cmd.Stdin).Decode(&secret); err != nil {
				t.Fatal(err)
			}
			if secret.Metadata.Name != "bothy-azurite" {
				t.Fatal("wrong secret name")
			}
			account = secret.Fields["AZURITE_ACCOUNTS"]
			key, found := strings.CutPrefix(account, "bothylocal:")
			if raw, err := base64.StdEncoding.DecodeString(key); !found || err != nil || len(raw) == 0 {
				t.Fatal("invalid Azurite account")
			}
			want := "DefaultEndpointsProtocol=http;AccountName=bothylocal;AccountKey=" + key +
				";BlobEndpoint=http://azurite:10000/bothylocal;QueueEndpoint=http://azurite:10001/bothylocal" +
				";TableEndpoint=http://azurite:10002/bothylocal"
			if secret.Fields["AZURE_STORAGE_CONNECTION_STRING"] != want {
				t.Fatal("client connection string does not match the server account and endpoints")
			}
			return nil
		},
	}
	var stack Stack
	stack.Commands = commands
	for range 2 {
		if err := stack.ensureServiceSecrets("azurite"); err != nil {
			t.Fatal(err)
		}
	}
	if len(commands.RunCalls()) != 1 {
		t.Fatal("expected a single account creation across launches")
	}
}
