BUILD_DIR = bin
VERSION ?= $(shell node -p "require('./web/package.json').version" 2>/dev/null || grep '"version"' web/package.json | head -1 | awk -F '"' '{print $$4}')
LDFLAGS = -s -w -X main.version=$(VERSION)

.PHONY: all build build-web build-core build-tui test clean build-all

all: build

build-web:
	@echo "=== 正在构建 React + TypeScript 前端产物 ==="
	cd web && npm run build

build-core:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-dash-core ./cmd/qy-core
	@cp -f $(BUILD_DIR)/qy-dash-core $(BUILD_DIR)/qy-core 2>/dev/null || true
	@echo "✔ 构建完成: $(BUILD_DIR)/qy-dash-core (Linux 后端守护核心，内嵌 React SPA)"

build-agent:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-dash-agent ./cmd/qy-agent
	@cp -f $(BUILD_DIR)/qy-dash-agent $(BUILD_DIR)/qy-agent 2>/dev/null || true
	@echo "✔ 构建完成: $(BUILD_DIR)/qy-dash-agent (VPS 监控采集客户端)"

build-tui:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-dash-tui ./cmd/qy-tui
	@cp -f $(BUILD_DIR)/qy-dash-tui $(BUILD_DIR)/qy-tui 2>/dev/null || true
	@echo "✔ 构建完成: $(BUILD_DIR)/qy-dash-tui (终端 TUI 客户端)"

build: build-core build-agent build-tui
	@echo "✔ 本地二进制编译完成！"

test:
	CGO_ENABLED=0 go test -v ./...

clean:
	rm -rf $(BUILD_DIR) web/dist

# 编译全套 Linux 生产分发物 (供 Docker 极速打包与单机部署)
build-dist:
	@mkdir -p $(BUILD_DIR)/dist/amd64 $(BUILD_DIR)/dist/arm64 $(BUILD_DIR)/dist/agents
	@echo "=== 正在高速交叉编译 Linux amd64/arm64 二进制 ==="
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/dist/amd64/qy-dash-core ./cmd/qy-core
	@cp -f $(BUILD_DIR)/dist/amd64/qy-dash-core $(BUILD_DIR)/dist/amd64/qy-core 2>/dev/null || true
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/dist/arm64/qy-dash-core ./cmd/qy-core
	@cp -f $(BUILD_DIR)/dist/arm64/qy-dash-core $(BUILD_DIR)/dist/arm64/qy-core 2>/dev/null || true
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/dist/agents/qy-dash-agent-linux-amd64 ./cmd/qy-agent
	@cp -f $(BUILD_DIR)/dist/agents/qy-dash-agent-linux-amd64 $(BUILD_DIR)/dist/agents/qy-agent-linux-amd64 2>/dev/null || true
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/dist/agents/qy-dash-agent-linux-arm64 ./cmd/qy-agent
	@cp -f $(BUILD_DIR)/dist/agents/qy-dash-agent-linux-arm64 $(BUILD_DIR)/dist/agents/qy-agent-linux-arm64 2>/dev/null || true
	@echo "✔ Linux 二进制已生成至 $(BUILD_DIR)/dist/"

build-all: build-dist
	@mkdir -p $(BUILD_DIR)
	@echo "=== 正在编译 Linux TUI 客户端 ==="
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-dash-tui-linux-amd64 ./cmd/qy-tui
	@cp -f $(BUILD_DIR)/qy-dash-tui-linux-amd64 $(BUILD_DIR)/qy-tui-linux-amd64 2>/dev/null || true
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-dash-tui-linux-arm64 ./cmd/qy-tui
	@cp -f $(BUILD_DIR)/qy-dash-tui-linux-arm64 $(BUILD_DIR)/qy-tui-linux-arm64 2>/dev/null || true
	@echo "✔ Linux 所有发布物已成功生成至 $(BUILD_DIR)/"

# 规范化发版 (默认仅递增第三位版本号 Patch)
release:
	@./scripts/release.sh patch

# 次版本号发版 (需大规模重构确认)
release-minor:
	@./scripts/release.sh minor --confirm-refactor

# 主版本号发版 (需用户明确指示确认)
release-major:
	@./scripts/release.sh major --force-major
