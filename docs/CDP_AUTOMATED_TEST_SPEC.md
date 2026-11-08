# QY-DASH 自动化端到端测试用例规范 (基于 CDP 与扩展模式)

> **文档版本**：v2.2.40 (与生产环境严密对齐)  
> **适用目标**：QY-DASH 控制台系统 (Web 前端 + 后端 API + 订阅接口)  
> **执行驱动模式**：
> 1. **CDP 直连模式** (Chrome DevTools Protocol: `Page.*` / `Runtime.*` / `Network.*`)
> 2. **浏览器扩展自动化模式** (WorkBuddy 内置浏览器驱动 / Chrome 自动化连接扩展)  
> **测试环境基准**：`http://127.0.0.1:2026` (默认管理员账号: `admin` / 密码: `admin123`)

---

## 目录 (Table of Contents)

- [1. 概述与执行架构](#1-概述与执行架构)
  - [1.1 驱动模型：CDP 直连 vs 扩展自动化](#11-驱动模型cdp-直连-vs-扩展自动化)
  - [1.2 系统核心常数与存储契约 (v2.2.40 对齐)](#12-系统核心常数与存储契约-v2240-对齐)
  - [1.3 原生 window.confirm 破坏性操作的跨环境解法](#13-原生-windowconfirm-破坏性操作的跨环境解法)
  - [1.4 订阅接口令牌桶限流规范 (防止 429)](#14-订阅接口令牌桶限流规范-防止-429)
  - [1.5 SSRF 严格防护网段与夹具规则](#15-ssrf-严格防护网段与夹具规则)
  - [1.6 Chrome 扩展调试冲突 (Debugger Attach Conflict) 排查](#16-chrome-扩展调试冲突-debugger-attach-conflict-排查)
- [2. 表单输入与组件定位标准规范](#2-表单输入与组件定位标准规范)
  - [2.1 登录表单定位 (带 ID 与 Name)](#21-登录表单定位-带-id-与-name)
  - [2.2 滚动容器内的受控控件穿透定位](#22-滚动容器内的受控控件穿透定位)
  - [2.3 原生 `<select>` 与受控组件的通用赋值函数](#23-原生-select-与受控组件的通用赋值函数)
- [3. 基础功能验证测试套件 (Atomic Suites)](#3-基础功能验证测试套件-atomic-suites)
  - [TS-01: 认证鉴权与会话生命周期 (Authentication)](#ts-01-认证鉴权与会话生命周期-authentication)
  - [TS-02: 主机监控与探针实时流 (Servers & Real-Time Monitoring)](#ts-02-主机监控与探针实时流-servers--real-time-monitoring)
  - [TS-03: 扩展集成与告警系统 (Integrations & Notifications)](#ts-03-扩展集成与告警系统-integrations--notifications)
  - [TS-04: 订阅源接入与维护 (Subscription Sources)](#ts-04-订阅源接入与维护-subscription-sources)
  - [TS-05: 节点转换与清洗规则 (Conversion Rules)](#ts-05-节点转换与清洗规则-conversion-rules)
  - [TS-06: 策略组与分流方案 (Routing Profiles)](#ts-06-策略组与分流方案-routing-profiles)
  - [TS-07: 统一节点池管理与诊断 (Nodes Pool Management)](#ts-07-统一节点池管理与诊断-nodes-pool-management)
  - [TS-08: 订阅输出与流量配额管控 (Output & Traffic Metering)](#ts-08-订阅输出与流量配额管控-output--traffic-metering)
  - [TS-09: 订阅接口网络层与协议头验证 (Public Subscription Endpoint)](#ts-09-订阅接口网络层与协议头验证-public-subscription-endpoint)
  - [TS-10: 订阅配置全量导入导出与容灾 (Bundle Import & Export)](#ts-10-订阅配置全量导入导出与容灾-bundle-import--export)
- [4. 真实用户操作的自包含端到端业务场景测试用例 (Self-Contained E2E Journeys)](#4-真实用户操作的自包含端到端业务场景测试用例-self-contained-e2e-journeys)
  - [SCENARIO-01: [客户订阅全生命周期运营] 开户 -> 10GB配额 -> 多端同步 -> 流量耗尽熔断403 -> 提示节点降级 -> 充值清零 -> Token轮转](#scenario-01-客户订阅全生命周期运营-开户---10gb配额---多端同步---流量耗尽熔断403---提示节点降级---充值清零---token轮转)
  - [SCENARIO-02: [全生态多客户端格式自适应] 默认 clash_meta 输出 -> Clash YAML / Sing-box JSON / 显式 /singbox 后缀覆盖](#scenario-02-全生态多客户端格式自适应-默认-clash_meta-输出---clash-yaml--sing-box-json--显式-singbox-后缀覆盖)
  - [SCENARIO-03: [节点清洗与转换管线校验] 规则参数配置 (正则/去重) -> 管道校验与空源容灾隔离](#scenario-03-节点清洗与转换管线校验-规则参数配置-正则去重---管道校验与空源容灾隔离)
  - [SCENARIO-04: [分层策略组与快捷分流] 策略组嵌套配置 -> 快捷插入国内直连 -> 语法校验 -> 即时保存](#scenario-04-分层策略组与快捷分流-策略组嵌套配置---快捷插入国内直连---语法校验---即时保存)
  - [SCENARIO-05: [规则与方案全量备份与无损迁移恢复] 导出全量 rules 与 profiles -> 清空配置 -> 导入还原 -> 规则链与策略组 100% 完整复原](#scenario-05-规则与方案全量备份与无损迁移恢复-导出全量-rules-与-profiles---清空配置---导入还原---规则链与策略组-100-完整复原)
  - [SCENARIO-06: [探针监控矩阵与网络端口测试] 视图切换持久化 -> 概览指标统计 -> 真实 TCP 80/443 连通性测试](#scenario-06-探针监控矩阵与网络端口测试-视图切换持久化---概览指标统计---真实-tcp-80443-连通性测试)
- [5. Agent 自动化驱动脚本参考实现 (支持 CDP 与 Extension 双模式)](#5-agent-自动化驱动脚本参考实现-支持-cdp-与-extension-双模式)
- [6. 评审与维护规范](#6-评审与维护规范)

---

## 1. 概述与执行架构

### 1.1 驱动模型：CDP 直连 vs 扩展自动化
在自动化测试执行中，Agent 可能使用两种不同的浏览器交互模式：
1. **CDP 直连模式** (Puppeteer / Playwright / 原生 WebSocket)：
   - 具备协议级调试权限，可通过 `Page.javascriptDialogOpening` 监听并处理 `window.confirm`。
   - 可通过 `Network.enable` 拦截与提取 HTTP 自定义响应头。
2. **浏览器扩展自动化模式** (Chrome 扩展驱动 / WorkBuddy 内置浏览器驱动)：
   - 模拟用户真实点击与 DOM 操作，但扩展沙箱通常**无法直接拦截原生 `window.confirm`**，且对原生 `<select>` 控件需通过 DOM 属性赋值并派发 `change` 事件。
   - 此时针对确认弹窗，必须注入 Page 脚本进行 Hook，或者破坏性清理操作降级为已鉴权的 HTTP API 请求完成。

### 1.2 系统核心常数与存储契约 (v2.2.40 对齐)
测试用例中所有路径、存储 Key 与报文断言必须严格对齐系统真实实现：
- **Base URL**：`http://127.0.0.1:2026`
- **默认用户**：`admin` / `admin123`
- **LocalStorage 令牌 Key**：`qy_token`（非 `auth_token`）
- **LocalStorage 偏好 Key**：`qy_theme` (`light` / `dark`), `qy_view_mode` (`grid` / `table`)
- **API 基础前缀**：所有业务接口统一位于 `/api/v1/...`
  - 认证：`/api/v1/auth/login`、`/api/v1/auth/status`、`/api/v1/auth/logout`
  - 订阅源：`/api/v1/subscriptions/sources`
  - 转换规则：`/api/v1/subscriptions/rules`
  - 分流方案：`/api/v1/subscriptions/profiles`
  - 输出订阅：`/api/v1/subscriptions/outputs`
  - 节点列表：`/api/v1/subscriptions/nodes`
  - 导入导出：`/api/v1/subscriptions/import`、`/api/v1/subscriptions/export`
  - 端口连通性检查：`/api/v1/network/connectivity-check`
- **公开订阅链接**：`/sub/:token`
  - **Token 长度**：**64 位十六进制小写字符串**（`[a-f0-9]{64}`，由 32 字节随机数 Hex 编码生成）。
- **流量配额 API 字段名**：
  - `over_quota_action`: `"block"` (严格阻断) 或 `"notice"` (提示节点)
  - `traffic_limit_bytes`: 字节整数（10GB = `10737418240`）
  - `traffic_used_bytes`: 字节整数
  - `traffic_expire_at`: ISO 时间字符串（如 `2026-12-31T23:59:59Z`）
  - `traffic_reset_day`: 1～28 整数（0 表示不重置）
- **输出格式选项 (`format`)**：
  - 输出格式仅支持：`clash_meta`、`clash`、`singbox`、`shoes`、`v2ray`（注：`auto` 仅为源上游识别格式，输出不支持）。
- **客户端协议响应头规范**：
  - Clash / Clash Meta：`Content-Type: text/plain; charset=utf-8`，附带 `Content-Disposition: inline; filename*=UTF-8''<NAME>.yaml`
  - Sing-box：`Content-Type: application/json`
  - 流量与到期头：`Subscription-Userinfo: upload=0; download=<USED>; total=<LIMIT>; expire=<TIMESTAMP>`
  - 超额阻断：HTTP 403 Forbidden，响应体为 JSON `{"error": "订阅流量已耗尽 (Subscription Limit Exceeded)"}`
  - 到期阻断：HTTP 403 Forbidden，响应体为 JSON `{"error": "订阅已到期 (Subscription Limit Exceeded)"}`
  - 提示节点：HTTP 200 OK，包含名称为 `⚠️ 订阅流量已耗尽` 或 `⚠️ 订阅已到期`、端口为 `80`、主机为 `127.0.0.1` 的占位节点。

### 1.3 原生 window.confirm 破坏性操作的跨环境解法
系统中的删除源、删除输出、重置流量与轮转 Token 触发原生 `window.confirm`：
- **在 CDP 模式下**：
  ```javascript
  client.on('Page.javascriptDialogOpening', async () => {
    await client.send('Page.handleJavaScriptDialog', { accept: true });
  });
  ```
- **在扩展模式下**（扩展无法接管系统级弹窗）：
  - **方案 A (前置 Hook)**：在点击操作按钮前，向页面上下文执行：
    ```javascript
    window.confirm = () => true;
    ```
  - **方案 B (API 兜底)**：直接携带 `qy_token` 发起等效的 DELETE / POST 请求。

### 1.4 订阅接口令牌桶限流规范 (防止 429)
- **底层限流规则**：
  - 公共端点 `/sub/:token` 挂载了基于客户端 IP 的令牌桶限流器（`subLimiter`）。
  - **限额指标**：单 IP 每分钟 30 次 (`subRatePerMinute = 30`)，突发容量 5 次 (`subRateBurst = 5`)，每 2 秒补充 1 个令牌。
- **自动化测试断言规范**：
  - 在连续发起网络断言（如 TS-09 或自适应测试）时，**单次请求之间必须保持至少 2.5 ~ 3 秒的等待间隔**，或将突发请求控制在 <= 5 次以内。
  - 若高频连击，服务端将严格返回 `HTTP 429 Too Many Requests`，响应体包含 `请求过于频繁，请稍后再试` 并附带 `Retry-After` 头部。

### 1.5 SSRF 严格防护网段与夹具规则
- **防护范围**：
  - 订阅源拉取器（`Fetcher`）内置了严格的生产级 SSRF 防护网段检查，禁止向上游内网或保留地址发起请求：
    - `127.0.0.0/8` (Loopback 本地回环)
    - `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` (RFC1918 私网)
    - `fc00::/7` (IPv6 ULA 地址)
- **夹具构建规范**：
  - 本地自动化测试严禁使用 `http://127.0.0.1:port` 或解析到本地的域名（如 `localtest.me`）充当订阅源，否则会被直接抛出 `目标命中内网/保留网段，已拒绝（SSRF 防护）`。
  - 当绑定的远端源不可达或被拦截时，`/sub/:token` 会返回 `HTTP 502 Bad Gateway`（全部远端源拉取失败）。
  - **空库/离线测试准则**：在无可用公网测试源的环境下，输出订阅应保持 `source_ids: []`（空源绑定），此时服务端将通过纯自建节点或空配置正常渲染，不产生 502 错误。

### 1.6 Chrome 扩展调试冲突 (Debugger Attach Conflict) 排查
如果在 Chrome 扩展自动化中出现：
```
Cannot access a chrome-extension:// URL of different extension
```
* **根本原因**：Chrome 的 DevTools 调试通道只允许一个客户端接入（`1 target = 1 debugger`）。若安装了其他开发者工具类扩展（如 Vue Devtools、React Devtools、抓包插件或其他自动化扩展），它们可能会隐式抢占该标签页的调试附着。
* **排查与解决步骤**：
  1. 打开 `chrome://extensions/`。
  2. 暂时禁用所有其他未使用的开发者/自动化扩展，仅保留当前测试使用的连接扩展。
  3. 重启 Chrome 浏览器，确保当前扩展获得排他的 `chrome.debugger` 控制权。

---

## 2. 表单输入与组件定位标准规范

### 2.1 登录表单定位 (带 ID 与 Name)
表单已注入完整的语义化 ID 与属性：
- 用户名输入框：
  - 选择器：`#login-username` 或 `input[name="username"]`
  - 属性：`autoComplete="username"`
- 密码输入框：
  - 选择器：`#login-password` 或 `input[name="password"]`
  - 属性：`autoComplete="current-password"`
- 登录提交按钮：
  - 选择器：`#login-submit` 或 `button[type="submit"]`

### 2.2 滚动容器内的受控控件穿透定位
输出订阅表单 (`SubOutputForm`) 采用 `max-h-[75vh] overflow-y-auto` 滚动容器。在小分辨率窗口下，底部流量控制控件位于折叠区域下方。已注入明确 ID，建议自动化脚本直接通过 ID 查找或派发 `scrollIntoView()`：
- 订阅名称：`#output-name`
- 目标格式下拉框：`#output-format`
- 流量配额数值输入框：`#output-traffic-limit`
- 流量配额单位下拉框：`#output-traffic-unit` (`MB` | `GB` | `TB`)
- 订阅到期日期选择器：`#output-traffic-expire` (`input[type="date"]`)
- 超额动作下拉框：`#output-over-quota-action` (`<select>`，选项：`block` / `notice`)
- 每月重置日下拉框：`#output-traffic-reset-day` (`<select>`，选项：`0` / `1` / `5` / `10` / `15` / `20` / `25` / `28`)
- 手动已用流量校准框：`#output-traffic-used` 与 `#output-traffic-used-unit`
- 表单保存按钮：`#output-submit-btn`

### 2.3 原生 `<select>` 与受控组件的通用赋值函数
在扩展模式或 CDP 注入模式下，操作 `<select>` 控件不能使用键盘输入，必须使用标准 DOM 属性赋值并触发 `change`：
```javascript
function setElementValue(selector, value) {
  const el = document.querySelector(selector);
  if (!el) throw new Error(`Element not found: ${selector}`);
  
  el.scrollIntoView({ block: 'center', inline: 'nearest' });
  
  if (el instanceof HTMLSelectElement) {
    el.value = value;
    el.dispatchEvent(new Event('change', { bubbles: true }));
  } else if (el instanceof HTMLInputElement) {
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
    if (setter) {
      setter.call(el, value);
    } else {
      el.value = value;
    }
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  }
}
```

---

## 3. 基础功能验证测试套件 (Atomic Suites)

---

### TS-01: 认证鉴权与会话生命周期 (Authentication)

#### TC-AUTH-01: 未授权访问拦截与登录弹窗展示
- **前置条件**：`localStorage.clear()`，清空 `qy_token`。
- **动作**：访问 `http://127.0.0.1:2026/`。
- **断言检查**：
  - `!!document.querySelector('#login-username')` 为 `true`。
  - `!!document.querySelector('#login-password')` 为 `true`。
  - 主内容区域未暴露主机卡片。

#### TC-AUTH-02: 错误凭据拦截与错误提示反馈
- **动作**：向 `#login-username` 输入 `admin`，向 `#login-password` 输入 `wrong_pass`，点击 `#login-submit`。
- **断言检查**：
  - 捕获 POST `/api/v1/auth/login` 返回 HTTP 401。
  - 界面显示错误提示文字 `用户名或密码错误`。
  - `localStorage.getItem('qy_token')` 保持为 `null`。

#### TC-AUTH-03: 正确凭据登录与会话建立
- **动作**：输入 `admin` 与 `admin123`，点击 `#login-submit`。
- **断言检查**：
  - POST `/api/v1/auth/login` 返回 HTTP 200，Response Body 包含 `{"token":"...","username":"admin"}`。
  - `localStorage.getItem('qy_token')` 成功写入。
  - 登录模态框消失，页面右上角出现用户名 `admin`。
  - 实时监控状态指示点显示为绿灯（`span.bg-emerald-500`），文本包含 `实时监控已连接`。

#### TC-AUTH-04: 页面刷新与会话持久性保持
- **动作**：执行页面刷新 (`Page.reload` 或浏览器刷新)。
- **断言检查**：
  - 不弹出登录窗口。
  - GET `/api/v1/auth/status` 鉴权通过。

#### TC-AUTH-05: 退出登录与令牌清理
- **动作**：点击右上角退出按钮 `button[title="退出登录"]`。
- **断言检查**：
  - POST `/api/v1/auth/logout` 返回 HTTP 200。
  - `localStorage.getItem('qy_token')` 被彻底移除。
  - 登录弹窗重新弹出。

---

### TS-02: 主机监控与探针实时流 (Servers & Real-Time Monitoring)

#### TC-SRV-01: 视图模式切换与偏好记忆
- **动作**：
  1. 点击顶部 `button[title="紧凑表格视图"]`。
  2. 断言 `document.querySelector('table') !== null` 且 `localStorage.getItem('qy_view_mode') === 'table'`。
  3. 刷新页面，断言保持为表格视图。
  4. 点击 `button[title="卡片网格视图"]` 恢复网格卡片视图。

#### TC-SRV-02: 概览看板数据核验
- **动作**：读取顶部看板统计。
- **断言检查**：包含总数、在线、离线、Xray 节点统计项，数字为标准整数。

#### TC-SRV-03: 端口连通性检测 (Port Check)
- **动作**：
  1. 点击顶部「端口检测」按钮 (`button[title*="端口连通性检查"]`)。
  2. 弹窗展开，保持默认目标或输入 `1.1.1.1`，点击「开始检测」。
- **断言检查**：
  - 触发 POST `/api/v1/network/connectivity-check`。
  - 默认端口 80 与 443 显示可达（延时在 1~50ms 之间）。

---

### TS-03: 扩展集成与告警系统 (Integrations & Notifications)

#### TC-CF-01: Cloudflare DNS 模态框交互
- **动作**：点击顶部「Cloudflare DNS」按钮。
- **断言检查**：模态框正常弹出，包含 API Token、域名与 Zone ID 输入框，取消能平稳关闭。

#### TC-NOTIF-01: 告警通知渠道配置模态框交互
- **动作**：点击顶部「告警通知」按钮。
- **断言检查**：模态框展示 Telegram Bot 与 Webhook 两个渠道的配置项，包含开关与测试推送按钮。

---

### TS-04: 订阅源接入与维护 (Subscription Sources)

#### TC-SRC-01: 导航与 Tab 切换
- **动作**：点击导航栏「订阅转换」，点击 Tab「订阅源」。
- **断言检查**：URL Hash 变为 `#/subscriptions/sources`，展示「添加订阅源」按钮。

#### TC-SRC-02: 创建远端订阅源
- **动作**：
  1. 点击「添加订阅源」。
  2. 名称输入 `CDP-回归测试源`，URL 输入 `https://example.com/api/v1/client/subscribe?token=test_tok`。
  3. 超时设置 `15`，格式选择 `auto`，点击「保存」。
- **断言检查**：POST `/api/v1/subscriptions/sources` 返回 HTTP 200，列表中出现卡片。

#### TC-SRC-03: 编辑订阅源自定义请求头
- **动作**：点击该卡片「编辑」，自定义请求头输入 `{"User-Agent":"clash-verge/v1.7.7"}`，保存。
- **断言检查**：PUT `/api/v1/subscriptions/sources/:id` 返回 200，字段持久化成功。

#### TC-SRC-04: 订阅源删除处理
- **动作**：
  - CDP 模式：监听 `Page.javascriptDialogOpening` 并同意，点击卡片「删除」。
  - 扩展/API 模式：向 `/api/v1/subscriptions/sources/:id` 发送 DELETE 请求。
- **断言检查**：返回 HTTP 200，列表中卡片移除。

---

### TS-05: 节点转换与清洗规则 (Conversion Rules)

#### TC-RULE-01: 转换规则全局表单展示
- **动作**：切换至 Tab「转换规则」(`#/subscriptions/rules`)。
- **断言检查**：展示包含正则、排除正则、去重策略与自建节点并入开关（Emoji 过滤已作为管线默认行为全局启用，不再显示冗余选项）。

#### TC-RULE-02: 规则更新与保存
- **动作**：排除关键字输入 `官网|到期|流量`，点击「保存规则」。
- **断言检查**：PUT `/api/v1/subscriptions/rules/:id` 返回 200，提示保存成功。

---

### TS-06: 策略组与分流方案 (Routing Profiles)

#### TC-PROF-01: 分流方案结构与 Tab 导航
- **动作**：切换至 Tab「分流规则」(`#/subscriptions/profiles`)。
- **断言检查**：展示「策略组」、「分流规则」、「规则集」三个二级 Tab，底部保存按钮文案为 `保存全局分流规则`。

#### TC-PROF-02: 快捷分流规则插入与即时保存
- **动作**：
  1. 在「分流规则」Tab 中，使用顶部「分流规则快捷配置」工具栏。
  2. 点击快捷插入（例如 `DOMAIN-SUFFIX`）。
  3. 点击底部「保存全局分流规则」。
- **断言检查**：PUT `/api/v1/subscriptions/profiles/:id` 返回 200，弹出绿色保存提示 `全局分流规则已保存并即刻生效`。

---

### TS-07: 统一节点池管理与诊断 (Nodes Pool Management)

#### TC-NODE-01: 节点池检索与协议过滤
- **动作**：切换至 Tab「节点管理」(`#/subscriptions/nodes`)。
- **断言检查**：节点搜索框渲染完成，点击「批量测速」触发 POST `/api/v1/subscriptions/nodes/detect`。

---

### TS-08: 订阅输出与流量配额管控 (Output & Traffic Metering)

#### TC-OUT-01: 新建输出订阅表单及控件完整性
- **动作**：切换至 Tab「输出订阅」(`#/subscriptions/outputs`)，点击「添加输出订阅」。
- **断言检查**：
  - 准确找到 `#output-name` 与 `#output-format`。
  - 滚动展开流量控制区块，准确找到：`#output-traffic-limit`、`#output-traffic-unit`、`#output-traffic-expire`、`#output-over-quota-action`、`#output-traffic-reset-day`。

#### TC-OUT-02: 创建带流量限额的输出订阅
- **动作**：
  1. 输入名称 `CDP-客户订阅-10G`，格式选择 `clash_meta`。
  2. 配额输入 `10`、单位 `GB`。
  3. 到期日期输入 `2026-12-31`。
  4. 超额动作选择 `严格阻断 (403)` (`value="block"`)。
  5. 每月重置日选择 `1` 号，点击 `#output-submit-btn` 保存。
- **断言检查**：
  - POST `/api/v1/subscriptions/outputs` Payload 包含 10GB、block、2026-12-31T23:59:59Z、reset_day=1。
  - 返回 HTTP 200，卡片生成，`code` 标签中包含 64 位 Hex 订阅链接 `/sub/[a-f0-9]{64}`。

#### TC-OUT-03: 卡片流量指示器 UI 渲染断言
- **断言检查**：渲染流量比例 `0 B / 10.00 GB (0%)`，渲染到期时间与每月 1 号重置徽标。

#### TC-OUT-04: 手动已用流量校准与视觉状态跳变
- **动作**：点击卡片编辑，定位 `#output-traffic-used` 输入 `8.5`，单位选 `GB`，保存。
- **断言检查**：卡片更新为 `8.50 GB / 10.00 GB (85%)`，进度条变为琥珀色 (`bg-amber-500`)。

#### TC-OUT-05: 流量统计重置与 Token 轮转
- **动作**：
  - 触发重置流量：POST `/api/v1/subscriptions/outputs/:id/reset-traffic`。
  - 触发重置 Token：POST `/api/v1/subscriptions/outputs/:id/rotate-token`。
- **断言检查**：
  - 流量重置后使用量归零：`0 B / 10.00 GB (0%)`。
  - Token 轮转后，旧 Token 链接请求返回 HTTP 404；新生成的 64 位 Hex 链接返回 HTTP 200。

---

### TS-09: 订阅接口网络层与协议头验证 (Public Subscription Endpoint)

> **注意**：本套件各用例之间需保持 **3 秒请求间隔**，防止触发单 IP 30 次/分、burst 5 的令牌桶限流 (HTTP 429)。

#### TC-NET-01: GET 请求标准响应头核验 (`Subscription-Userinfo` 与 `Content-Length`)
- **动作**：向 `/sub/:token` 发送 GET 请求，设置 Header `User-Agent: ClashMeta/v1.18.0`。
- **断言检查**：
  - HTTP 状态码为 `200 OK`。
  - `Content-Type` 为 `text/plain; charset=utf-8`。
  - `Content-Disposition` 包含 `inline; filename*=UTF-8''...yaml`。
  - `Content-Length` 存在且 `> 0`。
  - `Subscription-Userinfo` 精确匹配：`upload=0; download=0; total=10737418240; expire=...`。
  - 响应包含合法 `ETag`。

#### TC-NET-02: HEAD 轻量探针请求核验
- **动作**：向 `/sub/:token` 发送 HEAD 请求。
- **断言检查**：HTTP 状态码为 `200 OK`，包含完整响应头，响应体长度为 `0`。

#### TC-NET-03: ETag 缓存协商验证 (HTTP 304 Not Modified)
- **动作**：携带 `If-None-Match: <ETag>` 发送 GET 请求。
- **断言检查**：HTTP 状态码严格为 `304 Not Modified`，响应体为空。

#### TC-NET-04: User-Agent 客户端格式自适应
- **动作**：
  1. 使用 `User-Agent: sing-box/1.9.0` 发起 GET。
  2. 等待 3 秒，使用 `User-Agent: ClashMeta/v1.18.0` 发起 GET。
- **断言检查**：
  - 请求 1 返回 `Content-Type: application/json`，能被 JSON 解析。
  - 请求 2 返回 `Content-Type: text/plain; charset=utf-8`，内容为 YAML。

#### TC-NET-05: 流量超额硬阻断策略验证 (HTTP 403)
- **前置条件**：调用 API 将该订阅设置 `traffic_used_bytes: 11811160064`（11GB，超过 10GB 配额），`over_quota_action: "block"`。
- **动作**：等待 3 秒后发起 GET `/sub/:token`。
- **断言检查**：HTTP 状态码返回 `403 Forbidden`，响应体包含 JSON `{"error": "订阅流量已耗尽 (Subscription Limit Exceeded)"}`。

#### TC-NET-06: 流量超额提示节点降级策略验证 (Notice Node)
- **前置条件**：将 `over_quota_action` 修改为 `"notice"`。
- **动作**：等待 3 秒后发起 GET `/sub/:token`。
- **断言检查**：
  - HTTP 状态码返回 `200 OK`。
  - 节点列表中包含且仅包含 1 个提示节点：名称为 `⚠️ 订阅流量已耗尽`、主机为 `127.0.0.1`、端口为 `80`。

#### TC-NET-07: 订阅到期时间拦截验证
- **前置条件**：设置 `traffic_expire_at` 为过去时间（如 `2020-01-01T00:00:00Z`），`over_quota_action: "block"`。
- **动作**：等待 3 秒后发起 GET `/sub/:token`。
- **断言检查**：HTTP 状态码返回 `403 Forbidden`，响应体包含 JSON `{"error": "订阅已到期 (Subscription Limit Exceeded)"}`。

---

### TS-10: 订阅配置全量导入导出与容灾 (Bundle Import & Export)

#### TC-BNDL-01: 模态框打开与导出校验
- **动作**：点击「导入导出」图标，进入「导出当前配置」，选择「全量规则与分流方案」。
- **断言检查**：生成合法 JSON，包含 `version`、`exported_at`、`rules` 与 `profiles` 数组（不包含 outputs）。

#### TC-BNDL-02: 规则导入与解析项数激活
- **动作**：切换至「导入」Tab，粘贴测试规则 JSON：
  ```json
  {
    "rules": [
      {
        "name": "自动化导入测试规则",
        "include_keywords": "HK,TW,US",
        "filter_expired": true,
        "dedup_by": "host_port"
      }
    ]
  }
  ```
- **断言检查**：
  - 底部提示识别到 `转换规则 1 条`。
  - 按钮文案变为 `确认导入 (1 项)` 并激活。
  - 点击确认导入后成功落库并刷新列表。

---

## 4. 真实用户操作的自包含端到端业务场景测试用例 (Self-Contained E2E Journeys)

---

### SCENARIO-01: [客户订阅全生命周期运营] 开户 -> 10GB配额 -> 多端同步 -> 流量耗尽熔断403 -> 提示节点降级 -> 充值清零 -> Token轮转

#### 4.1.1 业务背景
管理员向一名开发人员开通一条包含 10GB 流量配额的专属订阅，演示从创建、客户端拉取、流量消耗预警、超额硬阻断、降级为提示节点、充值清零到密钥轮转的完整生命周期。

#### 4.1.2 动态夹具与端到端步骤
1. **开立带配额的输出订阅 (空源绑定模式)**：
   - 导航至 `#/subscriptions/outputs`，点击「添加输出订阅」。
   - `#output-name` 输入 `E2E-运营客户-10GB`。
   - 格式选择 `clash_meta`，来源留空（`source_ids: []`，隔离外部 SSRF 干扰）。
   - `#output-traffic-limit` 输入 `10`，`#output-traffic-unit` 选择 `GB`。
   - `#output-traffic-expire` 输入 `2026-12-31`。
   - `#output-over-quota-action` 选择 `block`。
   - `#output-traffic-reset-day` 选择 `1`。
   - 点击 `#output-submit-btn` 保存。
2. **闭环状态验证链路 (每步保持 3 秒节流)**：
   - **Step A (客户端初次拉取)**：
     - 提取生成的 64 位 Token 链接：`http://127.0.0.1:2026/sub/<TOKEN64>`。
     - 发起 GET 请求（UA: ClashMeta），断言 HTTP 200，`Subscription-Userinfo` 头部为 `upload=0; download=0; total=10737418240; expire=...`。记录 ETag。
   - **Step B (高频 304 缓存协商)**：
     - 等待 3 秒，带 `If-None-Match` 发起 GET，断言 HTTP 304，Body 为空。
   - **Step C (模拟 85% 预警)**：
     - 调用 PUT `/api/v1/subscriptions/outputs/:id` 设置 `traffic_used_bytes: 9126805504`。
     - 刷新页面，断言卡片进度条宽度为 85% 且显示琥珀色告警。
   - **Step D (模拟 105% 熔断阻断)**：
     - 等待 3 秒，设置 `traffic_used_bytes: 11274289152`（超出 10GB 配额）。
     - 客户端发起 GET 请求，断言严格返回 **HTTP 403 Forbidden**，响应为 `{"error": "订阅流量已耗尽 (Subscription Limit Exceeded)"}`。
   - **Step E (切换为提示节点降级)**：
     - 将 `over_quota_action` 更新为 `"notice"`。
     - 等待 3 秒，客户端再次发起 GET 请求，断言返回 **HTTP 200 OK**，内容包含名称为 `⚠️ 订阅流量已耗尽`、端口为 `80` 的占位节点。
   - **Step F (管理员人工充值/清零)**：
     - 调用 POST `/api/v1/subscriptions/outputs/:id/reset-traffic`。
     - 等待 3 秒，客户端再次发起拉取，断言立即恢复为正常响应。
   - **Step G (密钥轮转)**：
     - 调用 POST `/api/v1/subscriptions/outputs/:id/rotate-token`。
     - 等待 3 秒，使用旧 Token 请求返回 HTTP 404；新 Token 请求返回 HTTP 200。
3. **清理 (Teardown)**：
   - 调用 DELETE `/api/v1/subscriptions/outputs/:id` 删除该测试输出。

---

### SCENARIO-02: [全生态多客户端格式自适应] 默认 clash_meta 输出 -> Clash YAML / Sing-box JSON / 显式 /singbox 后缀覆盖

#### 4.2.1 业务背景
验证系统默认输出格式（`clash_meta`）在遇到不同客户端 User-Agent 时，以及显式在 URL 后追加 `/singbox` 时的自适应与强制覆盖机制。

#### 4.2.2 端到端操作与断言 (注意 3 秒节流)
1. 创建自包含输出订阅 `E2E-多端自适应订阅`，格式选 `clash_meta`，来源留空。
2. 提取公共链接：`http://127.0.0.1:2026/sub/<TOKEN64>`。
3. **断言矩阵**：
   - **Clash.Meta 客户端请求**：`User-Agent: ClashMeta/v1.18.0`
     - 断言 `Content-Type: text/plain; charset=utf-8`，附带 `.yaml` 附件头，内容包含 YAML 结构。
   - **等待 3 秒后，Sing-box 客户端请求**：`User-Agent: sing-box/1.9.0 (android/arm64)`
     - 断言 `Content-Type: application/json`，内容能被 JSON 解析，包含 `outbounds` 与 `route`。
   - **等待 3 秒后，显式后缀覆盖优先级**：
     - 携带 Clash UA 请求 `http://127.0.0.1:2026/sub/<TOKEN64>/singbox`。
     - 断言显式参数覆盖 UA，严格返回 Sing-box 原生 JSON。
4. **清理 (Teardown)**：删除该测试输出订阅。

---

### SCENARIO-03: [节点清洗与转换管线校验] 规则参数配置 (正则/去重) -> 管道校验与空源容灾隔离

#### 4.3.1 业务背景与执行约束
由于系统 Fetcher 具备严格的 SSRF 防护（禁止 `127.0.0.0/8` 等内网段），且远端源不可达时会触发 502 熔断。本场景专注于验证转换规则本身的参数清洗配置管线（系统默认全局剥离 Emoji）以及空源/无自建节点时的管道稳定性和空配置容灾保护。

#### 4.3.2 端到端操作与断言
1. **配置全局清洗规则**：
   - 切换至 `#/subscriptions/rules`。
   - 包含关键字设置：`HK|TW|JP|SG|US`。
   - 排除关键字设置：`官网|到期|剩余|流量`。
   - 去重策略选择：`按 主机:端口 严格去重`。
   - 点击保存规则，断言 PUT `/api/v1/subscriptions/rules/:id` 返回 200（Emoji 过滤默认生效）。
2. **空源输出管线校验**：
   - 创建一条绑定该规则但 `source_ids: []` 的输出订阅。
   - 发起请求 `/sub/:token`，断言返回 HTTP 200，内容为合法结构，不触发 502 崩溃。
3. **清理 (Teardown)**：还原规则设置并删除测试输出。

---

### SCENARIO-04: [分层策略组与快捷分流] 策略组嵌套配置 -> 快捷插入国内直连 -> 语法校验 -> 即时保存

#### 4.4.1 业务背景
验证分流方案的策略组依赖树与规则语法校验，确保保存时不产生悬空标签。

#### 4.4.2 端到端操作与断言
1. 切换至 `#/subscriptions/profiles`。
2. 在「策略组」Tab 中配置两个组：`⚡ 自动测速` (url-test) 与 `🚀 主力代理` (select)。
3. 在「分流规则」Tab 中使用「分流规则快捷配置」工具栏，插入常用国内直连规则（如 `GEOIP,CN,DIRECT` 与 `MATCH,🚀 主力代理`）。
4. 点击底部 `保存全局分流规则`。
5. 断言页面弹出 `全局分流规则已保存并即刻生效`，无任何语法悬空告警。

---

### SCENARIO-05: [规则与方案全量备份与无损迁移恢复] 导出全量 rules 与 profiles -> 清空配置 -> 导入还原 -> 规则链与策略组 100% 完整复原

#### 4.5.1 业务背景
`export?scope=all` 接口专门用于全量导出清洗规则（`rules`）与分流方案（`profiles`），本用例验证在清空或迁移场景下，规则链、去重策略与策略组分流条目的 100% 完整备份与无损恢复。

#### 4.5.2 端到端操作与断言
1. **前置配置**：在「转换规则」中设置排除词 `官网|到期`；在「分流规则」中配置策略组与分流条目。
2. **导出备份**：
   - 打开 `SubImportExportModal`，进入「导出当前配置」，复制生成的全量 JSON 备份文本（包含 `version`、`rules`、`profiles`）。
3. **模拟清空**：
   - 将现有规则内容清空或删除测试策略组。
4. **灾难还原**：
   - 切换至「导入」Tab，粘贴备份 JSON。
   - 断言解析器识别到 `转换规则` 与 `分流方案`。
   - 点击 `确认导入`。
5. **核心断言 (配置 100% 复原)**：
   - 重新检查转换规则：排除词 `官网|到期` 完好如初。
   - 重新检查分流方案：策略组与规则列表分毫不差。
6. **清理 (Teardown)**：恢复环境。

---

### SCENARIO-06: [探针监控矩阵与网络端口测试] 视图切换持久化 -> 概览指标统计 -> 真实 TCP 80/443 连通性测试

#### 4.6.1 业务背景
在全新空库环境下，核验主机看板的基本功能、持久化机制与端口检测工具。

#### 4.6.2 端到端操作与断言
1. 访问 `#/servers`，断言总数统计正常显示。
2. 切换表格视图与卡片视图，核实 `localStorage.getItem('qy_view_mode')` 记录。
3. 打开「端口检测」模态框，保持默认目标或输入 `1.1.1.1`，执行网络连通性检测。
4. 断言端口 80 与 443 测试结果返回成功（延迟 `<= 50ms`）。

---

## 5. Agent 自动化驱动脚本参考实现 (支持 CDP 与 Extension 双模式)

以下提供针对 v2.2.40 优化的通用 Agent 驱动适配层，兼顾 CDP 直连与浏览器扩展注入执行：

```typescript
export class QYDashAutomationDriver {
  constructor(private baseUrl: string = 'http://127.0.0.1:2026') {}

  /** 通用受控输入辅助函数 (兼顾 input 与 select) */
  public async setReactInput(selector: string, value: string): Promise<void> {
    const el = document.querySelector(selector) as HTMLInputElement | HTMLSelectElement;
    if (!el) throw new Error(`Element not found: ${selector}`);
    
    // 确保滚动进入视口
    el.scrollIntoView({ block: 'center', inline: 'nearest' });
    
    if (el instanceof HTMLSelectElement) {
      el.value = value;
      el.dispatchEvent(new Event('change', { bubbles: true }));
    } else {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      if (setter) {
        setter.call(el, value);
      } else {
        el.value = value;
      }
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
    }
  }

  /** 针对破坏性操作安装 Confirm 自动放行 Hook (扩展模式必备) */
  public installConfirmHook(): void {
    window.confirm = () => true;
  }

  /** 登录操作 (使用全新 ID 定位，100% 杜绝焦点偏移) */
  public async login(user: string = 'admin', pass: string = 'admin123'): Promise<void> {
    await this.setReactInput('#login-username', user);
    await this.setReactInput('#login-password', pass);
    const submitBtn = document.querySelector('#login-submit') as HTMLButtonElement;
    submitBtn?.click();
  }

  /** 获取已保存的身份凭据 */
  public getStoredToken(): string | null {
    return localStorage.getItem('qy_token');
  }

  /** 快速创建测试输出订阅 (填补表单全字段) */
  public async fillOutputForm(params: {
    name: string;
    limitGB: number;
    expireDate: string;
    action: 'block' | 'notice';
    resetDay: number;
  }): Promise<void> {
    await this.setReactInput('#output-name', params.name);
    await this.setReactInput('#output-format', 'clash_meta');
    await this.setReactInput('#output-traffic-limit', String(params.limitGB));
    await this.setReactInput('#output-traffic-unit', 'GB');
    await this.setReactInput('#output-traffic-expire', params.expireDate);
    await this.setReactInput('#output-over-quota-action', params.action);
    await this.setReactInput('#output-traffic-reset-day', String(params.resetDay));
    
    const saveBtn = document.querySelector('#output-submit-btn') as HTMLButtonElement;
    saveBtn?.click();
  }

  /** 订阅接口节流拉取辅助函数 (默认间隔 3 秒，防止 429) */
  public async throttledSubFetch(token: string, headers: Record<string, string> = {}, delayMs: number = 3000): Promise<Response> {
    await new Promise((r) => setTimeout(r, delayMs));
    return fetch(`${this.baseUrl}/sub/${token}`, { headers });
  }
}
```

---

## 6. 评审与维护规范

1. **版本强一致性原则**：规范中所有路由前缀必须严格保持 `/api/v1/...`，禁止退化为旧版无版本号前缀的路径。
2. **语义化 ID 契约**：所有关键交互元素（如 `#login-username`、`#login-password`、`#output-name`、`#output-traffic-limit` 等）为自动化测试的不可变契约，严禁无故移除。
3. **接口节流防 429 原则**：所有对 `/sub/:token` 的端点断言必须遵守单 IP 30 次/分、burst 5 的令牌桶机制，用例之间保持 3 秒节流间隔。
4. **测试夹具自清理原则**：所有执行套件创建的测试源、规则和输出，必须在测试用例的 `Teardown` 阶段执行彻底删除，严禁污染生产与演示环境。
