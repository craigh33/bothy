package detail

import (
	"fmt"
	"math"
	"strings"

	"github.com/craigh33/bothy/internal/workspace/status"
)

const bytesPerMiB = 1 << 20

func Metrics(r status.Service, history []status.Usage, width int) []string {
	const legendWidth = 25

	u := r.Usage
	if u == nil {
		return []string{"Waiting for a sample from every current pod."}
	}
	samples := max(0, width-legendWidth)
	h := history[max(0, len(history)-samples):]
	return []string{
		fmt.Sprintf("%.1f mCPU    %.1f MiB working set    %d pods", u.CPU, float64(u.Memory)/bytesPerMiB, len(r.Pods)),
		sparkline("CPU", h),
		sparkline("RAM", h),
	}
}

func sparkline(key string, history []status.Usage) string {
	var vals []float64
	peak := 0.0
	for _, point := range history {
		value := point.CPU
		if key == "RAM" {
			value = float64(point.Memory) / bytesPerMiB
		}
		vals = append(vals, value)
		peak = max(peak, value)
	}
	var bar strings.Builder
	levels := []rune("▁▂▃▄▅▆▇█")
	for _, v := range vals {
		level := 0
		if peak > 0 {
			level = int(math.Round(float64(len(levels)-1) * v / peak))
		}
		bar.WriteRune(levels[level])
	}
	return fmt.Sprintf("%s  %s   peak %.1f", key, bar.String(), peak)
}
