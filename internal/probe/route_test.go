package probe

import (
	"strings"
	"testing"

	"qy-xray/internal/model"
)

func TestClassifyRoute(t *testing.T) {
	tests := []struct {
		name        string
		carrier     model.RouteCarrier
		hops        []model.RouteHop
		wantCode    string
		wantName    string
		wantPremium bool
	}{
		{
			name:    "Unicom 9929",
			carrier: model.RouteCarrierUnicom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "218.105.2.1"},
				{Hop: 3, IP: "210.22.97.1"},
			},
			wantCode:    "cu_9929",
			wantName:    "联通 9929 精品",
			wantPremium: true,
		},
		{
			name:    "Unicom 10099",
			carrier: model.RouteCarrierUnicom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "210.13.20.1"},
				{Hop: 3, IP: "210.22.97.1"},
			},
			wantCode:    "cu_10099",
			wantName:    "联通 10099 (CUG)",
			wantPremium: true,
		},
		{
			name:    "Unicom 4837",
			carrier: model.RouteCarrierUnicom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "219.158.4.1"},
				{Hop: 3, IP: "210.22.97.1"},
			},
			wantCode:    "cu_4837",
			wantName:    "联通 4837",
			wantPremium: false,
		},
		{
			name:    "Telecom CN2 GIA",
			carrier: model.RouteCarrierTelecom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "192.168.1.1"},
				{Hop: 2, IP: "59.43.18.1"},
				{Hop: 3, IP: "59.43.20.5"},
				{Hop: 4, IP: "202.96.209.133"},
			},
			wantCode:    "ct_cn2_gia",
			wantName:    "电信 CN2 GIA",
			wantPremium: true,
		},
		{
			name:    "Telecom CN2 GT",
			carrier: model.RouteCarrierTelecom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "192.168.1.1"},
				{Hop: 2, IP: "59.43.18.1"},
				{Hop: 3, IP: "202.97.33.2"},
				{Hop: 4, IP: "202.96.209.133"},
			},
			wantCode:    "ct_cn2_gt",
			wantName:    "电信 CN2 GT",
			wantPremium: false,
		},
		{
			name:    "Telecom 163",
			carrier: model.RouteCarrierTelecom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "192.168.1.1"},
				{Hop: 2, IP: "202.97.12.3"},
				{Hop: 3, IP: "202.96.209.133"},
			},
			wantCode:    "ct_163",
			wantName:    "电信 163 骨干",
			wantPremium: false,
		},
		{
			name:    "Mobile CMIN2",
			carrier: model.RouteCarrierMobile,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "223.120.19.2"},
				{Hop: 3, IP: "211.136.112.200"},
			},
			wantCode:    "cm_cmin2",
			wantName:    "移动 CMIN2 精品",
			wantPremium: true,
		},
		{
			name:    "Mobile CMI",
			carrier: model.RouteCarrierMobile,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "223.120.2.1"},
				{Hop: 3, IP: "211.136.112.200"},
			},
			wantCode:    "cm_cmi",
			wantName:    "移动 CMI 直连",
			wantPremium: false,
		},
		{
			name:    "Mobile CMNET",
			carrier: model.RouteCarrierMobile,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "221.176.10.1"},
				{Hop: 3, IP: "211.136.112.200"},
			},
			wantCode:    "cm_cmnet",
			wantName:    "移动 CMNET",
			wantPremium: false,
		},
		{
			name:    "International Transit / Bypass",
			carrier: model.RouteCarrierUnicom,
			hops: []model.RouteHop{
				{Hop: 1, IP: "10.0.0.1"},
				{Hop: 2, IP: "129.250.3.1"},
				{Hop: 3, IP: "154.54.1.2"},
			},
			wantCode:    "cu_other",
			wantName:    "国际普通绕路",
			wantPremium: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, name, isPrem := classifyRoute(tt.carrier, tt.hops)
			if code != tt.wantCode {
				t.Errorf("code = %v, want %v", code, tt.wantCode)
			}
			if name != tt.wantName {
				t.Errorf("name = %v, want %v", name, tt.wantName)
			}
			if isPrem != tt.wantPremium {
				t.Errorf("isPremium = %v, want %v", isPrem, tt.wantPremium)
			}
		})
	}
}

func TestLookupIPMeta(t *testing.T) {
	tests := []struct {
		ip      string
		wantASN string
	}{
		{"59.43.12.1", "AS4809"},
		{"202.97.10.1", "AS4134"},
		{"218.105.1.2", "AS9929"},
		{"219.158.3.4", "AS4837"},
		{"223.120.19.5", "AS58807"},
		{"223.120.1.2", "AS58453"},
		{"221.176.3.1", "AS9808"},
		{"129.250.1.1", "AS2914"},
		{"1.1.1.1", ""},
	}

	for _, tt := range tests {
		t.Run(tt.ip, func(t *testing.T) {
			asn, _ := LookupIPMeta(tt.ip)
			if asn != tt.wantASN {
				t.Errorf("LookupIPMeta(%s) ASN = %v, want %v", tt.ip, asn, tt.wantASN)
			}
		})
	}
}

func TestParseOutput(t *testing.T) {
	tester := NewRouteTester()

	mockOutput := `===BEGIN_ROUTE_TEST===
---TARGET:CU_SH---
traceroute to 210.22.97.1 (210.22.97.1), 18 hops max
 1  10.0.0.1  0.512 ms
 2  218.105.12.3  14.210 ms
 3  210.22.97.1  18.520 ms
PING_AVG_MS=18.5
---END:CU_SH---
---TARGET:CT_SH---
traceroute to 202.96.209.133 (202.96.209.133), 18 hops max
 1  10.0.0.1  0.512 ms
 2  59.43.10.1  12.300 ms
 3  59.43.18.2  15.100 ms
 4  202.96.209.133  19.200 ms
PING_AVG_MS=19.1
---END:CT_SH---
---TARGET:CM_SH---
traceroute to 211.136.112.200 (211.136.112.200), 18 hops max
 1  10.0.0.1  0.512 ms
 2  223.120.19.1  14.100 ms
 3  211.136.112.200  20.400 ms
PING_AVG_MS=20.2
---END:CM_SH---
===END_ROUTE_TEST===`

	res := tester.ParseOutput("test-server", "Tokyo-VPS", mockOutput)
	if res.ServerID != "test-server" {
		t.Errorf("ServerID = %s, want test-server", res.ServerID)
	}

	// Check CU_SH result
	var cuSH *model.RouteTargetResult
	for _, r := range res.Results {
		if r.City == "上海" && r.Carrier == model.RouteCarrierUnicom {
			cuSH = &r
			break
		}
	}

	if cuSH == nil {
		t.Fatalf("CU_SH target result not found")
	}

	if cuSH.LineCode != "cu_9929" {
		t.Errorf("CU_SH line code = %s, want cu_9929", cuSH.LineCode)
	}
	if !cuSH.IsPremium {
		t.Errorf("CU_SH isPremium should be true")
	}
	if cuSH.LatencyMs != 18.5 {
		t.Errorf("CU_SH latency = %f, want 18.5", cuSH.LatencyMs)
	}
	if len(cuSH.Hops) != 3 {
		t.Errorf("CU_SH hops count = %d, want 3", len(cuSH.Hops))
	}

	// Overall summary should reflect premium lines
	if !strings.Contains(res.OverallSummary, "9929") || !strings.Contains(res.OverallSummary, "CN2 GIA") {
		t.Errorf("OverallSummary = %s, expected to contain 9929 and CN2 GIA", res.OverallSummary)
	}
}
