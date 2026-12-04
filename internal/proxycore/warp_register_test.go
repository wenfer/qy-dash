package proxycore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRegisterFreeWARPAndDecodeReserved(t *testing.T) {
	clientID := base64.StdEncoding.EncodeToString([]byte{12, 34, 56})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("expected POST, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"config": map[string]any{
				"client_id": clientID,
				"interface": map[string]any{
					"addresses": map[string]string{
						"v4": "172.16.0.2",
						"v6": "2606:4700:110:8::2",
					},
				},
				"peers": []map[string]any{
					{
						"public_key": "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=",
						"endpoint": map[string]string{
							"host": "engage.cloudflareclient.com:2408",
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	cfg, err := registerFreeWARPAtURL(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("registerFreeWARPAtURL failed: %v", err)
	}
	if cfg.WGPrivateKey == "" || !cfg.HasWGPrivateKey {
		t.Fatalf("expected generated WGPrivateKey")
	}
	if cfg.WGAddressV4 != "172.16.0.2/32" || cfg.WGAddressV6 != "2606:4700:110:8::2/128" {
		t.Fatalf("unexpected addresses: v4=%s v6=%s", cfg.WGAddressV4, cfg.WGAddressV6)
	}
	if len(cfg.WGReserved) != 3 || cfg.WGReserved[0] != 12 || cfg.WGReserved[1] != 34 || cfg.WGReserved[2] != 56 {
		t.Fatalf("unexpected WGReserved: %v", cfg.WGReserved)
	}
}
