package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
)

// ============================================================
// 输出整形方案管理端 API
//
//	GET    /api/v1/subscriptions/profiles
//	POST   /api/v1/subscriptions/profiles
//	GET    /api/v1/subscriptions/profiles/:id
//	PUT    /api/v1/subscriptions/profiles/:id
//	DELETE /api/v1/subscriptions/profiles/:id
//	POST   /api/v1/subscriptions/profiles/validate   （不入库，纯试算）
//
// 与转换规则一致采用**全量替换**语义而非部分更新：groups / rules 是数组，
// 「部分更新一个数组」没有明确含义，前端也总是整份提交。
// ============================================================

// profileResponse 在方案本体之外带上校验告警。
//
// 告警必须随写入响应一起回去，而不是只在列表里：用户点保存的那一刻才是他
// 最可能读提示的时候。保存成功但「规则集没人引用」「测速组没填地址」这类
// 问题不说出来，就要等到订阅行为不对时才发现。
type profileResponse struct {
	*model.SubProfile
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Server) handleSubProfiles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		profiles, err := s.subProfileRepo.List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, profiles)
	case http.MethodPost:
		s.createSubProfile(w, r)
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) createSubProfile(w http.ResponseWriter, r *http.Request) {
	var p model.SubProfile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}
	// ID / 时间戳由服务端决定，忽略请求里带的值
	p.ID = ""
	normalizeSubProfile(&p)

	warnings, err := subscriber.ValidateProfile(&p)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// 防御单例方案漂移：若已存在「全局分流规则」，复用更新而非插入重复游离方案
	if p.Name == "全局分流规则" && s.subProfileRepo != nil {
		if existingList, _ := s.subProfileRepo.List(); len(existingList) > 0 {
			for _, exist := range existingList {
				if exist.Name == "全局分流规则" {
					p.ID = exist.ID
					p.CreatedAt = exist.CreatedAt
					if uerr := s.subProfileRepo.Update(&p); uerr != nil {
						s.writeError(w, http.StatusInternalServerError, uerr.Error())
						return
					}
					go s.SyncProxyClientsForAllServers(context.Background())
					s.writeJSON(w, http.StatusOK, profileResponse{SubProfile: &p, Warnings: warnings})
					return
				}
			}
		}
	}

	if err := s.subProfileRepo.Create(&p); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	go s.SyncProxyClientsForAllServers(context.Background())
	s.writeJSON(w, http.StatusCreated, profileResponse{SubProfile: &p, Warnings: warnings})
}

func (s *Server) handleSubProfileByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/subscriptions/profiles/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusNotFound, "缺少分流规则 ID")
		return
	}

	// validate 是「试算」子动作而非某个方案的 ID：让用户在保存前就能看到
	// 校验结果与告警，而不是先写进库再发现规则写错了。
	if parts[0] == "validate" {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		s.validateSubProfile(w, r)
		return
	}

	id := parts[0]
	if len(parts) >= 2 {
		s.writeError(w, http.StatusNotFound, "未知的子路径")
		return
	}

	switch r.Method {
	case http.MethodGet:
		p, err := s.subProfileRepo.GetByID(id)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if p == nil {
			s.writeError(w, http.StatusNotFound, "分流规则不存在")
			return
		}
		s.writeJSON(w, http.StatusOK, p)
	case http.MethodPut:
		existing, err := s.subProfileRepo.GetByID(id)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if existing == nil {
			s.writeError(w, http.StatusNotFound, "分流规则不存在")
			return
		}
		var req model.SubProfile
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
			return
		}
		req.ID = existing.ID
		req.CreatedAt = existing.CreatedAt
		normalizeSubProfile(&req)

		warnings, verr := subscriber.ValidateProfile(&req)
		if verr != nil {
			// 校验失败时**不得落库**：方案被多个输出共享，写入一份会让
			// 客户端拒绝加载的配置，会一次性打挂所有引用它的订阅
			s.writeError(w, http.StatusBadRequest, verr.Error())
			return
		}
		if err := s.subProfileRepo.Update(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		go s.SyncProxyClientsForAllServers(context.Background())
		s.writeJSON(w, http.StatusOK, profileResponse{SubProfile: &req, Warnings: warnings})
	case http.MethodDelete:
		// 清理输出引用与删除方案由 SubProfileRepo.Delete 在同一事务内完成
		if err := s.subProfileRepo.Delete(id); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		go s.SyncProxyClientsForAllServers(context.Background())
		s.writeJSON(w, http.StatusOK, map[string]string{"message": "分流规则已删除"})
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// validateSubProfile 只做校验、不落库。
//
// 校验失败同样返回 200：这里的「失败」是用户配置的问题，不是请求本身不合法，
// 前端要把它当成一份试算结果展示（哪条规则错了、有哪些告警），而不是当成
// 接口报错去弹红框。
func (s *Server) validateSubProfile(w http.ResponseWriter, r *http.Request) {
	var p model.SubProfile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}
	normalizeSubProfile(&p)

	resp := struct {
		OK       bool     `json:"ok"`
		Error    string   `json:"error,omitempty"`
		Warnings []string `json:"warnings"`
	}{Warnings: []string{}}

	warnings, err := subscriber.ValidateProfile(&p)
	// 预置为空切片：nil slice 会被序列化成 null，前端遍历即崩
	if warnings != nil {
		resp.Warnings = warnings
	}
	if err != nil {
		resp.Error = err.Error()
	} else {
		resp.OK = true
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// normalizeSubProfile 裁剪空白并把 nil 切片归一为空切片。
//
// 归一是必须的：这些字段会原样序列化回前端，nil 会变成 null，
// 前端遍历即崩（空列表是「刚建好还没配」的常态）。
func normalizeSubProfile(p *model.SubProfile) {
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)

	if p.NodePipeline != nil {
		normalizeNodePipeline(p.NodePipeline)
	}

	if p.Groups == nil {
		p.Groups = []model.ProxyGroupDef{}
	}
	hasZhiLianGroup := false
	for _, g := range p.Groups {
		if strings.TrimSpace(g.Name) == "直连" {
			hasZhiLianGroup = true
			break
		}
	}
	for i := range p.Groups {
		p.Groups[i].Name = strings.TrimSpace(p.Groups[i].Name)
		p.Groups[i].Filter = strings.TrimSpace(p.Groups[i].Filter)
		p.Groups[i].Exclude = strings.TrimSpace(p.Groups[i].Exclude)
		p.Groups[i].ScopeMode = strings.TrimSpace(p.Groups[i].ScopeMode)
		p.Groups[i].URL = strings.TrimSpace(p.Groups[i].URL)
		p.Groups[i].Icon = strings.TrimSpace(p.Groups[i].Icon)
		includes := trimmedNonEmpty(p.Groups[i].Includes)
		if !hasZhiLianGroup {
			for j, inc := range includes {
				if inc == "直连" {
					includes[j] = "DIRECT"
				} else if inc == "拒绝" || inc == "拦截" {
					includes[j] = "REJECT"
				}
			}
		}
		p.Groups[i].Includes = includes
		p.Groups[i].Protocols = trimmedNonEmpty(p.Groups[i].Protocols)
		p.Groups[i].Regions = trimmedNonEmpty(p.Groups[i].Regions)
	}

	// 规则逐条裁空白并丢掉纯空行：前端的多行文本框很容易留下尾部空行，
	// 空行会被解析成「规则为空」而让整份方案校验失败
	rawRules := trimmedNonEmpty(p.Rules)
	if !hasZhiLianGroup {
		for i, r := range rawRules {
			parts := strings.Split(r, ",")
			if len(parts) >= 2 {
				lastIdx := len(parts) - 1
				target := strings.TrimSpace(parts[lastIdx])
				if target == "直连" {
					parts[lastIdx] = "DIRECT"
					rawRules[i] = strings.Join(parts, ",")
				} else if target == "拒绝" || target == "拦截" {
					parts[lastIdx] = "REJECT"
					rawRules[i] = strings.Join(parts, ",")
				}
			}
		}
	}
	p.Rules = rawRules

	if p.RuleProviders == nil {
		p.RuleProviders = []model.RuleProviderDef{}
	}
	for i := range p.RuleProviders {
		p.RuleProviders[i].Name = strings.TrimSpace(p.RuleProviders[i].Name)
		p.RuleProviders[i].Type = strings.TrimSpace(p.RuleProviders[i].Type)
		p.RuleProviders[i].Behavior = strings.TrimSpace(p.RuleProviders[i].Behavior)
		p.RuleProviders[i].Format = strings.TrimSpace(p.RuleProviders[i].Format)
		p.RuleProviders[i].URL = strings.TrimSpace(p.RuleProviders[i].URL)
		p.RuleProviders[i].Path = strings.TrimSpace(p.RuleProviders[i].Path)
	}
}

// trimmedNonEmpty 裁剪每一项并丢掉空项，结果永不为 nil。
func trimmedNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func normalizeNodePipeline(np *model.NodePipelineConfig) {
	if np == nil {
		return
	}
	np.IncludeKeywords = strings.TrimSpace(np.IncludeKeywords)
	np.ExcludeKeywords = strings.TrimSpace(np.ExcludeKeywords)
	np.Protocols = strings.TrimSpace(np.Protocols)
	np.RenameTemplate = strings.TrimSpace(np.RenameTemplate)
	np.DialerProxy = strings.TrimSpace(np.DialerProxy)
	switch np.DedupBy {
	case model.DedupByFullLink, model.DedupByHostPort, model.DedupByName:
	default:
		np.DedupBy = model.DedupByHostPort
	}
	switch np.SortBy {
	case model.SortByRegion, model.SortBySource, model.SortByName:
	default:
		np.SortBy = model.SortBySource
	}
	if np.MaxNodes < 0 {
		np.MaxNodes = 0
	}
}
