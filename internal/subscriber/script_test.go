package subscriber

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"

	"qy-xray/internal/model"
)

// ============================================================
// 自定义脚本阶段测试
//
// 覆盖三类验收项：
//   - 死循环被 2s 中断
//   - 返回垃圾被拒
//   - console 可回显
// 外加正常转换、保存期校验、标签提取等基础路径。
// ============================================================

func scriptTestNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01", Host: "hk01.example.com", Port: 443,
			SourceName: "机场A", SourceID: "src-a", SourceOrder: 0,
			Params: map[string]string{"uuid": "uuid-hk", "security": "reality"}},
		{Protocol: "vmess", Name: "🇯🇵 日本 02", Host: "jp01.example.com", Port: 80,
			SourceName: "机场A", SourceID: "src-a", SourceOrder: 0,
			Params: map[string]string{"uuid": "uuid-jp"}},
		{Protocol: "trojan", Name: "🇺🇸 美国 03", Host: "us01.example.com", Port: 8443,
			SourceName: "机场B", SourceID: "src-b", SourceOrder: 1,
			Params: map[string]string{"password": "pw-us"}},
	}
}

// ---- 正常路径 ----

func TestScriptFiltersByRegion(t *testing.T) {
	nodes := scriptTestNodes()
	out := RunConversionScript(`
function convert(nodes) {
  return nodes.filter(n => n.regionCode === 'HK');
}`, nodes)

	if len(out.Nodes) != 1 || out.Nodes[0].Name != "🇭🇰 香港 01" {
		t.Fatalf("按地区过滤失败: %+v", out.Nodes)
	}
	if len(out.Warnings) != 0 {
		t.Fatalf("正常执行不应有告警: %v", out.Warnings)
	}
	// 内部字段（不经过脚本）必须按 host:port 恢复，否则溯源展示会丢
	if out.Nodes[0].SourceID != "src-a" || out.Nodes[0].SourceName != "机场A" {
		t.Fatalf("内部字段未恢复: %+v", out.Nodes[0])
	}
	// params 是协议必需项，必须原样带到渲染期
	if out.Nodes[0].Params["uuid"] != "uuid-hk" {
		t.Fatalf("params 丢失: %+v", out.Nodes[0].Params)
	}
}

func TestScriptRenamesNodes(t *testing.T) {
	nodes := scriptTestNodes()
	out := RunConversionScript(`
function convert(nodes) {
  return nodes.map(n => {
    n.name = '[' + n.protocol.toUpperCase() + '] ' + n.name;
    return n;
  });
}`, nodes)

	if len(out.Nodes) != 3 {
		t.Fatalf("节点数不应变化: %d", len(out.Nodes))
	}
	if !strings.HasPrefix(out.Nodes[0].Name, "[VLESS]") {
		t.Fatalf("脚本改写名称未生效: %q", out.Nodes[0].Name)
	}
}

func TestScriptSeesTagsAndParams(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "[Premium] 香港 01", Host: "hk.example.com", Port: 443,
			Params: map[string]string{"uuid": "u1"}},
	}
	out := RunConversionScript(`
function convert(nodes) {
  const n = nodes[0];
  console.log('tags=' + JSON.stringify(n.tags), 'region=' + n.regionCode, 'uuid_len=' + n.params.uuid.length);
  n.name = n.name + ' uuid=' + n.params.uuid;
  return nodes;
}`, nodes)

	if len(out.Nodes) != 1 {
		t.Fatalf("节点被误改: %+v", out.Nodes)
	}
	if !strings.Contains(out.Nodes[0].Name, "uuid=u1") {
		t.Fatalf("params 未暴露给脚本: %q", out.Nodes[0].Name)
	}
	joined := strings.Join(out.Logs, "\n")
	if !strings.Contains(joined, "Premium") {
		t.Fatalf("标签未暴露给脚本: %q", joined)
	}
	if !strings.Contains(joined, "region=HK") {
		t.Fatalf("regionCode 未暴露给脚本: %q", joined)
	}
	if !strings.Contains(joined, "uuid_len=2") {
		t.Fatalf("params 长度未暴露给脚本: %q", joined)
	}
}

func TestScriptEmptyInputSkipsExecution(t *testing.T) {
	out := RunConversionScript(`function convert(nodes){ throw new Error('不该被执行') }`, nil)
	if len(out.Nodes) != 0 || len(out.Warnings) != 0 {
		t.Fatalf("空输入应直接返回: %+v", out)
	}
}

func TestScriptEmptySourceIsNoop(t *testing.T) {
	nodes := scriptTestNodes()
	out := RunConversionScript("   ", nodes)
	if len(out.Nodes) != 3 || len(out.Warnings) != 0 {
		t.Fatalf("空脚本应原样返回: %+v", out)
	}
}

// ---- 验收项 1：死循环被 2s 中断 ----

func TestScriptInfiniteLoopInterrupted(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过 2 秒超时用例")
	}
	nodes := scriptTestNodes()
	start := time.Now()
	out := RunConversionScript(`
function convert(nodes) {
  while (true) {}
  return nodes;
}`, nodes)
	elapsed := time.Since(start)

	if len(out.Warnings) == 0 {
		t.Fatal("死循环应产生告警")
	}
	if !strings.Contains(out.Warnings[0], "2 秒") {
		t.Fatalf("告警应说明超时上限: %q", out.Warnings[0])
	}
	// 被跳过时必须原样返回节点，不能让订阅变空
	if len(out.Nodes) != 3 {
		t.Fatalf("超时应跳过并原样返回, got %d 个节点", len(out.Nodes))
	}
	// 中断必须及时：留出编译与 setup 的余量，但不该等更久
	if elapsed > 5*time.Second {
		t.Fatalf("中断耗时 %v，远超 2 秒上限", elapsed)
	}
}

func TestScriptTopLevelInfiniteLoopInterrupted(t *testing.T) {
	// 死循环写在 convert 外面：执行顶层时就该被砍断
	if testing.Short() {
		t.Skip("跳过 2 秒超时用例")
	}
	nodes := scriptTestNodes()
	out := RunConversionScript(`
while (true) {}
function convert(nodes) { return nodes; }`, nodes)

	if len(out.Warnings) == 0 || !strings.Contains(out.Warnings[0], "2 秒") {
		t.Fatalf("顶层死循环应被中断并告警: %v", out.Warnings)
	}
	if len(out.Nodes) != 3 {
		t.Fatalf("超时应跳过并原样返回, got %d", len(out.Nodes))
	}
}

// ---- 验收项 2：返回垃圾被拒 ----

func TestScriptRejectsGarbageReturns(t *testing.T) {
	cases := []struct {
		name   string
		script string
		wantIn string // 告警中应出现的片段
	}{
		{"无返回", "function convert(nodes) { nodes.length; }", "undefined"},
		{"返回 null", "function convert(nodes) { return null; }", "null"},
		{"返回数字", "function convert(nodes) { return 42; }", "节点数组"},
		{"返回字符串", "function convert(nodes) { return '香港'; }", "节点数组"},
		{"返回对象", "function convert(nodes) { return {a: 1}; }", "节点数组"},
		{"数组元素非对象", "function convert(nodes) { return ['香港', '日本']; }", "不是对象"},
		{"缺 name", `function convert(nodes) { return [{protocol:'vless',host:'a.com',port:443}]; }`, "name"},
		{"name 非字符串", `function convert(nodes) { return [{name:123,protocol:'vless',host:'a.com',port:443}]; }`, "name"},
		{"port 越界", `function convert(nodes) { return [{name:'x',protocol:'vless',host:'a.com',port:99999}]; }`, "port"},
		{"port 非整数", `function convert(nodes) { return [{name:'x',protocol:'vless',host:'a.com',port:44.3}]; }`, "port"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := RunConversionScript(c.script, scriptTestNodes())
			if len(out.Warnings) == 0 {
				t.Fatalf("应拒绝非法返回值: %s", c.script)
			}
			if !strings.Contains(out.Warnings[0], c.wantIn) {
				t.Fatalf("告警应说明 %q，实际: %q", c.wantIn, out.Warnings[0])
			}
			// 关键不变式：拒绝后必须原样返回，订阅不能变空
			if len(out.Nodes) != 3 {
				t.Fatalf("拒绝后应原样返回 3 个节点, got %d", len(out.Nodes))
			}
		})
	}
}

func TestScriptRuntimeErrorSkipped(t *testing.T) {
	out := RunConversionScript(`
function convert(nodes) {
  return nodes.map(n => n.missing.deep);
}`, scriptTestNodes())

	if len(out.Warnings) == 0 {
		t.Fatal("运行时抛错应产生告警")
	}
	if len(out.Nodes) != 3 {
		t.Fatalf("抛错后应原样返回, got %d", len(out.Nodes))
	}
}

func TestScriptMissingEntrypoint(t *testing.T) {
	out := RunConversionScript(`
function transform(nodes) { return nodes; }`, scriptTestNodes())

	if len(out.Warnings) == 0 || !strings.Contains(out.Warnings[0], "convert") {
		t.Fatalf("缺入口函数应告警并提示 convert: %v", out.Warnings)
	}
	if len(out.Nodes) != 3 {
		t.Fatalf("缺入口应原样返回, got %d", len(out.Nodes))
	}
}

// ---- 验收项 3：console 可回显 ----

func TestScriptConsoleEchoed(t *testing.T) {
	out := RunConversionScript(`
function convert(nodes) {
  console.log('开始处理', nodes.length, '个节点');
  console.warn('这是警告');
  const kept = nodes.filter(n => n.port === 443);
  console.error('过滤后剩', kept.length, '个');
  return kept;
}`, scriptTestNodes())

	if len(out.Nodes) != 1 {
		t.Fatalf("过滤逻辑应生效: %d", len(out.Nodes))
	}
	if len(out.Logs) != 3 {
		t.Fatalf("三条 console 输出都应回显: %v", out.Logs)
	}
	if !strings.Contains(out.Logs[0], "开始处理 3 个节点") {
		t.Fatalf("多参数拼接错误: %q", out.Logs[0])
	}
	if !strings.Contains(out.Logs[2], "过滤后剩 1 个") {
		t.Fatalf("console.error 也应回显: %q", out.Logs[2])
	}
}

func TestScriptConsoleSurvivesBadArgs(t *testing.T) {
	// 环引用与极端参数不能让 log 把执行炸掉
	out := RunConversionScript(`
function convert(nodes) {
  const cyclic = {}; cyclic.self = cyclic;
  console.log(cyclic);
  console.log(undefined, null, {a: [1, 2]});
  return nodes;
}`, scriptTestNodes())

	if len(out.Warnings) != 0 {
		t.Fatalf("异常参数不应导致失败: %v", out.Warnings)
	}
	if len(out.Logs) != 2 {
		t.Fatalf("两条 log 都应回显: %v", out.Logs)
	}
}

func TestScriptConsoleLogsFlowToWarnings(t *testing.T) {
	// 管道层把 console 输出并入告警，管理端预览才看得到
	nodes := scriptTestNodes()
	rule := &model.ConversionRule{
		DedupBy: model.DedupByFullLink,
		Script:  `function convert(nodes) { console.log('调试信息'); return nodes; }`,
	}
	out, warnings := ApplyRulesWithWarnings(nodes, []*model.ConversionRule{rule}, "")

	if len(out) != 3 {
		t.Fatalf("节点数不应变化: %d", len(out))
	}
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "脚本输出：调试信息") {
			found = true
		}
	}
	if !found {
		t.Fatalf("console 输出应经管道进入告警: %v", warnings)
	}
}

// ---- 保存期校验 ----

func TestCompileConversionScript(t *testing.T) {
	cases := []struct {
		name    string
		script  string
		wantErr bool
		errIn   string
	}{
		{"空脚本合法", "", false, ""},
		{"合法脚本", "function convert(nodes) { return nodes; }", false, ""},
		{"箭头函数合法", "const convert = (nodes) => nodes;", false, ""},
		{"语法错误", "function convert(nodes) { return ", true, "语法错误"},
		{"缺入口函数", "function transform(nodes) { return nodes; }", true, "convert"},
		{"入口非常量函数", "function convert(nodes) { return nodes; }\nvar x = 1;", false, ""},
		{"顶层抛错", "throw new Error('x');\nfunction convert(nodes){return nodes;}", true, "顶层"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CompileConversionScript(c.script)
			if c.wantErr && err == nil {
				t.Fatalf("应拒绝: %q", c.script)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("应放行 %q，却报错: %v", c.script, err)
			}
			if c.wantErr && !strings.Contains(err.Error(), c.errIn) {
				t.Fatalf("错误信息应含 %q: %v", c.errIn, err)
			}
		})
	}
}

func TestCompileConversionScriptSizeLimit(t *testing.T) {
	huge := "function convert(nodes) { return nodes; }\n// " + strings.Repeat("x", maxScriptSize)
	if err := CompileConversionScript(huge); err == nil {
		t.Fatal("超长脚本应被拒绝")
	} else if !strings.Contains(err.Error(), "过长") {
		t.Fatalf("错误信息应说明长度上限: %v", err)
	}
}

// ---- 标签提取 ----

func TestExtractNodeTags(t *testing.T) {
	cases := []struct {
		name string
		want []string
	}{
		{"[Premium] 香港 01", []string{"Premium", "香港"}},
		{"【精品】🇯🇵日本 02", []string{"精品", "日本"}},
		{"US-Los Angeles 03", []string{"us"}},
		{" plain ", nil},
		{"", nil},
		{"[a][b] x", []string{"a", "b"}},
	}
	for _, c := range cases {
		got := extractNodeTags(c.name)
		if len(got) != len(c.want) {
			t.Fatalf("extractNodeTags(%q) = %v, want %v", c.name, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("extractNodeTags(%q)[%d] = %q, want %q", c.name, i, got[i], c.want[i])
			}
		}
	}
}

func TestExtractNodeTagsDedup(t *testing.T) {
	// 同一标签重复出现（大小写不同）只保留一个
	got := extractNodeTags("[HK] [hk] 香港 HK")
	want := []string{"HK", "香港"}
	if len(got) != len(want) {
		t.Fatalf("去重失败: %v", got)
	}
}

func TestExtractNodeTagsCaps(t *testing.T) {
	name := strings.Repeat("[tag]", 20)
	got := extractNodeTags(name)
	if len(got) > maxNodeTags {
		t.Fatalf("标签数应被限制在 %d，实际 %d", maxNodeTags, len(got))
	}
}

// ---- 管道集成 ----

func TestApplyRulesWithScriptStage(t *testing.T) {
	nodes := scriptTestNodes()
	rule := &model.ConversionRule{
		DedupBy: model.DedupByFullLink,
		// 内置阶段（协议过滤）先跑，脚本看到的是它的产出
		Protocols: "vless,trojan",
		Script: `
function convert(nodes) {
  return nodes.filter(n => n.host.indexOf('hk') === 0);
}`,
	}
	out, warnings := ApplyRulesWithWarnings(nodes, []*model.ConversionRule{rule}, "")

	if len(warnings) != 0 {
		t.Fatalf("正常脚本不应有告警: %v", warnings)
	}
	if len(out) != 1 || out[0].Host != "hk01.example.com" {
		t.Fatalf("脚本应在内置阶段之后执行: %+v", out)
	}
}

func TestApplyRulesScriptWarningsSurfaced(t *testing.T) {
	nodes := scriptTestNodes()
	rule := &model.ConversionRule{
		DedupBy: model.DedupByFullLink,
		Script:  "function convert(nodes) { return '垃圾'; }",
	}
	out, warnings := ApplyRulesWithWarnings(nodes, []*model.ConversionRule{rule}, "")

	if len(warnings) == 0 {
		t.Fatal("脚本告警必须经管道传出")
	}
	if len(out) != 3 {
		t.Fatalf("告警时节点应原样保留: %d", len(out))
	}
}

func TestScriptReturnNodesLimit(t *testing.T) {
	nodes := scriptTestNodes()
	out := RunConversionScript(`
function convert(nodes) {
  const arr = [];
  for (let i = 0; i < 10001; i++) {
    arr.push({name: 'n' + i, protocol: 'vless', host: '1.1.1.1', port: 443});
  }
  return arr;
}`, nodes)

	if len(out.Warnings) == 0 {
		t.Fatalf("超限节点数组应产生告警")
	}
	if !strings.Contains(out.Warnings[0], "脚本返回节点数量过多") {
		t.Fatalf("告警文案不符合预期: %v", out.Warnings)
	}
	if len(out.Nodes) != len(nodes) {
		t.Fatalf("超限时应原样返回入参节点: got %d want %d", len(out.Nodes), len(nodes))
	}
}

func TestScriptConsoleOutputTruncated(t *testing.T) {
	nodes := scriptTestNodes()
	out := RunConversionScript(`
function convert(nodes) {
  for (let i = 0; i < 600; i++) {
    console.log("log message " + i);
  }
  return nodes;
}`, nodes)

	if len(out.Logs) != maxConsoleLines+1 {
		t.Fatalf("日志行数应为 %d 行（500 行日志 + 1 行截断提示），实际 %d 行", maxConsoleLines+1, len(out.Logs))
	}
	lastLog := out.Logs[len(out.Logs)-1]
	if !strings.Contains(lastLog, "已截断") {
		t.Fatalf("最后一行应包含截断提示，实际为 %q", lastLog)
	}
}

func TestScriptProgramCacheBounded(t *testing.T) {
	cache := &programCache{}
	for i := 0; i < 150; i++ {
		key := fmt.Sprintf("key-%d", i)
		prg, err := goja.Compile("test.js", fmt.Sprintf("var x = %d;", i), false)
		if err != nil {
			t.Fatalf("compile failed: %v", err)
		}
		cache.put(key, prg)
	}
	cache.mu.RLock()
	count := len(cache.entries)
	orderLen := len(cache.order)
	cache.mu.RUnlock()

	if count != maxProgramCacheEntries {
		t.Fatalf("缓存项数应被限制为 %d，实际 %d", maxProgramCacheEntries, count)
	}
	if orderLen != maxProgramCacheEntries {
		t.Fatalf("队列长度应为 %d，实际 %d", maxProgramCacheEntries, orderLen)
	}
	// 最早的 key-0 应该已经被逐出
	if cache.get("key-0") != nil {
		t.Fatalf("key-0 应当已被逐出")
	}
	// 最新的 key-149 应该存在
	if cache.get("key-149") == nil {
		t.Fatalf("key-149 应当存在于缓存中")
	}
}

// TestScriptDeterminism 验证 Math.random() 与 Date.now() 在多次执行中的确定性产出。
func TestScriptDeterminism(t *testing.T) {
	script := `
function convert(nodes) {
  var rand = Math.random();
  var now = Date.now();
  return nodes.map(n => {
    n.name = n.name + "-" + rand + "-" + now;
    return n;
  });
}`
	nodes := scriptTestNodes()
	res1 := RunConversionScript(script, nodes)
	res2 := RunConversionScript(script, nodes)
	res3 := RunConversionScript(script, nodes)

	if len(res1.Nodes) == 0 || len(res2.Nodes) == 0 || len(res3.Nodes) == 0 {
		t.Fatal("执行结果不应为空")
	}
	name1 := res1.Nodes[0].Name
	name2 := res2.Nodes[0].Name
	name3 := res3.Nodes[0].Name

	if name1 != name2 || name2 != name3 {
		t.Fatalf("多次执行产出不一致（破坏缓存确定性）: %q vs %q vs %q", name1, name2, name3)
	}
}

// TestScriptConsoleMasksCredentials 验证 console.log 中输出凭据时自动进行脱敏。
func TestScriptConsoleMasksCredentials(t *testing.T) {
	script := `
function convert(nodes) {
  console.log(JSON.stringify(nodes));
  console.log("direct: uuid=" + nodes[0].params.uuid + " password=" + nodes[2].params.password);
  return nodes;
}`
	nodes := scriptTestNodes()
	res := RunConversionScript(script, nodes)
	if len(res.Logs) != 2 {
		t.Fatalf("预期 2 条日志，实际 %d", len(res.Logs))
	}
	for i, logLine := range res.Logs {
		if strings.Contains(logLine, "uuid-hk") || strings.Contains(logLine, "uuid-jp") || strings.Contains(logLine, "pw-us") {
			t.Errorf("第 %d 条日志泄漏了原始凭据: %s", i+1, logLine)
		}
		if !strings.Contains(logLine, "***") {
			t.Errorf("第 %d 条日志未包含掩码标记 ***: %s", i+1, logLine)
		}
	}
}

// TestScriptMaxCallStackSize 验证死递归/深调用栈被 SetMaxCallStackSize 限制。
func TestScriptMaxCallStackSize(t *testing.T) {
	script := `
function rec(n) {
  return rec(n + 1);
}
function convert(nodes) {
  rec(0);
  return nodes;
}`
	nodes := scriptTestNodes()
	res := RunConversionScript(script, nodes)
	if len(res.Warnings) == 0 {
		t.Fatal("深递归调用应产生警告或被终止")
	}
	warn := res.Warnings[0]
	// goja 会抛出 stack overflow 或者被 2s 看门狗打断
	if !strings.Contains(warn, "stack") && !strings.Contains(warn, "中断") && !strings.Contains(warn, "出错") {
		t.Errorf("未按预期拦截深递归: %s", warn)
	}
}
