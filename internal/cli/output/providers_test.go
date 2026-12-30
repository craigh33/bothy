package output

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

func TestProviders(t *testing.T) {
	var out bytes.Buffer
	if err := Providers(&out, false); err != nil {
		t.Fatal(err)
	}
	table := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"RUNTIME CLUSTER DEFAULT CONTEXT BUILDS PROVIDER",
		"kind managed automatic built-in",
		"apple managed automatic built-in",
		"docker-desktop existing docker-desktop local",
		"orbstack existing orbstack local",
		"minikube existing minikube minikube",
		"kubeconfig existing --context NAME --registry required",
		"bothy addons --provider",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("missing %q in %s", want, table)
		}
	}
}

func TestProvidersJSON(t *testing.T) {
	var out bytes.Buffer
	if err := Providers(&out, true); err != nil {
		t.Fatal(err)
	}
	var got []cluster.Provider
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, cluster.Providers()) {
		t.Fatalf("providers --json: %+v", got)
	}
}
