BUILD_DIR = bin
VERSION = 2.0.0
LDFLAGS = -s -w -X main.version=$(VERSION)

.PHONY: all build build-web build-core build-tui test clean build-all

all: build

build-web:
	@echo "=== 正在构建 React + TypeScript 前端产物 ==="
	cd web && npm run build

build-core:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-core ./cmd/qy-core
	@echo "✔ 构建完成: $(BUILD_DIR)/qy-core (Linux 后端守护核心，内嵌 React SPA)"

build-agent:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-agent ./cmd/qy-agent
	@echo "✔ 构建完成: $(BUILD_DIR)/qy-agent (VPS 监控采集客户端)"

build-tui:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-tui ./cmd/qy-tui
	@echo "✔ 构建完成: $(BUILD_DIR)/qy-tui (终端 TUI 客户端)"

build: build-core build-agent build-tui
	@echo "✔ 本地二进制编译完成！"

test:
	CGO_ENABLED=0 go test -v ./...

clean:
	rm -rf $(BUILD_DIR) web/dist

build-all:
	@mkdir -p $(BUILD_DIR)
	@echo "=== 正在编译 Linux 生产级 qy-core 后端发布物 ==="
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-core-linux-amd64 ./cmd/qy-core
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-core-linux-arm64 ./cmd/qy-core

	@echo "=== 正在编译 Linux 生产级 qy-agent 客户端发布物 ==="
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-agent-linux-amd64 ./cmd/qy-agent
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-agent-linux-arm64 ./cmd/qy-agent

	@echo "=== 正在编译全平台 qy-tui 客户端发布物 ==="
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-tui-darwin-arm64 ./cmd/qy-tui
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-tui-darwin-amd64 ./cmd/qy-tui
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-tui-linux-amd64 ./cmd/qy-tui
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-tui-linux-arm64 ./cmd/qy-tui
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/qy-tui-windows-amd64.exe ./cmd/qy-tui
	@echo "✔ 所有发布物已成功生成至 $(BUILD_DIR)/"
