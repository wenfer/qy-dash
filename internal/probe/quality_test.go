package probe

import (
	"context"
	"strings"
	"testing"

	"qy-xray/internal/model"
)

func TestParseOutputNormal(t *testing.T) {
	tester := NewIPQualityTester()
	server := &model.Server{
		ID:   "srv-1",
		Name: "Tokyo-Node",
		Host: "198.51.100.2",
	}

	stdout := `Some header log...
===BEGIN_RESULT===
CF_IP=198.51.100.2
CF_COLO=NRT
CF_LOC=JP
CF_WARP=off
G_LOC=
YT_GL=JP
YT_NOT_AVAIL=0
OAI_UNSUPPORTED=0
OAI_AUTH_ERR=1
NF_RES=200
NF_ORIG=200
DP_RES=200
IP_API_RAW={"status":"success","country":"Japan","countryCode":"JP","regionName":"Tokyo","city":"Tokyo","isp":"Sakura Internet","as":"AS9371","query":"198.51.100.2","hosting":true}
===END_RESULT===
`

	res := tester.parseOutput(stdout, server)
	if res.IsSongzhong {
		t.Fatalf("expected IsSongzhong=false, got true")
	}
	if res.YouTubeRegion != "JP" {
		t.Fatalf("expected YouTubeRegion=JP, got %s", res.YouTubeRegion)
	}
	if !res.YouTubePremium {
		t.Fatalf("expected YouTubePremium=true")
	}
	if res.CFColo != "NRT" {
		t.Fatalf("expected CFColo=NRT, got %s", res.CFColo)
	}
	if res.OpenAIStatus != "原生支持 (Unlocked)" {
		t.Fatalf("expected OpenAI Unlocked, got %s", res.OpenAIStatus)
	}
	if res.NetflixStatus != "完整解锁 (Full Native)" {
		t.Fatalf("expected Netflix Full Native, got %s", res.NetflixStatus)
	}
	if res.IPType != "数据中心机房 (Datacenter)" {
		t.Fatalf("expected Datacenter IPType, got %s", res.IPType)
	}
}

func TestParseOutputSongzhong(t *testing.T) {
	tester := NewIPQualityTester()
	server := &model.Server{
		ID:   "srv-2",
		Name: "US-Node-Songzhong",
		Host: "198.51.100.3",
	}

	stdout := `===BEGIN_RESULT===
CF_IP=198.51.100.3
CF_COLO=SJC
CF_LOC=US
CF_WARP=off
G_LOC=https://www.google.com.hk/
YT_GL=CN
YT_NOT_AVAIL=1
OAI_UNSUPPORTED=1
OAI_AUTH_ERR=0
NF_RES=403
NF_ORIG=200
DP_RES=403
IP_API_RAW={"status":"success","country":"United States","countryCode":"US","regionName":"California","city":"San Jose","isp":"Host Provider","as":"AS12345","query":"198.51.100.3","hosting":true}
===END_RESULT===
`

	res := tester.parseOutput(stdout, server)
	if !res.IsSongzhong {
		t.Fatalf("expected IsSongzhong=true, got false")
	}
	if res.YouTubeRegion != "CN" {
		t.Fatalf("expected YouTubeRegion=CN, got %s", res.YouTubeRegion)
	}
	if res.YouTubePremium {
		t.Fatalf("expected YouTubePremium=false when songzhong")
	}
	if res.NetflixStatus != "仅自制剧 (Originals Only)" {
		t.Fatalf("expected Netflix Originals Only, got %s", res.NetflixStatus)
	}
	if res.OpenAIStatus != "地区不支持 (Unsupported Region)" {
		t.Fatalf("expected OpenAI Unsupported Region, got %s", res.OpenAIStatus)
	}
}

// YouTube 区域缺失时，结论不得声称"YouTube 识别正常"。
func TestParseOutputMissingYouTubeRegionReason(t *testing.T) {
	tester := NewIPQualityTester()
	server := &model.Server{ID: "srv-4", Name: "JP-Node", Host: "198.51.100.5"}

	stdout := `===BEGIN_RESULT===
DEFAULT_STACK=ipv4
V4_IP=198.51.100.5
V4_LOC=JP
V4_YT_GL=
V4_YT_NOT_AVAIL=0
IP_API_RAW={"status":"success","country":"Japan","countryCode":"JP","query":"198.51.100.5","hosting":true}
===END_RESULT===
`

	res := tester.parseOutput(stdout, server)
	if res.IPv4IsSongzhong {
		t.Fatalf("expected IPv4IsSongzhong=false")
	}
	if !strings.Contains(res.IPv4SongzhongReason, "未获取") {
		t.Fatalf("YouTube 缺失时结论应注明未获取, got: %s", res.IPv4SongzhongReason)
	}
	if strings.Contains(res.IPv4SongzhongReason, "识别正常") {
		t.Fatalf("YouTube 缺失时不得声称识别正常, got: %s", res.IPv4SongzhongReason)
	}
}

func TestRunTestWithRunner(t *testing.T) {
	tester := NewIPQualityTester()
	server := &model.Server{
		ID:   "srv-3",
		Name: "Runner-Test",
		Host: "198.51.100.4",
	}

	mockRunner := func(script string) (string, error) {
		return `===BEGIN_RESULT===
CF_IP=198.51.100.4
CF_COLO=HKG
CF_LOC=HK
CF_WARP=off
YT_GL=HK
YT_NOT_AVAIL=0
OAI_AUTH_ERR=1
NF_RES=200
DP_RES=200
IP_API_RAW={"status":"success","country":"Hong Kong","countryCode":"HK","query":"198.51.100.4","hosting":false}
===END_RESULT===`, nil
	}

	res, err := tester.RunTest(context.Background(), server, "", mockRunner)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsSongzhong {
		t.Fatalf("expected not songzhong")
	}
	if res.IPType != "原生住宅宽带 (Residential)" {
		t.Fatalf("expected Residential, got %s", res.IPType)
	}
}

func TestDualStackIPv6SongzhongWithIPv6Default(t *testing.T) {
	tester := NewIPQualityTester()
	server := &model.Server{
		ID:   "srv-dual-1",
		Name: "Dual-Stack-VPS",
		Host: "198.51.100.10",
	}

	stdout := `===BEGIN_RESULT===
DEFAULT_STACK=ipv6
LOCAL_IFACES=eth0,eth1
V4_IP=198.51.100.10
V4_COLO=NRT
V4_LOC=JP
V4_WARP=off
V4_G_LOC=
V4_YT_GL=JP
V4_YT_NOT_AVAIL=0
V6_IP=2001:db8::10
V6_COLO=HKG
V6_LOC=CN
V6_G_LOC=https://www.google.cn/
V6_YT_GL=CN
V6_YT_NOT_AVAIL=1
IP_API_RAW={"status":"success","country":"Japan","countryCode":"JP","query":"198.51.100.10","hosting":true}
===END_RESULT===`

	res := tester.parseOutput(stdout, server)
	if !res.HasIPv4 || !res.HasIPv6 {
		t.Fatalf("expected HasIPv4 and HasIPv6 both true")
	}
	if res.DefaultStack != "ipv6" {
		t.Fatalf("expected DefaultStack=ipv6, got %s", res.DefaultStack)
	}
	if res.IPv4IsSongzhong {
		t.Fatalf("expected IPv4IsSongzhong=false")
	}
	if !res.IPv6IsSongzhong {
		t.Fatalf("expected IPv6IsSongzhong=true")
	}
	// Because IPv6 is songzhong AND system defaults to IPv6, overall IsSongzhong MUST be true
	if !res.IsSongzhong {
		t.Fatalf("expected IsSongzhong=true when prioritized IPv6 is songzhong")
	}
	if res.GoogleRegion != "CN" {
		t.Fatalf("expected GoogleRegion=CN, got %s", res.GoogleRegion)
	}
	if !strings.Contains(res.SongzhongReason, "系统默认优先走 IPv6 出口，但 IPv6 已送中") {
		t.Fatalf("unexpected SongzhongReason: %s", res.SongzhongReason)
	}
}

func TestDualStackBothClean(t *testing.T) {
	tester := NewIPQualityTester()
	server := &model.Server{
		ID:   "srv-dual-clean",
		Name: "Clean-Dual-VPS",
		Host: "198.51.100.20",
	}

	stdout := `===BEGIN_RESULT===
DEFAULT_STACK=ipv6
LOCAL_IFACES=eth0
V4_IP=198.51.100.20
V4_COLO=NRT
V4_LOC=JP
V4_G_LOC=
V4_YT_GL=JP
V4_YT_NOT_AVAIL=0
V6_IP=2001:db8::20
V6_COLO=NRT
V6_LOC=JP
V6_G_LOC=
V6_YT_GL=JP
V6_YT_NOT_AVAIL=0
IP_API_RAW={"status":"success","country":"Japan","countryCode":"JP","query":"198.51.100.20","hosting":true}
===END_RESULT===`

	res := tester.parseOutput(stdout, server)
	if res.IsSongzhong {
		t.Fatalf("expected IsSongzhong=false, got true (reason: %s)", res.SongzhongReason)
	}
	if res.IPv4IsSongzhong || res.IPv6IsSongzhong {
		t.Fatalf("expected neither stack is songzhong")
	}
	if !res.YouTubePremium {
		t.Fatalf("expected YouTubePremium=true")
	}
}

