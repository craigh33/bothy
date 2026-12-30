package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestStatus(t *testing.T) {
	rows := []status.Service{
		{Name: "api", Usage: &status.Usage{CPU: 2.5, Memory: 1 << 20}},
		{Name: "worker"},
	}
	var out bytes.Buffer
	if err := Status(&out, false, true, rows); err != nil {
		t.Fatal(err)
	}
	report := strings.Join(strings.Fields(out.String()), " ")
	if !strings.Contains(report, "CPU (m) RAM (MiB)") || !strings.Contains(report, "2.5 1.0 worker") ||
		!strings.HasSuffix(report, "- -") {
		t.Fatal(report)
	}
	out.Reset()
	if err := Status(&out, true, true, rows); err != nil {
		t.Fatal(err)
	}
	var got []status.Service
	if err := json.Unmarshal(
		out.Bytes(),
		&got,
	); err != nil || len(got) != 2 || got[0].Name != "api" ||
		got[1].Name != "worker" {
		t.Fatalf("status: %s, %v", out.String(), err)
	}
}
