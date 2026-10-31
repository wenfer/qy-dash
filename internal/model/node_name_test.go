package model

import "testing"

func TestFormatNodeName(t *testing.T) {
	tests := []struct {
		name        string
		countryCode string
		serverName  string
		want        string
	}{
		{
			name:        "standard US dedirock",
			countryCode: "US",
			serverName:  "dedirock",
			want:        "US-dedirock",
		},
		{
			name:        "lowercase country code",
			countryCode: "us",
			serverName:  "dedirock",
			want:        "US-dedirock",
		},
		{
			name:        "server name already has uppercase prefix",
			countryCode: "US",
			serverName:  "US-dedirock",
			want:        "US-dedirock",
		},
		{
			name:        "server name already has lowercase prefix",
			countryCode: "US",
			serverName:  "us-dedirock",
			want:        "US-dedirock",
		},
		{
			name:        "server name has underscore separator",
			countryCode: "US",
			serverName:  "US_dedirock",
			want:        "US-dedirock",
		},
		{
			name:        "server name has space separator",
			countryCode: "US",
			serverName:  "US dedirock",
			want:        "US-dedirock",
		},
		{
			name:        "server name is country plus digits",
			countryCode: "US",
			serverName:  "US01",
			want:        "US-01",
		},
		{
			name:        "server name starts with country letters but is a word",
			countryCode: "US",
			serverName:  "user-vps",
			want:        "US-user-vps",
		},
		{
			name:        "server name is exactly country code",
			countryCode: "US",
			serverName:  "US",
			want:        "US",
		},
		{
			name:        "empty country code preserves server name",
			countryCode: "",
			serverName:  "dedirock",
			want:        "dedirock",
		},
		{
			name:        "empty server name returns country code",
			countryCode: "US",
			serverName:  "",
			want:        "US",
		},
		{
			name:        "both empty",
			countryCode: "",
			serverName:  "",
			want:        "",
		},
		{
			name:        "whitespace country code",
			countryCode: "  ",
			serverName:  "my-server",
			want:        "my-server",
		},
		{
			name:        "HK HongKong",
			countryCode: "HK",
			serverName:  "BGP-01",
			want:        "HK-BGP-01",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatNodeName(tt.countryCode, tt.serverName)
			if got != tt.want {
				t.Errorf("FormatNodeName(%q, %q) = %q, want %q", tt.countryCode, tt.serverName, got, tt.want)
			}
		})
	}
}

func TestUpdateShareLinkNodeName(t *testing.T) {
	tests := []struct {
		name        string
		link        string
		newNodeName string
		want        string
	}{
		{
			name:        "existing vless link with fragment",
			link:        "vless://uuid@host:443?security=reality#dedirock",
			newNodeName: "US-dedirock",
			want:        "vless://uuid@host:443?security=reality#US-dedirock",
		},
		{
			name:        "vless link without fragment",
			link:        "vless://uuid@host:443?security=reality",
			newNodeName: "US-dedirock",
			want:        "vless://uuid@host:443?security=reality#US-dedirock",
		},
		{
			name:        "empty link",
			link:        "",
			newNodeName: "US-dedirock",
			want:        "",
		},
		{
			name:        "empty new name",
			link:        "vless://uuid@host:443?security=reality#old",
			newNodeName: "",
			want:        "vless://uuid@host:443?security=reality#old",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := UpdateShareLinkNodeName(tt.link, tt.newNodeName)
			if got != tt.want {
				t.Errorf("UpdateShareLinkNodeName(%q, %q) = %q, want %q", tt.link, tt.newNodeName, got, tt.want)
			}
		})
	}
}

func TestServerFormattedNodeName(t *testing.T) {
	s := &Server{
		Name:        "dedirock",
		CountryCode: "US",
	}
	if got := s.FormattedNodeName(); got != "US-dedirock" {
		t.Fatalf("FormattedNodeName() = %q, want %q", got, "US-dedirock")
	}

	var nilServer *Server
	if got := nilServer.FormattedNodeName(); got != "" {
		t.Fatalf("nilServer.FormattedNodeName() = %q, want empty", got)
	}
}

func TestProtocolSuffixAndFormatNodeNameWithProtocol(t *testing.T) {
	if got := ProtocolSuffix(ProtocolVLESSReality); got != "[VLESS-REALITY]" {
		t.Errorf("ProtocolSuffix(ProtocolVLESSReality) = %q, want [VLESS-REALITY]", got)
	}
	if got := ProtocolSuffix(ProtocolHysteria2); got != "[HYSTERIA2]" {
		t.Errorf("ProtocolSuffix(ProtocolHysteria2) = %q, want [HYSTERIA2]", got)
	}
	if got := FormatNodeNameWithProtocol("US", "dedirock", ProtocolVLESSReality); got != "US-dedirock [VLESS-REALITY]" {
		t.Errorf("FormatNodeNameWithProtocol(US, dedirock, vless_reality) = %q, want US-dedirock [VLESS-REALITY]", got)
	}
	if got := FormatNodeNameWithProtocol("US", "dedirock", ProtocolHysteria2); got != "US-dedirock [HYSTERIA2]" {
		t.Errorf("FormatNodeNameWithProtocol(US, dedirock, hysteria2) = %q, want US-dedirock [HYSTERIA2]", got)
	}
	// Avoid duplicate suffix
	if got := FormatNodeNameWithProtocol("US", "dedirock [VLESS-REALITY]", ProtocolVLESSReality); got != "US-dedirock [VLESS-REALITY]" {
		t.Errorf("FormatNodeNameWithProtocol duplicate suffix check = %q, want US-dedirock [VLESS-REALITY]", got)
	}
}

func TestFormatNodeNameForNode(t *testing.T) {
	// 1. 单节点 Xray（无后缀链接，multiNode=false）保持无协议后缀
	singleXrayLink := "vless://uuid@1.2.3.4:443?security=reality#US-dedirock"
	if got := FormatNodeNameForNode("US", "dedirock", ProtocolVLESSReality, singleXrayLink, false); got != "US-dedirock" {
		t.Errorf("FormatNodeNameForNode single Xray = %q, want US-dedirock", got)
	}

	// 2. 双协议 Sing-box（保留已有后缀）
	realityLink := "vless://uuid@1.2.3.4:443?security=reality#US-dedirock+%5BVLESS-REALITY%5D"
	if got := FormatNodeNameForNode("US", "dedirock", ProtocolVLESSReality, realityLink, true); got != "US-dedirock [VLESS-REALITY]" {
		t.Errorf("FormatNodeNameForNode Sing-box Reality = %q, want US-dedirock [VLESS-REALITY]", got)
	}
	hyLink := "hysteria2://pw@1.2.3.4:8443#US-dedirock+%5BHYSTERIA2%5D"
	if got := FormatNodeNameForNode("US", "dedirock", ProtocolHysteria2, hyLink, true); got != "US-dedirock [HYSTERIA2]" {
		t.Errorf("FormatNodeNameForNode Sing-box Hy2 = %q, want US-dedirock [HYSTERIA2]", got)
	}

	// 3. 双协议 Sing-box（历史原因链接后缀丢失，multiNode=true 时自动补齐）
	strippedRealityLink := "vless://uuid@1.2.3.4:443?security=reality#US-dedirock"
	if got := FormatNodeNameForNode("US", "dedirock", ProtocolVLESSReality, strippedRealityLink, true); got != "US-dedirock [VLESS-REALITY]" {
		t.Errorf("FormatNodeNameForNode multiNode missing suffix = %q, want US-dedirock [VLESS-REALITY]", got)
	}
	strippedHyLink := "hysteria2://pw@1.2.3.4:8443#US-dedirock"
	if got := FormatNodeNameForNode("US", "dedirock", ProtocolHysteria2, strippedHyLink, true); got != "US-dedirock [HYSTERIA2]" {
		t.Errorf("FormatNodeNameForNode multiNode Hy2 missing suffix = %q, want US-dedirock [HYSTERIA2]", got)
	}

	// 4. 单独 Hysteria2 节点（multiNode=false）也自动附带 [HYSTERIA2]
	if got := FormatNodeNameForNode("US", "dedirock", ProtocolHysteria2, strippedHyLink, false); got != "US-dedirock [HYSTERIA2]" {
		t.Errorf("FormatNodeNameForNode standalone Hy2 = %q, want US-dedirock [HYSTERIA2]", got)
	}
}
