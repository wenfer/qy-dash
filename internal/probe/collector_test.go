package probe

import (
	"testing"

	"qy-dash/internal/model"
)

func TestParseProbeOutputIncludesGPU(t *testing.T) {
	c := NewCollector()
	stats := &model.ProbeStats{ServerID: "ssh-gpu"}

	sample := `===UPTIME===
1200.5 0
===LOAD===
0.5 0.4 0.3
===OS===
PRETTY_NAME="Ubuntu 24.04 LTS"
===GPU===
0, NVIDIA L4, 75, 23034, 11517, 63, 52.3
`
	c.parseProbeOutput(sample, stats)

	if len(stats.GPUs) != 1 {
		t.Fatalf("expected 1 GPU parsed from probe output, got %+v", stats.GPUs)
	}
	if stats.GPUs[0].Name != "NVIDIA L4" || stats.GPUs[0].Usage != 75 || stats.GPUs[0].Temperature != 63 {
		t.Fatalf("unexpected GPU metrics: %+v", stats.GPUs[0])
	}
}
