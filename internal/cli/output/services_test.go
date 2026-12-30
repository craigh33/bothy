package output

import (
	"bytes"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestServices(t *testing.T) {
	rows := []workspace.ServiceSelection{
		{Name: "api", Owner: "bothy", Enabled: true, Override: "default", Source: "local", Default: true, Pinned: true},
		{Name: "web", Owner: "bothy", Enabled: false, Override: "disabled", Source: "none"},
	}
	var out bytes.Buffer
	if err := Services(&out, true, rows); err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"api","owner":"bothy","enabled":true,"override":"default","source":"local"},` +
		`{"name":"web","owner":"bothy","enabled":false,"override":"disabled","source":"none"}]`
	if got := strings.TrimSpace(out.String()); got != want {
		t.Fatalf("services: %s, want %s", got, want)
	}
	out.Reset()
	if err := Services(&out, false, rows); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(
		strings.Fields(out.String()),
		" ",
	); got != "SERVICE OWNER ENABLED OVERRIDE SOURCE api bothy true default local web bothy false disabled none" {
		t.Fatal(got)
	}
}
