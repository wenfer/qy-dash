package model

import "testing"

func TestParseConnectivityPorts(t *testing.T) {
	targets, err := ParseConnectivityPorts("22, TCP:443, udp:443, udp:10000-10001, tcp:443")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 5 {
		t.Fatalf("must dedupe by transport and port: %+v", targets)
	}
	for _, invalid := range []string{"", "udp:0", "tcp:65536", "sctp:80", "udp:2-1", "tcp:1-129", "22,"} {
		if _, err := ParseConnectivityPorts(invalid); err == nil {
			t.Errorf("accepted invalid target %q", invalid)
		}
	}
}
