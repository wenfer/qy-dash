# QY-DASH 版本号管理与发版规范 (Versioning Specification)

本文档明确定义了 **QY-DASH** 项目的日历化版本号（Calendar Versioning / CalVer）管理规范与自动化流水线触发机制。所有维护者与 AI 编码助手在发版时必须严格遵守本规范。

---

## 📌 版本号格式定义

项目统一遵循 `v<Year><Week><Seq>` 格式，即 **年(四位)周(两位)自增号(两位)**（例如：`v20264701`）：

```text
       v  2026    47    01
          │       │     │
          │       │     └── [自增号 (两位)]  当周内发布流水序号 (01, 02, ... 99)，跨周自动重置
          │       └──────── [周序号 (两位)]  ISO 8601 自然周序号 (01 ~ 53)，不足两位补零
          └──────────────── [年 (四位)]      当前年份 (如 2026)
```

---

## 🚨 核心版本号演进规则

### 1. 📅 自动计算规则
- **年 (四位)**：固定取当前公历年份（`date +%Y`），例如 `2026`。
- **周 (两位)**：固定取当前 ISO 8601 自然周序号（`date +%V`），范围为 `01` 至 `53`，不足两位前置补零。
- **自增号 (两位)**：固定为当周内的递增流水号（范围 `01` 至 `99`）：
  - 若当周内尚未发布过版本，自增号初始为 `01`。
  - 若当周内已有发布记录，则自动取当周最新 tag / 记录的最高序号 +1。
  - 自然周更替（进入下一周）时，自增号自动归位为 `01`。
- **示例**：
  - 2026 年第 47 周首次发布：`v20264701`
  - 2026 年第 47 周第二次发布：`v20264702`
  - 2026 年第 48 周首次发布：`v20264801`

### 2. 🛡️ 兼容性说明
- 服务端与探针核心均内置双模版本解析器，完全兼容历史语义化版本（如 `v2.2.55`）与全新 8 位 CalVer 版本（如 `v20264701`）。
- 因 CalVer 8 位数值（`20264701`）严格大于历史主版本（`2`），存量老版本探针连接时可正确触发自动升级提醒与热更新。

---

## 🚀 流水线构建与发版触发规则 (CI/CD Rules)

为了避免日常代码提交产生大量冗余的 Docker 镜像构建，GitHub Actions (`.github/workflows/docker.yml`) 已配置严格的发布触发策略：

| 触发源 | 是否触发打包部署 | 说明 |
| :--- | :---: | :--- |
| **`main` 分支日常代码推送** | ❌ **不触发** | 日常功能研发、测试及普通提交均不触发打包流水线 |
| **`v*` Release Tag 推送** | ✅ **触发构建与部署** | 仅在推送符合规范的 Tag 时（如 `v20264701`）触发编译、镜像打包与 VPS 部署 |
| **`workflow_dispatch` 手动触发** | ✅ **按需触发** | 支持在 GitHub Actions 页面进行紧急手动构建与调试 |

---

## 🎯 单一真实源 (Single Source of Truth) 机制

全项目消除所有文件中的版本号硬编码，确立 **`web/package.json`** 为全项目的唯一版本真实源：

1. **前端 React 全栈**：
   - 统一由 `web/src/utils/version.ts` 从 `package.json` 导出 `APP_VERSION` 常量。
   - 所有 UI 组件（页眉徽章、页脚、节点卡片、节点表格、抽屉详情）均引用 `APP_VERSION`，严禁硬编码字面量。
2. **服务端 Go 守护核心 (`qy-core`)**：
   - `web/web.go` 原生内嵌 `package.json` 并提供 `web.Version()` 方法。
   - 若未通过 `-ldflags` 传参，服务端与各接口默认自动解析内嵌的 `package.json`，开发调试无需编译参数。
3. **构建与 CI 流水线 (`Makefile` & GitHub Actions)**：
   - `Makefile` 动态执行 `node -p "require('./web/package.json').version"`（降级 grep/awk）提取版本号并注入 `-ldflags`。
   - `.github/workflows/docker.yml` 与 `scripts/release.sh` 自动读取并同步更新 `web/package.json`。
4. **日常发版维护**：
   - 统一通过 `./scripts/release.sh` 执行发版，全系统（前端、后端、探针、打包脚本、CI/CD）全自动无感同步。

---

## 🛠️ 标准发版操作流程

当完成一个功能迭代或修复批次准备发版时，遵循以下标准流程：

```bash
# 1. 提交本次任务明确改动的业务代码至 main 分支
git status --short
git add <改动文件>
git commit -m "feat: 增加节点健康巡检与异常自动屏蔽机制"
git push origin main

# 2. 执行自动化发版脚本（自动计算 CalVer 序号、同步 package.json、重编前端、本地预检测试并打 Tag 推送）
./scripts/release.sh -p

# 3. 实时监控 GitHub Actions 构建与部署流水线
gh run watch $(gh run list --workflow="docker.yml" --limit 1 --json databaseId -q '.[0].databaseId')
```

---

## 🤖 AI 助手发版红线准则

当用户发出“发布版本”、“发版”、“打 tag 推送”等指令时，AI 助手必须：
1. **严格遵循 CalVer 格式**：`年(四位)周(两位)自增号(两位)`（如 `20264701`，Tag 为 `v20264701`），禁止擅自退回旧语义化版本。
2. **必须使用发版脚本**：严格执行 `./scripts/release.sh`（或 `./scripts/release.sh -p`），禁止直接手工 `git tag` 发版。
3. **保持工作区纯净**：严禁 `git add -A` 或 `git add .`。发版前必须确认工作区无无关脏改动。
4. **全量单测预检**：确保本地全量单元测试（`CGO_ENABLED=0 go test ./...`）通过后再进行发布。
5. **流水线监控闭环**：推送 Tag 后使用 `gh run watch` 实时跟踪 GitHub Actions 构建，直到状态为 `success`。若构建失败需立即拉取日志排查修复。
