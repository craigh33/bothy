package cli

import (
	"testing"
)

func TestAddonsFlags(t *testing.T) {
	var cmd invocation
	if err := cmd.parse(actionAddons, []string{"--provider", "azure", "--json"}); err != nil {
		t.Fatal(err)
	}
	if cmd.provider != "azure" || !cmd.asJSON {
		t.Fatal("missing provider filter or JSON mode")
	}
	if err := cmd.parse(actionAddons, []string{"--provider"}); err == nil {
		t.Fatal("missing provider accepted")
	}
}
