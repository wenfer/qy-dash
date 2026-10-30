package server

import (
	"strings"
	"testing"

	"qy-xray/internal/model"
)

func TestDeploymentConnectionDomain(t *testing.T) {
	existing := &model.XrayNode{Domain: "old.example.com", CFRecordIDV4: "old-record"}
	empty, custom, invalid := "", " New.Example.NET. ", "https://new.example.net:443/path"
	for _, tc := range []struct {
		name      string
		requested *string
		want      string
		invalid   bool
	}{
		{"legacy omission preserves domain", nil, "old.example.com", false},
		{"explicit blank switches to IP", &empty, "", false},
		{"manual domain replaces existing domain", &custom, "new.example.net", false},
		{"URL is not a connection domain", &invalid, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveDeploymentDomain(tc.requested, existing)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("got domain %q, error %v; want %q, invalid %v", got, err, tc.want, tc.invalid)
			}
		})
	}
	for _, domain := range []string{".", "localhost", "203.0.113.10", "node.example.com:443", "node..example.com", "-node.example.com", strings.Repeat("a", 64) + ".example.com"} {
		if _, err := resolveDeploymentDomain(&domain); err == nil {
			t.Errorf("accepted invalid domain %q", domain)
		}
	}
}

func TestDeletingManualDNSDoesNotRequireCloudflare(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	manual := &model.XrayNode{Domain: "manual.example.net"}
	if _, err := srv.deleteNodeDNSRecords(manual); err != nil {
		t.Fatalf("manual DNS cleanup must not access Cloudflare: %v", err)
	}
}
