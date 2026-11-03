package subscriber

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// ============================================================
// 分流规则
//
// Clash 规则形如 TYPE,PAYLOAD,TARGET[,modifier]，MATCH 例外（只有 TYPE,TARGET）。
// 自上而下首次命中即生效，顺序就是优先级。
//
// 校验的分寸是本文件最需要注意的地方：
//
//   - **结构性错误一律硬拒**（字段数不够、目标为空、载荷非法）：这类配置
//     必然让客户端拒绝加载整份配置，放过去只会变成「导入成功但节点全空」。
//   - **未识别的规则类型只告警**：mihomo 在持续新增规则类型，把类型表当成
//     白名单会在内核升级后把用户的合法配置判成错误。但拼错 DOMAIN-SUFIX
//     这类笔误也走这条路，所以告警文案要明确提示「若确为新版内核支持请忽略」。
// ============================================================

// clashRule 是解析后的单条规则。
type clashRule struct {
	Type      string
	Payload   string
	Target    string
	Modifiers []string
	Raw       string
}

// String 序列化为规范的 Clash 规则串。
// 格式为：TYPE[,PAYLOAD],TARGET[,MODIFIERS...]
func (r clashRule) String() string {
	parts := []string{r.Type}
	if r.Payload != "" {
		parts = append(parts, r.Payload)
	}
	parts = append(parts, r.Target)
	parts = append(parts, r.Modifiers...)
	return strings.Join(parts, ",")
}

// ruleTypeSpec 描述一种规则类型的校验要求。
type ruleTypeSpec struct {
	// noPayload 为 true 表示该类型只有 TYPE,TARGET 两段（目前仅 MATCH）
	noPayload bool
	// metaOnly 仅 Clash.Meta / mihomo 支持；标准 Clash 下需降级处理
	metaOnly bool
	// validatePayload 为 nil 表示不校验载荷内容
	validatePayload func(payload string) error
}

var clashRuleTypes = map[string]ruleTypeSpec{
	"DOMAIN":         {},
	"DOMAIN-SUFFIX":  {},
	"DOMAIN-KEYWORD": {},
	"DOMAIN-REGEX":   {metaOnly: true, validatePayload: validateRegexPayload},
	"GEOIP":          {},
	"GEOSITE":        {metaOnly: true},
	"IP-CIDR":        {validatePayload: validateCIDRPayload},
	"IP-CIDR6":       {validatePayload: validateCIDRPayload},
	"IP-SUFFIX":      {metaOnly: true},
	"IP-ASN":         {metaOnly: true, validatePayload: validateNumericPayload},
	"SRC-IP-CIDR":    {validatePayload: validateCIDRPayload},
	"SRC-PORT":       {validatePayload: validatePortPayload},
	"DST-PORT":       {validatePayload: validatePortPayload},
	"PROCESS-NAME":   {},
	"PROCESS-PATH":   {metaOnly: true},
	"NETWORK":        {metaOnly: true},
	"RULE-SET":       {},
	"MATCH":          {noPayload: true},
}

func validateCIDRPayload(payload string) error {
	if _, _, err := net.ParseCIDR(payload); err != nil {
		return fmt.Errorf("不是合法的 CIDR（如 10.0.0.0/8）")
	}
	return nil
}

func validatePortPayload(payload string) error {
	// 支持单端口与 mihomo 的区间写法 1000-2000
	for _, part := range strings.SplitN(payload, "-", 2) {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("端口必须是 1-65535 的整数")
		}
	}
	return nil
}

func validateNumericPayload(payload string) error {
	if _, err := strconv.Atoi(payload); err != nil {
		return fmt.Errorf("必须是整数")
	}
	return nil
}

func validateRegexPayload(payload string) error {
	if _, err := regexp.Compile(payload); err != nil {
		return fmt.Errorf("正则无法编译: %v", err)
	}
	return nil
}

// parseClashRule 结构化解析一条规则。
//
// 刻意**不**校验类型是否已知——那是 validateProfileRules 的职责，且未知类型
// 只告警不拒绝。这里只负责切分，让渲染期的调和与校验能拿到目标段。
func parseClashRule(raw string) (clashRule, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return clashRule{}, fmt.Errorf("规则为空")
	}
	parts := strings.Split(trimmed, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 2 {
		return clashRule{}, fmt.Errorf("规则至少需要「类型,目标」两段")
	}

	r := clashRule{Type: strings.ToUpper(parts[0]), Raw: trimmed}

	// 从右往左剥掉已知修饰符，剩下的最后一段即目标
	tail := parts[1:]
	for len(tail) > 0 {
		last := tail[len(tail)-1]
		if _, isModifier := clashRuleModifiers[strings.ToLower(last)]; !isModifier {
			break
		}
		r.Modifiers = append([]string{last}, r.Modifiers...)
		tail = tail[:len(tail)-1]
	}
	if len(tail) == 0 {
		return clashRule{}, fmt.Errorf("规则缺少策略目标")
	}

	r.Target = tail[len(tail)-1]
	if r.Target == "" {
		return clashRule{}, fmt.Errorf("规则的策略目标为空")
	}
	if len(tail) > 1 {
		// 载荷本身可能含逗号（极少见），重新拼回去
		r.Payload = strings.Join(tail[:len(tail)-1], ",")
	}
	return r, nil
}

// validateProfileRules 保存方案时校验规则列表。
//
// 返回 (warnings, error)：error 表示配置必定不可用、必须让用户改；
// warnings 是「可能有问题但不敢替用户否决」的提示。
//
// providerNames 是方案里定义的 rule-provider 名字集合，用于校验 RULE-SET
// 的引用——引用了未定义的规则集，mihomo 会拒绝加载整份配置。
func validateProfileRules(rules []string, providerNames map[string]struct{}) ([]string, error) {
	var warnings []string
	seenExact := make(map[string]int, len(rules))
	seenPredicate := make(map[string]int, len(rules))

	for i, raw := range rules {
		r, err := parseClashRule(raw)
		if err != nil {
			return warnings, fmt.Errorf("第 %d 条规则「%s」%v", i+1, raw, err)
		}

		// 规则重复校验
		target := strings.TrimSpace(r.Target)
		normTarget := target
		if normTarget == "直连" {
			normTarget = "DIRECT"
		} else if normTarget == "拒绝" || normTarget == "拦截" {
			normTarget = "REJECT"
		}

		exactKey := fmt.Sprintf("%s|%s|%s|%s",
			r.Type,
			strings.ToLower(strings.TrimSpace(r.Payload)),
			strings.ToUpper(normTarget),
			strings.ToLower(strings.Join(r.Modifiers, ",")),
		)
		if prevIdx, dup := seenExact[exactKey]; dup {
			return warnings, fmt.Errorf("第 %d 条规则「%s」与第 %d 条规则完全重复", i+1, raw, prevIdx+1)
		}
		seenExact[exactKey] = i

		if r.Type != "MATCH" {
			predKey := fmt.Sprintf("%s|%s", r.Type, strings.ToLower(strings.TrimSpace(r.Payload)))
			if prevIdx, dup := seenPredicate[predKey]; dup {
				warnings = append(warnings, fmt.Sprintf(
					"第 %d 条规则「%s」与第 %d 条匹配条件相同（后置规则因自上而下匹配而无法生效）",
					i+1, raw, prevIdx+1))
			} else {
				seenPredicate[predKey] = i
			}
		}

		spec, known := clashRuleTypes[r.Type]
		if !known {
			warnings = append(warnings, fmt.Sprintf(
				"第 %d 条规则的类型「%s」未被识别——若确为新版内核支持的类型可忽略此提示，"+
					"否则请检查是否拼写有误", i+1, r.Type))
			continue
		}

		if spec.noPayload {
			if r.Payload != "" {
				return warnings, fmt.Errorf("第 %d 条规则「%s」：%s 不接受载荷，格式应为 %s,目标",
					i+1, raw, r.Type, r.Type)
			}
		} else {
			if r.Payload == "" {
				return warnings, fmt.Errorf("第 %d 条规则「%s」：%s 缺少载荷，格式应为 %s,载荷,目标",
					i+1, raw, r.Type, r.Type)
			}
			if spec.validatePayload != nil {
				if err := spec.validatePayload(r.Payload); err != nil {
					return warnings, fmt.Errorf("第 %d 条规则「%s」的载荷有误：%v", i+1, raw, err)
				}
			}
		}

		if r.Type == "RULE-SET" {
			if _, ok := providerNames[r.Payload]; !ok {
				return warnings, fmt.Errorf(
					"第 %d 条规则引用了未定义的规则集「%s」——客户端会拒绝加载整份配置",
					i+1, r.Payload)
			}
		}
	}

	// MATCH 应当是最后一条：它无条件命中，后面的规则永远不会被求值。
	// 这不影响配置能否加载，所以只告警。
	for i, raw := range rules {
		if r, err := parseClashRule(raw); err == nil && r.Type == "MATCH" && i != len(rules)-1 {
			warnings = append(warnings, fmt.Sprintf(
				"第 %d 条 MATCH 之后还有 %d 条规则，它们永远不会生效（MATCH 无条件命中）",
				i+1, len(rules)-i-1))
			break
		}
	}
	return warnings, nil
}

// metaOnlyTargets 仅 mihomo 支持的策略目标，标准 Clash 下需降级。
var metaOnlyTargets = map[string]string{
	"PASS":        "DIRECT",
	"REJECT-DROP": "REJECT",
}

// downgradeRulesForStandardClash 把 mihomo 专有语法降级成标准 Clash 可用的形式。
//
// 为什么要降级而不是报错：方案是**可复用实体**，同一份方案可能同时挂在
// clash_meta 与 clash 两个输出上。为 meta 写的规则不该让 clash 输出直接失败，
// 但也不能原样发出去——标准内核遇到不认识的规则类型会拒绝加载整份配置。
//
// 丢弃比保留安全，但丢弃会改变分流结果，所以每一条都回显告警。
func downgradeRulesForStandardClash(rules []string) ([]string, []string) {
	var warnings []string
	out := make([]string, 0, len(rules))
	for _, raw := range rules {
		r, err := parseClashRule(raw)
		if err != nil {
			continue // 结构性错误在保存期已拦下，这里静默跳过
		}
		if spec, known := clashRuleTypes[r.Type]; known && spec.metaOnly {
			warnings = append(warnings, fmt.Sprintf(
				"规则「%s」使用了仅 Clash.Meta 支持的类型 %s，标准 Clash 输出中已忽略",
				raw, r.Type))
			continue
		}
		// RULE-SET 要特殊处理，而不是在类型表里标成 metaOnly：这条规则类型
		// 本身在 Clash Premium 里是合法的，问题在于它依赖 rule-providers 段，
		// 而我们只在 meta 输出里发射那一段。两者必须同去同留——只丢一边会留下
		// 「规则引用了不存在的规则集」，客户端拒绝加载整份配置。
		if r.Type == "RULE-SET" {
			warnings = append(warnings, fmt.Sprintf(
				"规则「%s」依赖 rule-providers，而标准 Clash 输出不含该段，已一并忽略", raw))
			continue
		}
		if replacement, isMetaTarget := metaOnlyTargets[strings.ToUpper(r.Target)]; isMetaTarget {
			origTarget := r.Target
			r.Target = replacement
			downgraded := r.String()
			warnings = append(warnings, fmt.Sprintf(
				"规则「%s」的目标 %s 仅 Clash.Meta 支持，标准 Clash 输出中已降级为 %s",
				raw, origTarget, replacement))
			out = append(out, downgraded)
			continue
		}
		out = append(out, raw)
	}
	return out, warnings
}

// rulesReferencedProviders 收集规则实际用到的规则集名字。
//
// 没被任何规则引用的规则集必须从输出里剔除：客户端会去**真的下载**每一个
// 声明的规则集，留着没人用的纯属让用户多等一次网络请求，URL 不可达时
// 还可能连带拖累启动。
func rulesReferencedProviders(rules []string) map[string]struct{} {
	used := make(map[string]struct{})
	for _, raw := range rules {
		if r, err := parseClashRule(raw); err == nil && r.Type == "RULE-SET" && r.Payload != "" {
			used[r.Payload] = struct{}{}
		}
	}
	return used
}

// pruneUnusedProviders 剔除无人引用的规则集。
//
// meta=false 时整批剔除：rule-providers 是 mihomo / Clash Premium 的能力，
// 标准内核不认这个顶层键。此时引用它们的 RULE-SET 规则已被
// downgradeRulesForStandardClash 一并移除，不会留下悬空引用。
func pruneUnusedProviders(providers []RuleProviderSpec, rules []string, meta bool) ([]RuleProviderSpec, []string) {
	if len(providers) == 0 {
		return nil, nil
	}
	if !meta {
		return nil, []string{fmt.Sprintf(
			"标准 Clash 输出不支持 rule-providers，已忽略 %d 个规则集及引用它们的规则",
			len(providers))}
	}

	used := rulesReferencedProviders(rules)
	var warnings []string
	out := make([]RuleProviderSpec, 0, len(providers))
	for _, p := range providers {
		if _, ok := used[p.Name]; !ok {
			warnings = append(warnings, fmt.Sprintf(
				"规则集「%s」没有任何 RULE-SET 规则引用，已从输出中剔除（客户端会逐个下载声明的规则集）",
				p.Name))
			continue
		}
		out = append(out, p)
	}
	return out, warnings
}
