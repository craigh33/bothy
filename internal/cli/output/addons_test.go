package output

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestAddons(t *testing.T) {
	for provider, want := range map[string][]string{"aws": {"ministack"}, "azure": {"azurite"}, "gcp": {"gcs", "pubsub"}} {
		var output bytes.Buffer
		if err := Addons(&output, true, provider); err != nil {
			t.Fatal(err)
		}
		var services map[string]config.Service
		if err := json.Unmarshal(output.Bytes(), &services); err != nil {
			t.Fatal(err)
		}
		if got := slices.Sorted(maps.Keys(services)); !slices.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", provider, got, want)
		}
		output.Reset()
		if err := Addons(&output, false, provider); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), provider) || strings.Contains(output.String(), "AccountKey=") {
			t.Fatal("incorrect provider listing")
		}
	}
	var output bytes.Buffer
	if err := Addons(&output, true, "unknown"); err == nil || output.Len() != 0 {
		t.Fatal("accepted unknown provider")
	}
}
