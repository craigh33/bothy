package workspace

import (
	"maps"
	"net/http"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestConnectionChecks(t *testing.T) {
	w, c := launchWorkspace(t)
	c.Projects["web"].HTTPPort = 80
	c.Projects["web"].Connect = []string{"billing", "other"}
	c.Connections = map[string]config.Connection{
		"billing": {CheckPath: "/health/payments"},
		"other":   {Secret: "orders"},
	}
	w.State.ConnectionChecks = connectionChecks(c)
	if !maps.Equal(w.State.ConnectionChecks, map[string]string{"web/billing": "/health/payments"}) {
		t.Fatal(w.State.ConnectionChecks)
	}
	if w.ConnectionStatus(t.Context(), "web", "billing") != "unverified" {
		t.Fatal("inactive workspace")
	}
	if w.ConnectionStatus(t.Context(), "web", "other") != "unverified" {
		t.Fatal("unchecked connection")
	}
}

func TestConnectionStatus(t *testing.T) {
	for _, tc := range []struct {
		code         int
		header, want string
	}{
		{204, "", "ready"}, {200, "", "unverified"}, {401, "", "denied"}, {403, "", "denied"}, {502, "dns", "dns"},
		{502, "private", "unreachable"}, {307, "", "unverified"}, {404, "", "unverified"},
	} {
		resp := &http.Response{StatusCode: tc.code, Header: http.Header{"Bothy-Connection": []string{tc.header}}}
		if got := connectionStatus(resp); got != tc.want {
			t.Errorf("%d=%s want %s", tc.code, got, tc.want)
		}
	}
}
