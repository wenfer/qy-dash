#!/usr/bin/env bash
# ==============================================================================
# QY-DASH 规范化发版脚本
# 遵循 CalVer 版本号规范：
#   格式：年(四位)周(两位)自增号(两位) -> YYYYWWNN (例如 v20264701)
#   - 年 (4位): 当前年份（如 2026）
#   - 周 (2位): 当前自然周序号（ISO 8601，如第 47 周为 47）
#   - 自增号 (2位): 当周内从 01 开始递增 (01, 02, ...)，跨周自动重置为 01
# ==============================================================================

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
SKY='\033[0;36m'
PLAIN='\033[0m'

DO_PUSH="false"
MSG=""
MANUAL_VER=""

while [[ $# -gt 0 ]]; do
    case "$1" in
        -p|--push)
            DO_PUSH="true"
            shift
            ;;
        -m|--message)
            MSG="$2"
            shift 2
            ;;
        -v|--version)
            MANUAL_VER="$2"
            shift 2
            ;;
        patch|minor|major)
            # 兼容旧指令：统一切换为标准自增发版
            shift
            ;;
        --confirm-refactor|--force-major)
            shift
            ;;
        *)
            if [[ "$1" =~ ^v?[0-9]{8}$ ]]; then
                MANUAL_VER="${1#v}"
                shift
            else
                echo -e "${RED}未知参数: $1${PLAIN}"
                exit 1
            fi
            ;;
    esac
done

echo -e "${SKY}====================================================${PLAIN}"
echo -e "${SKY}        🚀 QY-DASH 规范化版本发布辅助工具          ${PLAIN}"
echo -e "${SKY}====================================================${PLAIN}"

# 1. 计算目标版本号：年(四位)周(两位)自增号(两位)
YEAR=$(date +%Y)
WEEK=$(date +%V)
PREFIX="${YEAR}${WEEK}"

if [[ -n "$MANUAL_VER" ]]; then
    TARGET_VER="${MANUAL_VER#v}"
    NEW_TAG="v${TARGET_VER}"
    echo -e "🎯 手动指定目标版本: ${GREEN}${NEW_TAG}${PLAIN}"
else
    # 查找当周已存在的最新 Git 线上发布 Tag (唯一已发布真实源)
    EXISTING_TAG=$(git tag -l "v${PREFIX}*" "${PREFIX}*" 2>/dev/null | sed -E 's/^v//' | grep -E "^${PREFIX}[0-9]{2}$" | sort -V | tail -n1 || true)

    MAX_SEQ=0
    if [[ -n "$EXISTING_TAG" && "$EXISTING_TAG" =~ ^${PREFIX}([0-9]{2})$ ]]; then
        MAX_SEQ=$((10#${BASH_REMATCH[1]}))
    fi

    NEXT_SEQ=$((MAX_SEQ + 1))
    TARGET_VER=$(printf "%s%02d" "$PREFIX" "$NEXT_SEQ")
    NEW_TAG="v${TARGET_VER}"
    echo -e "📅 自然周期: ${SKY}${YEAR} 年第 ${WEEK} 周 (前缀: ${PREFIX})${PLAIN}"
    if (( MAX_SEQ > 0 )); then
        echo -e "📌 当周已发布最新序号: ${YELLOW}$(printf "%02d" "$MAX_SEQ")${PLAIN} (Tag: v${PREFIX}$(printf "%02d" "$MAX_SEQ"))"
    else
        echo -e "📌 当周尚未发布线上 Tag，首发版本序号为 ${YELLOW}01${PLAIN}"
    fi
    echo -e "🎯 目标发布版本: ${GREEN}${NEW_TAG}${PLAIN}"
fi

echo -e "📌 版本号规则: ${SKY}年(四位)周(两位)自增号(两位)${PLAIN} -> ${GREEN}${NEW_TAG}${PLAIN}"

if [[ -z "$MSG" ]]; then
    MSG="Release ${NEW_TAG}"
fi

# 2. 自动同步 Single Source of Truth (web/package.json)
if [[ -f "web/package.json" ]]; then
    CURRENT_PKG_VER=$(node -p "require('./web/package.json').version" 2>/dev/null || grep '"version"' web/package.json | head -1 | awk -F '"' '{print $4}')
    if [[ "$CURRENT_PKG_VER" != "$TARGET_VER" ]]; then
        echo -e "📦 自动同步 ${GREEN}web/package.json${PLAIN} 版本: ${YELLOW}${CURRENT_PKG_VER}${PLAIN} ➔ ${GREEN}${TARGET_VER}${PLAIN}"
        node -e "
          const fs = require('fs');
          const pkg = JSON.parse(fs.readFileSync('web/package.json', 'utf8'));
          pkg.version = '${TARGET_VER}';
          fs.writeFileSync('web/package.json', JSON.stringify(pkg, null, 2) + '\n');
        " 2>/dev/null || sed -i '' -e "s/\"version\": \".*\"/\"version\": \"${TARGET_VER}\"/" web/package.json
        if command -v npm >/dev/null 2>&1; then
            echo -e "🔨 重新编译前端静态资源以同步版本号..."
            (cd web && npm run build >/dev/null 2>&1)
        fi
        git add -A web/package.json web/dist
        git commit -m "chore(release): bump version to ${NEW_TAG}"
    fi
fi

# 3. 执行本地预检单元测试，拦截任何潜在错误
echo -e "🧪 正在执行本地预检单元测试 (CGO_ENABLED=0 go test ./...)..."
if ! CGO_ENABLED=0 go test ./...; then
    echo -e "${RED}❌ 【测试失败拦截】: 本地单元测试未全部通过，已中止发版流程！请修复后再试。${PLAIN}"
    exit 1
fi
echo -e "${GREEN}✓ 本地单元测试 100% 通过！${PLAIN}"

# 4. 检查当前本地工作区是否有未提交修改
if ! git diff-index --quiet HEAD -- 2>/dev/null; then
    echo -e "${YELLOW}⚠️  检测到当前工作区有未提交的改动，请先提交至 main 分支再打 tag！${PLAIN}"
    exit 1
fi

# 5. 创建 Tag
echo -e "🏷️ 正在创建 Git 标签: ${GREEN}${NEW_TAG}${PLAIN} ..."
git tag -a "${NEW_TAG}" -m "${MSG}"
echo -e "${GREEN}✓ 标签 ${NEW_TAG} 创建成功！${PLAIN}"

# 6. 自动推送与流水线监控 (若传入 --push 或 -p)
if [[ "$DO_PUSH" == "true" ]]; then
    echo -e "${SKY}----------------------------------------------------${PLAIN}"
    echo -e "🚀 正在自动推送 main 分支与标签 ${NEW_TAG} 到远程仓库..."
    git push origin main
    git push origin "${NEW_TAG}"
    echo -e "${GREEN}✓ 代码与标签已推送完毕！${PLAIN}"

    if command -v gh >/dev/null 2>&1; then
        echo -e "${SKY}👀 正在检索 GitHub Actions 构建流水线 (Tag: ${NEW_TAG})...${PLAIN}"
        RUN_ID=""
        for i in {1..12}; do
            sleep 3
            RUN_ID=$(gh run list --workflow="docker.yml" --branch "${NEW_TAG}" --limit 1 --json databaseId -q '.[0].databaseId' 2>/dev/null || true)
            if [[ -n "$RUN_ID" ]]; then
                break
            fi
            echo -e "${YELLOW}⏳ 等待 GitHub Actions 调度注册流水线 (重试 $i/12)...${PLAIN}"
        done
        if [[ -n "$RUN_ID" ]]; then
            echo -e "🔗 正在实时跟踪流水线 Run ID: ${GREEN}${RUN_ID}${PLAIN}"
            gh run watch "$RUN_ID"
            CONCLUSION=$(gh run view "$RUN_ID" --json conclusion -q '.conclusion' 2>/dev/null || true)
            if [[ "$CONCLUSION" == "success" ]]; then
                echo -e "${GREEN}🎉 GitHub Actions 多架构打包与 VPS 自动部署全部圆满成功！${PLAIN}"
            else
                echo -e "${RED}❌ GitHub Actions 打包流水线未成功 (状态: ${CONCLUSION})！${PLAIN}"
                echo -e "${YELLOW}💡 请运行: gh run view ${RUN_ID} --log-failed 查看错误详情并修复${PLAIN}"
                exit 1
            fi
        else
            echo -e "${YELLOW}⚠️ 未能获取到 ${NEW_TAG} 的 Run ID，请通过 'gh run list' 手动查看。${PLAIN}"
        fi
    fi
else
    echo -e "${SKY}----------------------------------------------------${PLAIN}"
    echo -e "🚀 执行以下命令推送代码、标签并使用 gh 监控流水线:"
    echo -e "${GREEN}git push origin main && git push origin ${NEW_TAG}${PLAIN}"
    echo -e "${GREEN}gh run watch \$(gh run list --workflow=\"docker.yml\" --limit 1 --json databaseId -q '.[0].databaseId')${PLAIN}"
fi
echo -e "${SKY}====================================================${PLAIN}"
