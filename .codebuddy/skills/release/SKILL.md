---
name: release
description: >-
  为 QY-XRAY 打版本 tag 并推送触发 CI 部署。当用户说「发版」「发布版本」「打个 tag」
  「release」「准备上线」时使用。先按改动范围判定该递增 Patch 还是 Minor，再交由
  scripts/release.sh 执行红线校验、打 tag、推送，最后确认 GitHub Actions 流水线状态。
  依据 docs/VERSIONING.md：主版本号(a) 必须用户明确要求才动，次版本号(b) 仅限跨模块
  大规模重构，修订号(c) 是日常默认递增位。
---

# QY-XRAY 发版

版本号唯一真实源是 `web/package.json` 的 `version` 字段（Makefile 与 `web.Version()`
都从那里读）。CI 只在推送 `v*.*.*` tag 时触发编译、镜像构建与 VPS 部署。

## 铁律

1. **主版本号 (a) 只有用户能改。** 不存在「看起来像大改动所以该升 a」这种判断。
   用户没说，就停在当前 a，打回询问。
2. **次版本号 (b) 必须同时命中「规模」与「目标」两类信号**，并向用户说明
   规模数据、命中信号与**线上影响**，获得确认后才可递增。
   规模看新增行数／包数／表数／端点数，目标看是否改变对外契约或安全边界。
3. **拿不准就只递增 c。** Patch 是默认且安全的选项；但**必须先做线上影响评估**
   （第 3 步），若评估出「必须操作」，即便判定 patch 也要明确告知。
4. **绝不 `git add -A`。** 工作区常有他人未提交的改动，一并提交会污染发布。
5. **不发 `main` 以外的分支 tag。**
6. **线上影响只能基于代码核查得出**，不能凭「应该没事」。写「无需操作」之前，
   必须实际看过密钥来源、迁移事务、默认值与后台循环的首轮行为。

## 流程

### 第 0 步 · 预检

```bash
git status --short          # 必须看清每一项改动归属
git log --oneline -1         # HEAD 位置
git tag --sort=-v:refname | head -3   # 最近的线上版本
```

工作区脏是正常的——**先区分**「本次要发的改动」与「他人/无关的改动」。
不要因为不相关文件有改动就跳过发版，也不要把它们一起提交。

第 6 步用到 `gh run list` 查询流水线，需要本机已装 GitHub CLI（`gh`）并完成认证；
未安装时改为到 Actions 页面人工确认。

### 第 1 步 · 分析改动范围

对比上一个 tag 到 HEAD 的规模：

```bash
PREV=$(git tag --sort=-v:refname | head -1)
git log --oneline $PREV..HEAD
git diff --stat $PREV..HEAD
```

**若工作区还有未提交改动，上面两条看不到它们**，必须补上：

```bash
git status --short
git diff --stat HEAD
```

（HEAD 恰好等于最新 tag 时 `$PREV..HEAD` 为空是正常的，此时改动全在工作区，
只看 `git diff --stat HEAD` 即可。）

按下面的信号判定，**不要凭感觉，也不要只看「有没有重写文件结构」**。

**规模数据必须先量化**（含未跟踪的新增文件，`git diff --stat` 看不到它们）：

```bash
PREV=$(git tag --sort=-v:refname | head -1)
git diff --shortstat $PREV..HEAD                     # 已提交部分
git diff --shortstat HEAD                           # 工作区部分
git status --short | grep '^??'                      # 未跟踪的新文件
# 新增文件行数（关键：--stat 完全统计不到这些）
git status --short | grep '^??' | awk '{print $2}' | grep '\.go$' | \
  xargs wc -l 2>/dev/null | tail -1
```

#### A. 规模阈值（满足任一即倾向 minor）

| 维度 | patch | minor |
| :--- | :--- | :--- |
| 新增代码行数 | < 2000 | **≥ 2000** |
| 新增后端包 / 前端组件 | 0–1 个 | **≥ 3 个包或 ≥ 5 个组件** |
| 新增数据库表 | 0 | **≥ 2 张** |
| 新增对外可见的端点/入口 | 0–1 | **≥ 3 个**（含公开无鉴权端点） |
| 触及的 `internal/*` 包 | ≤ 2 | **≥ 5** |

#### B. 目标维度信号（满足任一即倾向 minor）

- **引入新的对外攻击面**：新增公网可访问端点、新的鉴权路径、新的凭据流转
- **全项目范围的横切加固**：鉴权 / 加密 / SSRF / 命令注入 等安全修复**横跨 ≥ 5 个包**
- **存量数据模型演进**：既有表新增列并伴随语义迁移（不只是加个可空列）
- **引入新的运行期组件**：常驻 goroutine 调度器、新的后台巡检循环
- **破坏既有约定**：删除或改写公开 API / CLI 参数 / 环境变量

#### C. 判定规则

1. **A 与 B 各命中至少一项 → minor。** 规模大**且**改变了系统的对外契约或安全边界，
   只递增 c 会让使用方无法判断「要不要重新配置、要不要重装 Agent」。
2. 仅命中 A（规模大但纯增量、无契约变化）→ patch，但**必须在发版说明里写清规模与影响面**。
3. 仅命中 B（信号强但规模小，如只改鉴权一处）→ patch。
4. 全不命中 → patch。

> **不要把「新增了一个功能模块」直接等同于 patch 而不看规模。**
> 早期版本的判定表只认「结构级重写」，导致「1.1 万行新增 + 4 张新表 + 6 个前端组件 +
> 新增公开端点 + 全项目安全加固」这类改动被压成 patch —— 用户按 patch 预期准备，
> 结果踩到需要重新配置的坑。规模与目标两个维度缺一不可。

**→ 明确用 patch（c）**，以下占绝大多数：

- 增量式数据库变更（`CREATE TABLE` 新表、`ADD COLUMN` 新列且无语义迁移）
- 单个 Bug 修复、依赖升级、构建与性能调优
- 文档、注释、样式、UI 文案调整
- 单模块内部的局部重构（函数拆分、消除重复代码）
- 新增单个 API 端点或单个页面/组件

### 第 2 步 · 向用户确认级别

patch 可直接执行。minor/b 必须先说明**规模数据**与**命中的目标信号**：

> 本次改动规模：新增 `<N>` 行代码 / `<N>` 个后端包 / `<N>` 张新表 / `<N>` 个前端组件，
> 触及 `<N>` 个 `internal/*` 包。
> 命中的目标维度信号：`<逐条列出，如「新增公网可访问端点」「鉴权加固横跨 7 个包」>`。
> 依据 docs/VERSIONING.md 判定为 minor，`2.0.13 → 2.1.0`。
> **线上影响**：`<是否需要重新配置 / 重装 Agent / 迁移数据>`。
> 确认吗？

major 则明确告知红线规则并等待用户主动要求，**绝不代为决策**。

**每次发版都必须给出「线上影响」结论**，哪怕是 patch。
patch 同样可能需要用户操作（如「必须重新执行 install.sh」）。
判定为无损升级时明确写「无需任何线上操作」，让用户不必自己去猜。

### 第 3 步 · 评估线上影响（**每次发版必做，不可跳过**）

线上可能已有多个节点注册。**逐项核查，不靠推测**——每一项都要看代码确认，
不能因为「应该没事」就写进结论。

| 核查项 | 怎么看 | 判定 |
| :--- | :--- | :--- |
| **存量 Agent 密钥是否失效** | `git show <PREV>:internal/server/server.go \| grep -n "authKey" -A 12` 对比新旧密钥来源 | 若新版本会**重新随机生成**密钥（如读库路径变了），所有 Agent 立刻 401 掉线 |
| **数据库迁移是否无损** | `grep -n "func migrate.*Schema" -A 20 internal/store/db.go`：是否事务包裹、是否 `DROP COLUMN`、是否 `NOT NULL` 无默认值 | 迁移失败会回滚＝安全；无保护的删列＝危险 |
| **新增配置项的默认值** | `git diff HEAD -- cmd/` 找新增 flag/envvar | 默认值必须安全（宁可功能不可用，也不能默认放开） |
| **后台循环是否立即动作** | 查新增的 ticker/Sweep 首轮是否立即执行 | 立即执行且会写外部系统（DNS/DB）＝升级瞬间可能造成真实影响 |
| **是否需重装 Agent** | 看 install.sh 是否变更、注册协议是否变 | 有变更才需要，并写清原因 |
| **新增的公开端点** | 新增无鉴权路由 | 必须告知用户暴露面 |

结论写成两段，**分别对待「必须操作」与「建议操作」**：

```
必须做：
  - （无则写「无，存量节点无需任何操作」）
建议做：
  - （如「面板若在反向代理后，建议设置 TRUSTED_PROXIES 以便限流取到真实 IP」）
```

**「建议做」不得写成「必须做」**——把可选优化说成硬要求，
会让用户以为自己没做就出了故障。

### 第 4 步 · 提交本次发版内容

**必须先提交功能代码，再跑脚本。** 脚本只会自行提交 `web/package.json` 与 `web/dist`，
若此时工作区还有功能代码未提交，它会在创建 tag 前的工作区检查处直接退出。

```bash
git add <本次发版的具体文件>     # 逐个列出，禁止 git add -A / git add .
git commit -m "feat: <描述>"
git push origin main             # 推 main 不触发 CI，仅更新远端
```

### 第 5 步 · 验证再发版

```bash
cd web && npx tsc --noEmit && npm run build && cd ..
go build ./... && go vet ./... && go test ./...
```

任何一项失败都停下修，不要发一个坏版本。

### 第 6 步 · 执行（交给脚本，不要手搓）

脚本已内置红线拦截、package.json 同步、前端资源重编译与 tag 创建：

```bash
./scripts/release.sh patch -m "Release v2.0.14: <描述>"          # 默认
./scripts/release.sh minor --confirm-refactor -m "..."           # 已获用户确认后
./scripts/release.sh major --force-major -m "..."                # 仅用户明确要求后
```

脚本会自动：`a.b.c` 计算 → 同步 `web/package.json` → `npm run build` →
提交 `chore(release): bump version to vX.Y.Z` → 校验工作区干净 → 创建 annotated tag。

注意脚本读的是**最新 git tag**，不是 package.json。若两者不一致（如上次发版中途失败），
先查清再继续，不要盲跑。

### 第 7 步 · 推送并确认

```bash
git push origin <new-tag>
```

推送 tag 即触发 `.github/workflows/docker.yml`。随后：

```bash
gh run list --limit 3        # 确认流水线已启动且状态正常
```

失败就把链接和失败步骤报给用户，**不要**自行重推 tag。

## 常见陷阱

| 陷阱 | 后果 |
| :--- | :--- |
| `git add -A` | 把工作区里他人未提交的改动一起发版 |
| 手搓 `git tag` 而不走脚本 | package.json 版本号与 tag 不一致，UI 与二进制版本错位 |
| 脚本因工作区脏而退出 | 先分辨改动归属，提交本次发版内容，别一股脑全提交 |
| 误把新功能当重构升 minor | 破坏版本号语义，用户难以判断兼容性 |
| tag 推错/推失败后重复推 | CI 触发两次部署；需先在远端删除错误 tag 再重来 |
| 只看 `git diff --stat` 判规模 | 未跟踪的新文件完全统计不到，1 万行新增会显示成几十行 |
| 把「新功能模块」一律当 patch | 规模与目标两个维度都命中时必须升 minor，否则用户按 patch 预期准备却踩坑 |
| 把「建议操作」写成「必须操作」 | 用户会以为自己漏做导致故障 |
| 没做线上影响评估就发版 | 存量 Agent 可能集体 401、迁移可能失败——这是发版最贵的代价 |

## 速查

```bash
# 规模（务必含未跟踪的新文件，git diff --stat 看不到它们）
PREV=$(git tag --sort=-v:refname | head -1)
echo "上一个: $PREV"
git diff --shortstat $PREV..HEAD
git diff --shortstat HEAD
git status --short | grep '^??' | awk '{print $2}' | grep '\.go$' | xargs wc -l 2>/dev/null | tail -1

# 线上影响（存量 Agent 密钥是否会变）
git show $PREV:internal/server/server.go | grep -n "authKey" -A 12

# 常规发版
./scripts/release.sh patch -m "Release vX.Y.Z: 描述"
git push origin vX.Y.Z
gh run list --limit 1
```