package subscriber

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"qy-xray/internal/model"
)

// ============================================================
// 自定义转换脚本（goja）
//
// 内置阶段（过滤/去重/重命名/排序/截断）覆盖不了所有整形需求，因此开放一个
// 脚本阶段：用户在规则里写一段 JS，对**整个节点集合**做最终整形。
//
// 安全边界是本文件最重要的部分，逐条说明为什么这么设：
//
//   - 只注入 nodes 与 console，不注入 require / process / fetch / 文件 /
//     网络 / 定时器。goja 本身不提供这些能力，不注入就没有攻击面。
//   - 2 秒硬超时。中断只能在 JS 指令边界生效，纯计算死循环可以被打断；
//     代价是用户在脚本里写的慢操作（如对 1 万节点做 O(n²)）会被砍断，
//     这正是超时的目的——订阅是同步端点，不能被单个脚本拖死。
//   - 返回值逐字段校验。放行结构非法的返回值等于把畸形配置发去客户端，
//     而客户端对畸形配置的反应是**拒绝加载整份订阅**（节点全空且不报错）。
//   - 编译错误在保存期硬拒（CompileConversionScript），运行时错误在渲染期
//     跳过本阶段并回显告警。一个脚本写错了不该让整份订阅 500。
//
// 与 reconcile 的哲学一致：保存期的问题「拦住并说清怎么改」，
// 渲染期的问题「补成合法配置并如实回显」。
// ============================================================

const (
	// scriptTimeout 单次执行的时间上限。
	//
	// 2 秒是对「同步订阅端点」与「脚本能做的事」的折衷：客户端拉订阅有
	// 自己的超时（通常 10-30 秒），服务端还要给抓取与渲染留时间。
	scriptTimeout = 2 * time.Second

	// entrypointCheckTimeout 保存期试运行顶层代码的上限。
	//
	// 顶层代码正常只是函数定义，毫秒级完成；这个上限只为「用户把死循环
	// 写在 convert 外面」兜底，别让保存接口被拖住。
	entrypointCheckTimeout = 200 * time.Millisecond

	// maxScriptSize 源码长度上限。
	//
	// 不设上限的话，用户可以往库里塞几 MB 的脚本——既拖慢每次执行，
	// 也让规则列表接口的响应体失控。64KB 对转换逻辑绰绰有余。
	maxScriptSize = 64 * 1024

	// maxScriptReturnNodes 脚本允许返回的节点数量上限。
	//
	// 订阅转换是同步链路，单次产出过万节点不仅反序列化消耗大量内存，
	// 也会让下游的 Clash/sing-box 序列化器产生数兆乃至数十兆的响应体。
	maxScriptReturnNodes = 10000

	// scriptEntrypoint 入口函数名。固定而不是让用户配置：
	// 少一个可配项就少一处能配错的地方，错误信息也能写死。
	scriptEntrypoint = "convert"
)

// errScriptTimeout 超时时传给 vm.Interrupt 的值。
var errScriptTimeout = errors.New("脚本执行超时")

// maxConcurrentScripts 限制系统内同时执行的转换脚本数量。
const maxConcurrentScripts = 4

var scriptSem = make(chan struct{}, maxConcurrentScripts)

// deterministicScriptTime 固定的脚本虚拟时间基准（2023-11-14 22:13:20 UTC）。
var deterministicScriptTime = time.Unix(1700000000, 0).UTC()

// maxCallStackDepth 限制 JS 函数调用栈深度，防止深递归造成调用栈撑大。
const maxCallStackDepth = 256

// newScriptVM 创建并初始化隔离的 JS 运行环境。
//
// 确定性保证：SetTimeSource 与 SetRandSource 固定时间基准与伪随机种子，
// 确保同一脚本对同一节点输入必定产生逐字节相同的输出，避免破坏内容派生缓存键并造成 ETag 抖动。
//
// 资源防卫与残留风险：
//   - SetMaxCallStackSize(256) 限制递归栈深度。
//   - goja 本身不提供堆内存上限配额（从宿主 Go 堆无界分配），此项属于已知残留风险：
//     单次死循环或暴风分配靠 2 秒硬超时（vm.Interrupt）强行打断，并发量由 scriptSem 闸门控制。
func newScriptVM() *goja.Runtime {
	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStackDepth)
	vm.SetTimeSource(func() time.Time { return deterministicScriptTime })
	// 每次初始化用固定 seed 0 的伪随机源，保证随机数序列确定性
	rng := rand.New(rand.NewSource(0))
	vm.SetRandSource(rng.Float64)
	return vm
}

const maxProgramCacheEntries = 128

// programCache 限制大小的编译产物缓存（FIFO 逐出）。
//
// 订阅是高频端点，以源码散列为键避免重复编译；同时设定上限（128 个），
// 防止长期频繁编辑脚本时条目只进不出导致内存缓慢积累。
type programCache struct {
	mu      sync.RWMutex
	entries map[string]*goja.Program
	order   []string
}

func (c *programCache) get(key string) *goja.Program {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.entries == nil {
		return nil
	}
	return c.entries[key]
}

func (c *programCache) put(key string, prg *goja.Program) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*goja.Program, maxProgramCacheEntries)
		c.order = make([]string, 0, maxProgramCacheEntries)
	}
	if _, exists := c.entries[key]; exists {
		c.entries[key] = prg
		return
	}
	if len(c.order) >= maxProgramCacheEntries {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
	c.entries[key] = prg
	c.order = append(c.order, key)
}

var scriptProgramCache = &programCache{}

// ScriptOutcome 一次脚本执行的结果。
type ScriptOutcome struct {
	// Nodes 脚本处理后的节点集合；脚本被跳过时是**原样**的入参。
	Nodes []model.ProxyNode
	// Logs 脚本里 console.* 的输出，回显给用户做调试。
	Logs []string
	// Warnings 跳过原因或执行中的问题，面向用户的中文文案。
	Warnings []string
}

// CompileConversionScript 保存期校验：编译 + 试运行顶层代码 + 检查入口函数。
//
// 为什么试运行顶层：入口函数是否存在只能执行后从环境里取（顶层代码才
// 会把函数定义放进全局）。顶层正常只是函数定义，毫秒级完成，且被
// entrypointCheckTimeout 兜底，不会把保存接口拖住。
//
// 不调用 convert 本身——那是渲染期的事，保存期碰用户的计算逻辑有风险。
func CompileConversionScript(script string) error {
	src := strings.TrimSpace(script)
	if src == "" {
		return nil // 空脚本 = 不启用，合法
	}
	if len(src) > maxScriptSize {
		return fmt.Errorf("脚本过长（%d 字节，上限 %d）——转换逻辑通常远小于此，"+
			"超长往往是把数据硬编码进了脚本", len(src), maxScriptSize)
	}

	prg, err := goja.Compile("conversion.js", src, false)
	if err != nil {
		return fmt.Errorf("脚本语法错误: %v", err)
	}

	vm := newScriptVM()
	_ = newConsoleSink(vm) // 顶层若 console.log，输出丢弃即可
	timer := time.AfterFunc(entrypointCheckTimeout, func() { vm.Interrupt(errScriptTimeout) })
	defer timer.Stop()

	if _, err := vm.RunProgram(prg); err != nil {
		return fmt.Errorf("脚本顶层代码执行出错: %v", scriptErrorMessage(err))
	}
	fn, ok := goja.AssertFunction(vm.Get(scriptEntrypoint))
	if !ok || fn == nil {
		return fmt.Errorf("脚本未定义 %s(nodes) 函数——示例：\n"+
			"function convert(nodes) {\n  return nodes.filter(n => n.regionCode === 'HK');\n}",
			scriptEntrypoint)
	}
	return nil
}

// RunConversionScript 执行脚本，返回处理后的节点与回显信息。
//
// 任何失败都**不**向上抛错：跳过本阶段、原样返回入参节点、附上 warning。
// 订阅渲染是同步链路，一个用户的脚本写错了不该让所有客户端的订阅全部失效。
func RunConversionScript(script string, nodes []model.ProxyNode) ScriptOutcome {
	src := strings.TrimSpace(script)
	if src == "" || len(nodes) == 0 {
		return ScriptOutcome{Nodes: nodes} // 没节点可转，跑脚本纯属浪费
	}

	prg, err := compileScript(src)
	if err != nil {
		return ScriptOutcome{Nodes: nodes, Warnings: []string{
			"脚本编译失败，本次未执行：" + scriptErrorMessage(err)}}
	}

	// 并发闸门：控制同时执行的 VM 实例数，防止多请求瞬时打满 CPU/内存
	select {
	case scriptSem <- struct{}{}:
		defer func() { <-scriptSem }()
	case <-time.After(scriptTimeout):
		return ScriptOutcome{Nodes: nodes, Warnings: []string{
			"脚本执行排队超时（并发受限），本次未执行"}}
	}

	vm := newScriptVM()
	sink := newConsoleSink(vm)

	// nodes 既作为全局变量也作为首参传入：两种写法都能用
	//   function convert(nodes) { ... }        ← 推荐，显式
	//   function convert() { return nodes... } ← 隐式用全局
	nodeArg := scriptNodes(nodes)
	if err := vm.Set("nodes", nodeArg); err != nil {
		return ScriptOutcome{Nodes: nodes, Warnings: []string{
			"脚本环境初始化失败，本次未执行：" + err.Error()}}
	}

	// 看门狗覆盖顶层执行与 convert 调用两段。
	// Stop 必须在返回前调用：残留的 timer 会在毫秒后对已结束的 VM 调
	// Interrupt——虽然不会崩，却让 VM 的后续行为难料。
	timer := time.AfterFunc(scriptTimeout, func() { vm.Interrupt(errScriptTimeout) })
	defer timer.Stop()

	if _, err := vm.RunProgram(prg); err != nil {
		return ScriptOutcome{Nodes: nodes, Logs: sink.logs, Warnings: []string{
			"脚本执行被中断或抛错，本次未执行：" + scriptErrorMessage(err)}}
	}

	fn, ok := goja.AssertFunction(vm.Get(scriptEntrypoint))
	if !ok {
		// 保存期已校验入口存在；走到这里说明脚本在顶层把自己删了，
		// 或者执行了 delete this.convert 之类的怪操作。按运行时错误处理。
		return ScriptOutcome{Nodes: nodes, Logs: sink.logs, Warnings: []string{
			"脚本未定义 " + scriptEntrypoint + "(nodes) 函数，本次未执行"}}
	}

	ret, err := fn(goja.Undefined(), vm.ToValue(nodeArg))
	if err != nil {
		return ScriptOutcome{Nodes: nodes, Logs: sink.logs, Warnings: []string{
			"脚本执行出错，本次未执行：" + scriptErrorMessage(err)}}
	}

	out, perr := parseScriptNodes(ret, nodes)
	if perr != nil {
		return ScriptOutcome{Nodes: nodes, Logs: sink.logs, Warnings: []string{
			"脚本返回值不合法，本次未执行：" + perr.Error()}}
	}

	return ScriptOutcome{Nodes: out, Logs: sink.logs}
}

// compileScript 带缓存的编译。
func compileScript(src string) (*goja.Program, error) {
	key := sha256.Sum256([]byte(src))
	cacheKey := hex.EncodeToString(key[:])
	if prg := scriptProgramCache.get(cacheKey); prg != nil {
		return prg, nil
	}
	prg, err := goja.Compile("conversion.js", src, false)
	if err != nil {
		return nil, err
	}
	scriptProgramCache.put(cacheKey, prg)
	return prg, nil
}

// scriptErrorMessage 把 goja 的错误收敛成用户能看懂的一行。
func scriptErrorMessage(err error) string {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		// Value() 返回的是 Interrupt 时传入的值；不是 error 时不能直接
		// 类型断言（会 panic），用安全断言。
		if e, ok := interrupted.Value().(error); ok && errors.Is(e, errScriptTimeout) {
			return "执行超过 2 秒上限（多为死循环），已被中断"
		}
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		// String() 带 "at conversion.js:行:列" 的位置信息，
		// 用户调试时最需要的正是它。
		return ex.String()
	}
	return err.Error()
}

// ---- 节点序列化：Go → JS ----

// scriptNodes 把节点集合转成脚本可见的对象数组。
//
// 每个节点暴露的字段是**刻意选定**的：
//
//	name / protocol / host / port / sourceName —— 转换的基本原料
//	tags[]       —— 从名称提取的标签（方括号片段 + 地区词）
//	regionCode   —— 地区码（HK/JP/US…），比名称匹配可靠
//	params{}     —— 协议参数（uuid/password/reality…）
//
// 不暴露 SourceID / RawLink 等内部字段：脚本不需要它们，暴露只会让用户
// 误以为可以依赖内部结构。
func scriptNodes(nodes []model.ProxyNode) []map[string]any {
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		params := make(map[string]any, len(n.Params))
		for k, v := range n.Params {
			params[k] = v
		}
		out = append(out, map[string]any{
			"name":       n.Name,
			"protocol":   strings.ToLower(n.Protocol),
			"host":       n.Host,
			"port":       n.Port,
			"sourceName": n.SourceName,
			"tags":       extractNodeTags(n.Name),
			"regionCode": detectRegionCode(n.Name),
			"params":     params,
		})
	}
	return out
}

// ---- 节点反序列化：JS → Go ----

// parseScriptNodes 校验并转换脚本返回值。
//
// 校验是**逐字段硬校验**而不是「尽量用」：结构非法的节点进入渲染后，
// 轻则被 nodeToClashProxy 静默跳过（用户看到节点莫名变少），重则让
// validateClashConfig 拒绝整份配置。在这里说清哪一项不对，用户才能改。
//
// SourceID / SourceOrder / RawLink 不经过脚本，按 host:port 从原始节点
// 恢复——它们是溯源与渲染的内部依据，不该由用户代码决定。
func parseScriptNodes(v goja.Value, original []model.ProxyNode) ([]model.ProxyNode, error) {
	if v == nil || goja.IsUndefined(v) {
		return nil, errors.New("返回值是 undefined，应为节点数组（return nodes; 或 return nodes.filter(...)）")
	}
	if goja.IsNull(v) {
		return nil, errors.New("返回值是 null，应为节点数组")
	}
	items, ok := exportSlice(v)
	if !ok {
		return nil, fmt.Errorf("返回值类型是 %s，应为节点数组", jsTypeName(v))
	}
	if len(items) > maxScriptReturnNodes {
		return nil, fmt.Errorf("脚本返回节点数量过多（%d 个，上限 %d），已被拦截", len(items), maxScriptReturnNodes)
	}

	// 原始节点索引：恢复内部字段用
	type originKey struct {
		host string
		port int
	}
	origin := make(map[originKey]model.ProxyNode, len(original))
	for _, n := range original {
		origin[originKey{strings.ToLower(n.Host), n.Port}] = n
	}

	out := make([]model.ProxyNode, 0, len(items))
	for i, item := range items {
		obj, ok := item.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("第 %d 个元素不是对象（应是 {name, protocol, host, port, ...}）", i+1)
		}

		name, err := requiredString(obj, "name", i+1)
		if err != nil {
			return nil, err
		}
		protocol, err := requiredString(obj, "protocol", i+1)
		if err != nil {
			return nil, err
		}
		host, err := requiredString(obj, "host", i+1)
		if err != nil {
			return nil, err
		}
		port, err := requiredPort(obj, i+1)
		if err != nil {
			return nil, err
		}

		n := model.ProxyNode{
			Name:     name,
			Protocol: strings.ToLower(strings.TrimSpace(protocol)),
			Host:     strings.TrimSpace(host),
			Port:     port,
		}
		if s, ok := obj["sourceName"].(string); ok && strings.TrimSpace(s) != "" {
			n.SourceName = s
		}
		// params 原样透传：渲染期会校验协议必需项（缺 uuid/password 的
		// 节点会被跳过并计入 skipped），比在这里替用户猜要可靠。
		if p, ok := obj["params"].(map[string]interface{}); ok {
			n.Params = make(map[string]string, len(p))
			for k, v := range p {
				n.Params[k] = fmt.Sprintf("%v", v)
			}
		}

		// 内部字段按 host:port 恢复。同 host:port 的不同协议节点会互相
		// 覆盖，取最后一个——这只影响溯源展示，不影响渲染产物。
		if o, found := origin[originKey{strings.ToLower(n.Host), n.Port}]; found {
			n.SourceID = o.SourceID
			n.SourceOrder = o.SourceOrder
			n.RawLink = o.RawLink
			if n.SourceName == "" {
				n.SourceName = o.SourceName
			}
		}

		out = append(out, n)
	}
	return out, nil
}

// exportSlice 把 goja 值导出为 []interface{}，兼容两种底层形态。
//
// 必须兼容的原因：`return nodes.filter(...)` 产出的是真正的 JS 数组，
// Export 得到 []interface{}；而 `return nodes`（原样返回入参）得到的是
// goja 对 Go 切片的包装，Export 返回的是原始的 []map[string]any。
// 只认前一种会把最常见的 `return nodes` 误判成「返回类型错误」——
// 于是用户只写了 console.log 调试、什么都没改，订阅却悄悄整个跳过了
// 脚本阶段。
func exportSlice(v goja.Value) (out []interface{}, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
			ok = false
		}
	}()
	exp := v.Export()
	if arr, ok := exp.([]interface{}); ok {
		return arr, true
	}
	rv := reflect.ValueOf(exp)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	out = make([]interface{}, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

func requiredString(obj map[string]interface{}, key string, index int) (string, error) {
	v, ok := obj[key]
	if !ok || v == nil {
		return "", fmt.Errorf("第 %d 个元素缺少字段 %s", index, key)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("第 %d 个元素的 %s 应是字符串，实际是 %v", index, key, v)
	}
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("第 %d 个元素的 %s 不能为空", index, key)
	}
	return s, nil
}

func requiredPort(obj map[string]interface{}, index int) (int, error) {
	v, ok := obj["port"]
	if !ok || v == nil {
		return 0, fmt.Errorf("第 %d 个元素缺少字段 port", index)
	}
	// goja 对「从 Go map 原样带入」的整数会保留 Go 的 int 类型，
	// 而对 JS 里算出来的数是 float64——两种都得认。
	switch pv := reflect.ValueOf(v); pv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n := int(pv.Int())
		if n < 1 || n > 65535 {
			return 0, fmt.Errorf("第 %d 个元素的 port 应是 1-65535 的整数，实际是 %d", index, n)
		}
		return n, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n := int(pv.Uint())
		if n < 1 || n > 65535 {
			return 0, fmt.Errorf("第 %d 个元素的 port 应是 1-65535 的整数，实际是 %d", index, n)
		}
		return n, nil
	case reflect.Float32, reflect.Float64:
		f := pv.Float()
		if f != float64(int(f)) || f < 1 || f > 65535 {
			return 0, fmt.Errorf("第 %d 个元素的 port 应是 1-65535 的整数，实际是 %v", index, v)
		}
		return int(f), nil
	default:
		return 0, fmt.Errorf("第 %d 个元素的 port 应是数字，实际是 %v", index, v)
	}
}

// ---- console ----

const (
	maxConsoleLines = 500
	maxConsoleBytes = 32 * 1024
)

// consoleSink 收集脚本的 console 输出。
//
// 用结构体而不是「闭包 + 返回切片」：后者有一个隐蔽的坑——切片按值返回，
// 闭包后续 append 改的是它自己捕获的那个变量，调用方拿到的 header 长度
// 永远是 0，于是「console 明明执行了却什么也没回显」。
//
// 设双上限（500 行 / 32KB）：失控的调试脚本（死循环内 console.log）不能
// 刷爆服务端日志、撑大管理端预览 JSON 响应体。
type consoleSink struct {
	logs       []string
	totalBytes int
	truncated  bool
}

func (s *consoleSink) record(call goja.FunctionCall) goja.Value {
	// Export 对极端结构（环、巨型对象）可能 panic——用户的调试代码
	// 什么都会写。兜住，别让一次 log 把整个执行炸掉。
	defer func() { _ = recover() }()
	if s.truncated {
		return goja.Undefined()
	}
	if len(s.logs) >= maxConsoleLines || s.totalBytes >= maxConsoleBytes {
		s.truncated = true
		s.logs = append(s.logs, "（后续 console 输出已截断）")
		return goja.Undefined()
	}
	parts := make([]string, 0, len(call.Arguments))
	for _, a := range call.Arguments {
		parts = append(parts, consoleArgString(a))
	}
	line := strings.Join(parts, " ")
	s.totalBytes += len(line)
	s.logs = append(s.logs, line)
	return goja.Undefined()
}

// newConsoleSink 注入 console.log/warn/error/info/debug，输出收集到 sink 回显。
//
// 为什么值得做：脚本是用户自己写的，第一次几乎必然不符合预期。没有输出
// 的话，用户只能靠「订阅怎么又少了几个节点」反推，调试成本极高。
func newConsoleSink(vm *goja.Runtime) *consoleSink {
	sink := &consoleSink{logs: []string{}}
	c := vm.NewObject()
	for _, name := range []string{"log", "warn", "error", "info", "debug"} {
		_ = c.Set(name, sink.record)
	}
	_ = vm.Set("console", c)
	return sink
}

var (
	// maskJSONCredentialsRegex 掩码 JSON 对象里的凭据键值：{"uuid": "...", "password": "..."}
	maskJSONCredentialsRegex = regexp.MustCompile(`(?i)("(?:uuid|password|pbk|sid|method)"\s*:\s*)"(?:[^"\\]|\\.)*"`)
	// maskKVCredentialsRegex 掩码键值对或 URL 参数里的凭据：uuid=..., password: ...
	maskKVCredentialsRegex = regexp.MustCompile(`(?i)(\b(?:uuid|password|pbk|sid|method)\s*[=:]\s*)[^\s,;'"&}]+`)
)

func maskCredentials(s string) string {
	s = maskJSONCredentialsRegex.ReplaceAllString(s, `$1"***"`)
	s = maskKVCredentialsRegex.ReplaceAllString(s, `$1***`)
	return s
}

// consoleArgString 把单个参数转成可读文本，并自动脱敏已知凭据字段。
func consoleArgString(v goja.Value) (res string) {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	defer func() {
		if r := recover(); r != nil {
			res = maskCredentials(v.String())
		}
	}()
	// 对象/数组走 JSON，失败再退回通用形式
	switch reflect.ValueOf(v.Export()).Kind() {
	case reflect.Map, reflect.Slice, reflect.Array:
		if b, err := json.Marshal(v.Export()); err == nil {
			return maskCredentials(string(b))
		}
	}
	return maskCredentials(v.String())
}

// jsTypeName 返回给用户看的类型名。
func jsTypeName(v goja.Value) (name string) {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	defer func() {
		if r := recover(); r != nil {
			name = "未知类型"
		}
	}()
	switch reflect.ValueOf(v.Export()).Kind() {
	case reflect.Map:
		return "对象"
	case reflect.Slice, reflect.Array:
		return "数组"
	default:
		return "标量 " + v.String()
	}
}

// ---- 标签提取 ----

// extractNodeTags 从节点名提取标签。
//
// 只认两种来源，都是订阅命名的常见约定：
//
//	[...] 【...】 方括号包裹的片段 —— 机场最常用的分组标记
//	地区词         命中 regionKeywords 的原文（香港/JP/东京…）
//
// 不做「按空格切词」这类激进提取：那会把 "01" "Premium" 也变成标签，
// 标签一多就等于没有标签。上限 8 个，防异常名称撑爆数组。
func extractNodeTags(name string) []string {
	if name == "" {
		return nil
	}
	var tags []string
	seen := make(map[string]struct{})

	add := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return
		}
		if len([]rune(tag)) > 24 {
			tag = string([]rune(tag)[:24]) // 超长标签多是误捕获，截断保可读
		}
		key := strings.ToLower(tag)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		tags = append(tags, tag)
	}

	for _, seg := range splitBracketSegments(name) {
		add(seg)
	}
	for _, kw := range matchedRegionKeywords(name) {
		add(kw)
	}

	if len(tags) > maxNodeTags {
		tags = tags[:maxNodeTags]
	}
	return tags
}

// maxNodeTags 单节点标签数上限。
const maxNodeTags = 8

// isEmojiFlag 判断字符串是否包含国旗 Emoji（区域指示符号 U+1F1E6 ~ U+1F1FF）
func isEmojiFlag(s string) bool {
	for _, r := range s {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			return true
		}
	}
	return false
}

// matchedRegionKeywords 返回名称中命中的地区词原文。
//
// 匹配规则与 detectRegion **完全一致**：中文全称做包含匹配，ASCII 缩写做
// 整词或「缩写+数字」（hk01）匹配。两边必须同规则——否则脚本里按 tags
// 判断地区的结论会和 {region} 占位符打架，用户无从判断该信哪个。
func matchedRegionKeywords(name string) []string {
	if name == "" {
		return nil
	}
	lower := strings.ToLower(name)
	toks := tokenize(lower)
	var out []string
	for _, r := range regionKeywords {
		if isEmojiFlag(r.keyword) {
			continue // 国旗 Emoji 用于地区推断，不作为文本标签输出
		}
		if isASCII(r.keyword) {
			hit := false
			for _, tok := range toks {
				if tok == r.keyword || isCodeWithNumber(tok, r.keyword) {
					hit = true
					break
				}
			}
			if hit {
				out = append(out, r.keyword)
			}
			continue
		}
		if strings.Contains(name, r.keyword) {
			out = append(out, r.keyword)
		}
	}
	return out
}

// splitBracketSegments 提取 [...] 与 【...】 内的片段。
func splitBracketSegments(s string) []string {
	var out []string
	var buf strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '[', '【':
			depth++
			buf.Reset()
		case ']', '】':
			if depth > 0 {
				depth--
				if depth == 0 {
					out = append(out, buf.String())
					buf.Reset()
				} else {
					buf.WriteRune(r) // 嵌套括号，保留内层待最外层闭合
				}
			}
		default:
			if depth > 0 {
				buf.WriteRune(r)
			}
		}
	}
	return out
}
