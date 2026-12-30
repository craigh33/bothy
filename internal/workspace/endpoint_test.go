package workspace

import (
	"maps"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestHTTPPorts(t *testing.T) {
	w, c := launchWorkspace(t)
	c.Projects["web"].HTTPPort = 80
	w.Plan.Addons = []string{config.LGTM, config.Postgres, config.Unleash}
	w.Plan.Presets = []string{"mailpit", "rabbitmq"}
	w.ports = map[string]Binding{
		"lgtm:3000": {}, "lgtm:4317": {}, "mailpit:8025": {}, "mailpit:1025": {}, "postgres:5432": {},
		"rabbitmq:5672": {}, "rabbitmq:15672": {}, "unleash:4242": {},
	}
	want := map[string]int{"web": 80, "lgtm": 3000, "mailpit": 8025, "rabbitmq": 15672, "unleash": 4242}
	if got := w.httpPorts(c); !maps.Equal(got, want) {
		t.Fatal(got)
	}
	w.Plan.Presets = nil
	w.Plan.Addons = nil
	w.Plan.Extensions = []string{"mailpit", "rabbitmq"}
	c.Projects["web"].HTTPPort = 0
	if got := w.httpPorts(c); len(got) > 0 {
		t.Fatal(got)
	}
}
