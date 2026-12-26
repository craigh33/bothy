package stack

import (
	"encoding/base64"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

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
