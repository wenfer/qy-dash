APP_NAME = qy-xray
BUILD_DIR = bin
VERSION = 0.1.0
LDFLAGS = -s -w -X main.version=$(VERSION)

.PHONY: all build test clean build-all

all: build

build:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME) ./cmd/qy-xray
	@echo "✔ 构建完成: $(BUILD_DIR)/$(APP_NAME)"

test:
	CGO_ENABLED=0 go test -v ./...

clean:
	rm -rf $(BUILD_DIR)

build-all:
	@mkdir -p $(BUILD_DIR)
	@echo "编译 macOS (arm64)..."
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME)-darwin-arm64 ./cmd/qy-xray
	@echo "编译 macOS (amd64)..."
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME)-darwin-amd64 ./cmd/qy-xray
	@echo "编译 Linux (amd64)..."
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME)-linux-amd64 ./cmd/qy-xray
	@echo "编译 Linux (arm64)..."
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME)-linux-arm64 ./cmd/qy-xray
	@echo "编译 Windows (amd64)..."
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME)-windows-amd64.exe ./cmd/qy-xray
	@echo "✔ 全平台发布物编译完成，输出于 $(BUILD_DIR)/"
