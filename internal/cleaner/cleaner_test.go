package cleaner

import (
	"context"
	"strings"
	"testing"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		input uint64
		want  string
	}{
		{0, "0 B"},
		{500, "500 B"},
		{1024, "1.0 KB"},
		{1024 * 1024 * 250, "250.0 MB"},
		{1024 * 1024 * 1024 * 3, "3.0 GB"},
	}

	for _, tt := range tests {
		got := FormatBytes(tt.input)
		if got != tt.want {
			t.Errorf("FormatBytes(%d) = %s, want %s", tt.input, got, tt.want)
		}
	}
}

func TestParseCleanupResult(t *testing.T) {
	mockOutput := `
[apt-get clean output...]
Deleting old logs...
Vacuuming journal...
__CLEAN_RESULT__:2147483648:4294967296:1610612736:4294967296
`
	res, err := ParseCleanupResult(mockOutput)
	if err != nil {
		t.Fatalf("ParseCleanupResult failed: %v", err)
	}

	if res.BeforeUsedBytes != 2147483648 {
		t.Errorf("expected BeforeUsedBytes 2147483648, got %d", res.BeforeUsedBytes)
	}
	if res.AfterUsedBytes != 1610612736 {
		t.Errorf("expected AfterUsedBytes 1610612736, got %d", res.AfterUsedBytes)
	}
	expectedFreed := uint64(2147483648 - 1610612736)
	if res.FreedBytes != expectedFreed {
		t.Errorf("expected FreedBytes %d, got %d", expectedFreed, res.FreedBytes)
	}
	if res.FreedHuman != "512.0 MB" {
		t.Errorf("expected FreedHuman 512.0 MB, got %s", res.FreedHuman)
	}
	if res.DiskPercent < 37.4 || res.DiskPercent > 37.6 {
		t.Errorf("expected DiskPercent ~37.5, got %f", res.DiskPercent)
	}
}

func TestExecCleanup(t *testing.T) {
	runner := func(script string) (string, error) {
		return "cleaning...\n__CLEAN_RESULT__:1000000:2000000:600000:2000000\n", nil
	}

	res, err := ExecCleanup(context.Background(), runner)
	if err != nil {
		t.Fatalf("ExecCleanup failed: %v", err)
	}

	if res.FreedBytes != 400000 {
		t.Fatalf("expected FreedBytes 400000, got %d", res.FreedBytes)
	}
}

// TestDiskCleanupScriptCoversVarLog guards the /var/log coverage of the cleanup script:
// it must generically truncate any oversized log (not a fixed whitelist), skip the
// systemd journal binary store (managed by journalctl vacuum), and handle Docker json logs.
func TestDiskCleanupScriptCoversVarLog(t *testing.T) {
	script := DiskCleanupScript
	cases := []struct {
		name string
		frag string
		want bool
	}{
		{"generic var/log scan (top-level and one level deep)", "for f in /var/log/* /var/log/*/*; do", true},
		{"journal binary store excluded", "/var/log/journal/*) continue", true},
		{"docker container json log truncation", "/var/lib/docker/containers/*/*-json.log", true},
		{"dangling docker images pruned", "docker image prune -f", true},
		{"journal vacuum retained", "journalctl --vacuum-size", true},
		{"rotated archive deletion retained", "find /var/log -type f", true},
	}
	for _, c := range cases {
		if got := strings.Contains(script, c.frag); got != c.want {
			t.Errorf("script %s: contains(%q) = %v, want %v", c.name, c.frag, got, c.want)
		}
	}
}
