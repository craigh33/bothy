package cli

import (
	"strings"
	"testing"
)

func TestServiceSelectionFlags(t *testing.T) {
	for _, line := range []string{"disable", "enable", "services api", "services --reset --json", "services --reset --profile one", "up --watch-config", "enable --watch-config api", "render --watch-config"} {
		action, flags, _ := strings.Cut(line, " ")
		if err := new(invocation).parse(action, strings.Fields(flags)); err == nil {
			t.Errorf("accepted %s", line)
		}
	}
	var dev invocation
	if err := dev.parse(
		"dev",
		[]string{"api", "--watch-config", "--profile", "full"},
	); err != nil || !dev.watchConfig ||
		dev.opt.Profile != "full" {
		t.Fatalf("watch: %+v %v", dev, err)
	}
}
