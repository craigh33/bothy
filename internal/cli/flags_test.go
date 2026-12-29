package cli

import (
	"strings"
	"testing"
)

func TestLinkedFlags(t *testing.T) {
	for _, line := range []string{
		"check", "check api", "check api payments --agent", "check api /billing",
		"attach", "detach", "status payments --pods", "events payments other", "logs --tail=-2 payments",
		"attach payments --agent", "status payments --agent", "status payments --context other",
		"events payments --kubeconfig file",
	} {
		action, flags, _ := strings.Cut(line, " ")
		if err := new(invocation).parse(action, strings.Fields(flags)); err == nil {
			t.Errorf("accepted %s", line)
		}
	}
}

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
