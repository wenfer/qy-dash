package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
	"qy-dash/web"
)

// ============================================================
// 订阅转换规则导入与导出 API
//
//   GET  /api/v1/subscriptions/export?scope=all|rules|profiles
//   POST /api/v1/subscriptions/import
//
// 导出输出结构化的 JSON，方便用户备份或给 AI 作为 Few-shot 转换模版；
// 导入支持单条规则、多条规则数组或打包包体，所有项目在落库前做全量
// 静态合法性校验（模板语法、脚本编译、分流成环与目标存在性），
// 全部通过后才落库，防止半导入状态。
// ============================================================

// SubExportBundle 导出的规则包结构。
type SubExportBundle struct {
	Version    string                  `json:"version"`
	ExportedAt time.Time               `json:"exported_at"`
	Rules      []*model.ConversionRule `json:"rules,omitempty"`
	Profiles   []*model.SubProfile     `json:"profiles,omitempty"`
}

// MarshalJSON 确保当字段非 nil 时（包括空切片 []），始终序列化为 JSON 数组而不是被 omitempty 剔除。
// 当某个 scope 未请求该字段时（字段为 nil），则在输出中省略该键。
func (b SubExportBundle) MarshalJSON() ([]byte, error) {
	m := map[string]any{
		"version":     b.Version,
		"exported_at": b.ExportedAt,
	}
	if b.Rules != nil {
		m["rules"] = b.Rules
	}
	if b.Profiles != nil {
		m["profiles"] = b.Profiles
	}
	return json.Marshal(m)
}

// SubImportResponse 导入结果回显。
type SubImportResponse struct {
	Message          string   `json:"message"`
	ImportedRules    int      `json:"imported_rules"`
	ImportedProfiles int      `json:"imported_profiles"`
	Warnings         []string `json:"warnings,omitempty"`
}

func (s *Server) handleSubExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = "all"
	}

	bundle := SubExportBundle{
		Version:    web.Version(),
		ExportedAt: time.Now().UTC(),
	}

	if scope == "all" || scope == "rules" {
		rules, err := s.subRuleRepo.List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("获取转换规则失败: %v", err))
			return
		}
		if rules == nil {
			rules = []*model.ConversionRule{}
		}
		bundle.Rules = rules
	}

	if scope == "all" || scope == "profiles" {
		profiles, err := s.subProfileRepo.List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("获取分流规则失败: %v", err))
			return
		}
		if profiles == nil {
			profiles = []*model.SubProfile{}
		}
		bundle.Profiles = profiles
	}

	s.writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleSubImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// 1. 解码为 raw json，兼容三种形式：
	//    - { rules: [...], profiles: [...] }
	//    - [ { ... }, { ... } ]
	//    - { ... } （单条 rule 或 profile）
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		s.writeError(w, http.StatusBadRequest, fmt.Sprintf("解析 JSON 请求失败: %v", err))
		return
	}

	rules, profiles, err := parseImportPayload(raw)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if len(rules) == 0 && len(profiles) == 0 {
		s.writeError(w, http.StatusBadRequest, "未检测到有效的转换规则或分流规则")
		return
	}

	// 2. 预校验所有转换规则（全量通过才入库）
	for i := range rules {
		rule := &rules[i]
		if strings.TrimSpace(rule.Name) == "" {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条转换规则名称不能为空", i+1))
			return
		}
		normalizeSubRule(rule)
		if err := subscriber.ValidateRenameTemplate(rule.RenameTemplate); err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("转换规则「%s」的重命名模板错误: %v", rule.Name, err))
			return
		}
	}

	// 3. 预校验所有分流规则
	var allWarnings []string
	for i := range profiles {
		p := &profiles[i]
		if strings.TrimSpace(p.Name) == "" {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条分流规则名称不能为空", i+1))
			return
		}
		normalizeSubProfile(p)
		warnings, err := subscriber.ValidateProfile(p)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("分流规则「%s」校验失败: %v", p.Name, err))
			return
		}
		if len(warnings) > 0 {
			for _, wmsg := range warnings {
				allWarnings = append(allWarnings, fmt.Sprintf("「%s」: %s", p.Name, wmsg))
			}
		}
	}

	// 4. 全部校验通过，批量持久化（重置 ID 生成新记录）
	importedRules := 0
	for i := range rules {
		rule := rules[i]
		rule.ID = "" // 强制生成全新 UUID，杜绝主键冲突
		if err := s.subRuleRepo.Create(&rule); err != nil {
			s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("保存转换规则「%s」失败: %v", rule.Name, err))
			return
		}
		importedRules++
	}

	importedProfiles := 0
	for i := range profiles {
		p := profiles[i]
		p.ID = "" // 强制生成全新 UUID
		if err := s.subProfileRepo.Create(&p); err != nil {
			s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("保存分流规则「%s」失败: %v", p.Name, err))
			return
		}
		importedProfiles++
	}

	s.writeJSON(w, http.StatusOK, SubImportResponse{
		Message:          "导入成功",
		ImportedRules:    importedRules,
		ImportedProfiles: importedProfiles,
		Warnings:         allWarnings,
	})
}

// parseImportPayload 智能解析用户或 AI 生成的 JSON。
func parseImportPayload(raw []byte) ([]model.ConversionRule, []model.SubProfile, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, nil, fmt.Errorf("导入内容为空")
	}

	// 情况 1: 顶层为 Array -> [ {...}, {...} ]
	if strings.HasPrefix(trimmed, "[") {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, nil, fmt.Errorf("解析规则数组失败: %w", err)
		}
		var rules []model.ConversionRule
		var profiles []model.SubProfile
		for i, item := range list {
			if isProfileObject(item) {
				var p model.SubProfile
				if err := json.Unmarshal(item, &p); err != nil {
					return nil, nil, fmt.Errorf("解析第 %d 项分流规则失败: %w", i+1, err)
				}
				profiles = append(profiles, p)
			} else {
				var r model.ConversionRule
				if err := json.Unmarshal(item, &r); err != nil {
					return nil, nil, fmt.Errorf("解析第 %d 项转换规则失败: %w", i+1, err)
				}
				rules = append(rules, r)
			}
		}
		return rules, profiles, nil
	}

	// 情况 2: 顶层为 Object
	// 先尝试按包含 rules 或 profiles 的 Bundle 解析
	var bundle struct {
		Rules    []model.ConversionRule `json:"rules"`
		Profiles []model.SubProfile     `json:"profiles"`
	}
	if err := json.Unmarshal(raw, &bundle); err == nil && (len(bundle.Rules) > 0 || len(bundle.Profiles) > 0) {
		return bundle.Rules, bundle.Profiles, nil
	}

	// 单个对象：判断是 SubProfile 还是 ConversionRule
	if isProfileObject(raw) {
		var p model.SubProfile
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, nil, fmt.Errorf("解析分流规则失败: %w", err)
		}
		return nil, []model.SubProfile{p}, nil
	}

	var r model.ConversionRule
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, nil, fmt.Errorf("解析转换规则失败: %w", err)
	}
	return []model.ConversionRule{r}, nil, nil
}

// isProfileObject 启发式判断一个 JSON 对象是否代表分流规则（SubProfile）。
// 若含有 groups 或 rule_providers 字段，则必定是分流规则而非转换规则。
func isProfileObject(raw []byte) bool {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	if _, ok := probe["groups"]; ok {
		return true
	}
	if _, ok := probe["rule_providers"]; ok {
		return true
	}
	if _, ok := probe["node_pipeline"]; ok {
		return true
	}
	return false
}
