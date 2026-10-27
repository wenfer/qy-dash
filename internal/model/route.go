package model

import "time"

// RouteHop represents a single hop along a traceroute path
type RouteHop struct {
	Hop       int     `json:"hop"`
	IP        string  `json:"ip"`
	Hostname  string  `json:"hostname,omitempty"`
	ASN       string  `json:"asn,omitempty"`
	ISP       string  `json:"isp,omitempty"`
	LatencyMs float64 `json:"latency_ms"`
}

// RouteCarrier represents China's major telecommunications carriers
type RouteCarrier string

const (
	RouteCarrierTelecom RouteCarrier = "telecom" // 中国电信
	RouteCarrierUnicom  RouteCarrier = "unicom"  // 中国联通
	RouteCarrierMobile  RouteCarrier = "mobile"  // 中国移动
)

// RouteTargetResult represents the return route result to a specific China city/carrier target
type RouteTargetResult struct {
	Carrier     RouteCarrier `json:"carrier"`      // "telecom", "unicom", "mobile"
	CarrierName string       `json:"carrier_name"` // "中国电信", "中国联通", "中国移动"
	City        string       `json:"city"`         // "广州", "上海", "北京", "成都"
	TargetIP    string       `json:"target_ip"`    // e.g. "202.96.209.133"
	LineCode    string       `json:"line_code"`    // e.g. "cu_9929", "cu_4837", "cu_10099", "ct_cn2_gia", "ct_cn2_gt", "ct_163", "cm_cmin2", "cm_cmi", "cm_cmnet", "other"
	LineName    string       `json:"line_name"`    // e.g. "联通 9929 精品", "电信 CN2 GIA", "移动 CMIN2", "联通 4837"
	IsPremium   bool         `json:"is_premium"`   // True if premium route (9929, CN2 GIA, CMIN2, 10099)
	LatencyMs   float64      `json:"latency_ms"`   // Round-trip latency in ms
	HopCount    int          `json:"hop_count"`
	Hops        []RouteHop   `json:"hops,omitempty"`
	Status      string       `json:"status"`       // "success", "timeout", "error"
	Error       string       `json:"error,omitempty"`
}

// CarrierRouteSummary summarizes the outbound route quality for one carrier across cities
type CarrierRouteSummary struct {
	Carrier     RouteCarrier `json:"carrier"`
	CarrierName string       `json:"carrier_name"`
	LineCode    string       `json:"line_code"`
	LineName    string       `json:"line_name"`
	IsPremium   bool         `json:"is_premium"`
	AvgLatency  float64      `json:"avg_latency"`
}

// ServerRouteTestResult represents the full route test result for a server
type ServerRouteTestResult struct {
	ServerID         string                `json:"server_id"`
	ServerName       string                `json:"server_name,omitempty"`
	TestedAt         time.Time             `json:"tested_at"`
	OverallSummary   string                `json:"overall_summary"`   // e.g. "联通 9929 精品 / 电信 CN2 GIA"
	CarrierSummaries []CarrierRouteSummary `json:"carrier_summaries"`
	Results          []RouteTargetResult   `json:"results"`
}
