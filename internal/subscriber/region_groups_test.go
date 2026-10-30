package subscriber

import (
	"reflect"
	"strings"
	"testing"

	"qy-xray/internal/model"
)

func TestEmptyRegionGroupsOmittedAcrossFormats(t *testing.T) {
	for _, format := range []model.SubOutputFormat{model.OutputFormatClash, model.OutputFormatClashMeta, model.OutputFormatSingbox, model.OutputFormatShoes} {
		for _, mode := range []string{"region-code", "legacy-regex", "only-region", "direct-member", "composite"} {
			t.Run(string(format)+"/"+mode, func(t *testing.T) {
				regional := model.ProxyGroupDef{Name: "日本节点", Type: model.GroupTypeURLTest, Regions: []string{"JP"}}
				if mode == "legacy-regex" {
					regional.Regions = nil
					regional.Filter = "(?i)日本|JP|Japan"
				}
				if mode == "direct-member" {
					regional.Includes = []string{"DIRECT"}
				}
				groups := []model.ProxyGroupDef{
					{Name: "主出口", Type: model.GroupTypeSelect, Includes: []string{"日本节点", "香港节点"}},
					regional,
					{Name: "香港节点", Type: model.GroupTypeSelect, Regions: []string{"HK"}},
				}
				if mode == "only-region" {
					groups = []model.ProxyGroupDef{regional}
				}
				if mode == "composite" {
					groups = append(groups, model.ProxyGroupDef{Name: "日本自动", Type: model.GroupTypeSelect, Includes: []string{"日本节点", "DIRECT"}})
					groups[0].Includes = append(groups[0].Includes, "日本自动")
				}
				profile, err := buildRenderProfile(&model.SubProfile{Groups: groups, Rules: []string{
					"DOMAIN-SUFFIX,japan-only.example,日本节点", "MATCH,主出口",
				}})
				if err != nil {
					t.Fatal(err)
				}
				original := RenderProfile{Groups: append([]ProxyGroupSpec(nil), profile.Groups...), Rules: append([]string(nil), profile.Rules...)}
				nodes := []model.ProxyNode{{Name: "香港 01", Protocol: "trojan", Host: "hk.example.com", Port: 443, IsAlive: true, Params: map[string]string{"password": "test"}}}
				out, err := RenderWithProfile(nodes, format, &profile)
				if err != nil {
					t.Fatal(err)
				}
				for _, absent := range []string{"日本节点", "日本自动", "japan-only.example"} {
					if strings.Contains(out.Content, absent) {
						t.Fatalf("empty region still appears (%s):\n%s", absent, out.Content)
					}
				}
				if !strings.Contains(out.Content, "香港 01") {
					t.Fatal("valid node disappeared")
				}
				if !reflect.DeepEqual(original.Groups, profile.Groups) || !reflect.DeepEqual(original.Rules, profile.Rules) {
					t.Fatal("shared profile was mutated")
				}
				// The saved region must reappear when its nodes return.
				nodes = append(nodes, model.ProxyNode{Name: "日本 01", Protocol: "trojan", Host: "jp.example.com", Port: 443, IsAlive: true, Params: map[string]string{"password": "test"}})
				out, err = RenderWithProfile(nodes, format, &profile)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(out.Content, "日本节点") || !strings.Contains(out.Content, "japan-only.example") {
					t.Fatalf("returning region not restored:\n%s", out.Content)
				}
			})
		}
	}
}

func TestRegionRemovedWhenClientSkipsItsNodes(t *testing.T) {
	profile := RenderProfile{Groups: []ProxyGroupSpec{
		{Name: "主出口", Type: "select", Selector: allNodesSelector(), Members: []string{"日本节点"}},
		{Name: "日本节点", Type: "select", Selector: regionSelector("JP")},
	}, Rules: []string{"DOMAIN-SUFFIX,japan-only.example,日本节点", "MATCH,主出口"}}
	nodes := []model.ProxyNode{
		{Name: "日本 Hy2", Protocol: "hysteria2", Host: "jp.example.com", Port: 443, Params: map[string]string{"password": "test"}},
		{Name: "香港 Trojan", Protocol: "trojan", Host: "hk.example.com", Port: 443, Params: map[string]string{"password": "test"}},
	}
	for _, format := range []model.SubOutputFormat{model.OutputFormatClash, model.OutputFormatClashMeta} {
		out, err := RenderWithProfile(nodes, format, &profile)
		if err != nil {
			t.Fatal(err)
		}
		wantRegion := format == model.OutputFormatClashMeta
		if strings.Contains(out.Content, "日本节点") != wantRegion {
			t.Fatalf("wrong region for %s:\n%s", format, out.Content)
		}
	}
}
