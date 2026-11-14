#!/usr/bin/env bash
# ==============================================================================
# QY-DASH 规范化发版脚本
# 遵循版本号规范：
#   - 第一位 (Major): 用户未明确要求，绝对不得增加
#   - 第二位 (Minor): 无大规模重构，绝对不得增加
#   - 第三位 (Patch): 默认一律只变更第三位
# ==============================================================================

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
SKY='\033[0;36m'
PLAIN='\033[0m'

BUMP_TYPE="patch"
CONFIRM_FLAG=""
DO_PUSH="false"
MSG=""

while [[ $# -gt 0 ]]; do
    case "$1" in
        patch|minor|major)
            BUMP_TYPE="$1"
            shift
            ;;
        --confirm-refactor|--force-major)
            CONFIRM_FLAG="$1"
            shift
            ;;
        -p|--push)
            DO_PUSH="true"
            shift
            ;;
        -m|--message)
            MSG="$2"
            shift 2
            ;;
        *)
            echo -e "${RED}未知参数: $1${PLAIN}"
            exit 1
            ;;
    esac
done

# 1. 获取当前最新 Tag
LATEST_TAG=$(git tag -l 'v*.*.*' 2>/dev/null | sort -V | tail -n1 || true)
if [[ -z "$LATEST_TAG" ]]; then
    LATEST_TAG="v2.0.0"
fi

RAW_VER="${LATEST_TAG#v}"
IFS='.' read -r MAJOR MINOR PATCH <<< "$RAW_VER"

MAJOR=${MAJOR:-2}
MINOR=${MINOR:-0}
PATCH=${PATCH:-0}

echo -e "${SKY}====================================================${PLAIN}"
echo -e "${SKY}        🚀 QY-DASH 规范化版本发布辅助工具          ${PLAIN}"
echo -e "${SKY}====================================================${PLAIN}"
echo -e "📌 当前线上最新版本: ${GREEN}${LATEST_TAG}${PLAIN}"

# 2. 依据红线规则进行校验与递增
case "$BUMP_TYPE" in
    patch)
        PATCH=$((PATCH + 1))
        NEW_TAG="v${MAJOR}.${MINOR}.${PATCH}"
        echo -e "⚡ 变更类型: ${GREEN}Patch (第三位递增，日常标准发版)${PLAIN}"
        ;;
    minor)
        if [[ "$CONFIRM_FLAG" != "--confirm-refactor" ]]; then
            echo -e "${RED}❌ 【版本号规范拦截】: 无大规模重构不得增加第二位版本号！${PLAIN}"
            echo -e "${YELLOW}💡 提示: 日常新增特性、组件优化与功能迭代请默认使用 patch 发版。${PLAIN}"
            echo -e "${YELLOW}   若本次确认涉及跨模块大规模深度重构，请使用: ./scripts/release.sh minor --confirm-refactor${PLAIN}"
            exit 1
        fi
        MINOR=$((MINOR + 1))
        PATCH=0
        NEW_TAG="v${MAJOR}.${MINOR}.${PATCH}"
        echo -e "⚠️  变更类型: ${YELLOW}Minor (第二位递增，大规模重构确认)${PLAIN}"
        ;;
    major)
        if [[ "$CONFIRM_FLAG" != "--force-major" ]]; then
            echo -e "${RED}❌ 【版本号规范拦截】: 用户未明确要求，绝对不得增加第一位版本号！${PLAIN}"
            echo -e "${YELLOW}💡 提示: 主版本号受最高权限保护，必须由用户亲口明确要求后方可升级。${PLAIN}"
            echo -e "${YELLOW}   若已确认收到用户明确指示，请使用: ./scripts/release.sh major --force-major${PLAIN}"
            exit 1
        fi
        MAJOR=$((MAJOR + 1))
        MINOR=0
        PATCH=0
        NEW_TAG="v${MAJOR}.${MINOR}.${PATCH}"
        echo -e "🔒 变更类型: ${RED}Major (第一位递增，用户授权主版本代际更迭)${PLAIN}"
        ;;
esac

echo -e "🎯 即将发布的目标版本: ${GREEN}${NEW_TAG}${PLAIN}"

if [[ -z "$MSG" ]]; then
    MSG="Release ${NEW_TAG}"
fi

# 3. 自动同步 Single Source of Truth (web/package.json)
TARGET_VER="${MAJOR}.${MINOR}.${PATCH}"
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

# 4. 执行本地预检单元测试，拦截任何潜在错误
echo -e "🧪 正在执行本地预检单元测试 (CGO_ENABLED=0 go test ./...)..."
if ! CGO_ENABLED=0 go test ./...; then
    echo -e "${RED}❌ 【测试失败拦截】: 本地单元测试未全部通过，已中止发版流程！请修复后再试。${PLAIN}"
    exit 1
fi
echo -e "${GREEN}✓ 本地单元测试 100% 通过！${PLAIN}"

# 5. 检查当前本地工作区是否有未提交修改
if ! git diff-index --quiet HEAD -- 2>/dev/null; then
    echo -e "${YELLOW}⚠️  检测到当前工作区有未提交的改动，请先提交至 main 分支再打 tag！${PLAIN}"
    exit 1
fi

# 6. 创建 Tag
echo -e "🏷️ 正在创建 Git 标签: ${GREEN}${NEW_TAG}${PLAIN} ..."
git tag -a "${NEW_TAG}" -m "${MSG}"
echo -e "${GREEN}✓ 标签 ${NEW_TAG} 创建成功！${PLAIN}"

# 7. 自动推送与流水线监控 (若传入 --push 或 -p)
if [[ "$DO_PUSH" == "true" ]]; then
    echo -e "${SKY}----------------------------------------------------${PLAIN}"
    echo -e "🚀 正在自动推送 main 分支与标签 ${NEW_TAG} 到远程仓库..."
    git push origin main
    git push origin "${NEW_TAG}"
    echo -e "${GREEN}✓ 代码与标签已推送完毕！${PLAIN}"

    if command -v gh >/dev/null 2>&1; then
        echo -e "${SKY}👀 正在使用 gh 命令检索并监控 GitHub Actions 构建流程...${PLAIN}"
        sleep 5
        RUN_ID=$(gh run list --workflow="docker.yml" --limit 1 --json databaseId -q '.[0].databaseId' 2>/dev/null || true)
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
            echo -e "${YELLOW}⚠️ 未能获取到新的 Run ID，请通过 'gh run list' 手动查看。${PLAIN}"
        fi
    fi
else
    echo -e "${SKY}----------------------------------------------------${PLAIN}"
    echo -e "🚀 执行以下命令推送代码、标签并使用 gh 监控流水线:"
    echo -e "${GREEN}git push origin main && git push origin ${NEW_TAG}${PLAIN}"
    echo -e "${GREEN}gh run watch \$(gh run list --workflow=\"docker.yml\" --limit 1 --json databaseId -q '.[0].databaseId')${PLAIN}"
fi
echo -e "${SKY}====================================================${PLAIN}"
