package model

import "testing"

func TestServer_ResolvedIPs(t *testing.T) {
	tests := []struct {
		name     string
		server   *Server
		wantIPv4 string
		wantIPv6 string
	}{
		{
			name: "IPv4 in Host, no detected",
			server: &Server{
				Host: "192.0.2.1",
			},
			wantIPv4: "192.0.2.1",
			wantIPv6: "",
		},
		{
			name: "IPv6 in Host, no detected",
			server: &Server{
				Host: "2a03:4000:38:925:2815:bdff:fe89:1ebe",
			},
			wantIPv4: "",
			wantIPv6: "2a03:4000:38:925:2815:bdff:fe89:1ebe",
		},
		{
			name: "Dual Stack with Detected IPs",
			server: &Server{
				Host:         "198.51.100.2",
				DetectedIPv4: "198.51.100.2",
				DetectedIPv6: "2001:db8::1",
			},
			wantIPv4: "198.51.100.2",
			wantIPv6: "2001:db8::1",
		},
		{
			name: "Domain in Host with Detected IPs",
			server: &Server{
				Host:         "vps.example.com",
				DetectedIPv4: "203.0.113.1",
				DetectedIPv6: "2001:db8::2",
			},
			wantIPv4: "203.0.113.1",
			wantIPv6: "2001:db8::2",
		},
		{
			name: "IPv6 only with empty IPv4 and IPv6 Host",
			server: &Server{
				Host:         "2a03:4000:38:925:2815:bdff:fe89:1ebe",
				DetectedIPv4: "",
				DetectedIPv6: "2a03:4000:38:925:2815:bdff:fe89:1ebe",
			},
			wantIPv4: "",
			wantIPv6: "2a03:4000:38:925:2815:bdff:fe89:1ebe",
		},
		{
			name: "Explicit IPv6 Only overrides detected dummy IPv4",
			server: &Server{
				Host:         "2001:db8::1",
				NetworkType:  NetworkTypeIPv6Only,
				DetectedIPv4: "198.51.100.99", // Unusable / dummy IPv4
				DetectedIPv6: "2001:db8::1",
			},
			wantIPv4: "",
			wantIPv6: "2001:db8::1",
		},
		{
			name: "Explicit IPv4 Only overrides detected IPv6",
			server: &Server{
				Host:         "198.51.100.1",
				NetworkType:  NetworkTypeIPv4Only,
				DetectedIPv4: "198.51.100.1",
				DetectedIPv6: "2001:db8::99",
			},
			wantIPv4: "198.51.100.1",
			wantIPv6: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.server.ResolvedIPv4(); got != tt.wantIPv4 {
				t.Errorf("ResolvedIPv4() = %v, want %v", got, tt.wantIPv4)
			}
			if got := tt.server.ResolvedIPv6(); got != tt.wantIPv6 {
				t.Errorf("ResolvedIPv6() = %v, want %v", got, tt.wantIPv6)
			}
		})
	}
}
