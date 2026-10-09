package probe

import (
	"context"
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
