package xray

import "testing"

func TestRecommendRealitySNIRanksPrefixThenLatency(t *testing.T) {
	runner := func(string) (string, error) {
		return "www.cloudflare.com|104.16.1.2|0.010|2|0\nwww.vultr.com|203.0.113.9|0.030|2|0\nwww.lenovo.com|198.51.100.8|0.005|1.1|0\n", nil
	}
	got, err := RecommendRealitySNI("203.0.113.88", "", runner)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("HTTP/1.1 候选应被剔除，实际 %#v", got)
	}
	if got[0].Domain != "www.vultr.com" || got[0].Proximity != "same_prefix_24" {
		t.Fatalf("同 /24 候选应优先: %#v", got)
	}
}

func TestClassifySNIProximityIPv6(t *testing.T) {
	if got := classifySNIProximity("2001:db8:abcd::2", "", "2001:db8:abcd::1"); got != "same_prefix_48" {
		t.Fatalf("IPv6 /48 判定错误: %s", got)
	}
}
