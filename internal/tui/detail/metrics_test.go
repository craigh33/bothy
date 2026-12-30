package detail

import (
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestMetrics(t *testing.T) {
	row := status.Service{}
	if got := Metrics(row, nil, 0); len(got) != 1 || !strings.Contains(got[0], "Waiting") {
		t.Fatal(got)
	}
	history := []status.Usage{{CPU: 9}, {CPU: 2, Memory: 1 << 20}}
	row.Usage = &history[1]
	for _, tc := range []struct {
		width    int
		cpu, ram string
	}{
		{12, "CPU     peak 0.0", "RAM     peak 0.0"},
		{26, "CPU  █   peak 2.0", "RAM  █   peak 1.0"},
		{80, "CPU  █▃   peak 9.0", "RAM  ▁█   peak 1.0"},
	} {
		if got := Metrics(row, history, tc.width); len(got) != 3 || got[1] != tc.cpu || got[2] != tc.ram {
			t.Errorf("width %d: %v", tc.width, got)
		}
	}
}
