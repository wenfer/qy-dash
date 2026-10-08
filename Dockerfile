# Stage 1: Build Frontend (React + TypeScript + Tailwind)
# Using $BUILDPLATFORM to run node build natively on builder architecture (fast, no QEMU emulation overhead)
FROM --platform=$BUILDPLATFORM node:20-alpine AS web-builder
WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build Go Backend (qy-core with embedded React SPA)
# Using $BUILDPLATFORM with Go cross-compilation (TARGETOS & TARGETARCH)
FROM --platform=$BUILDPLATFORM golang:alpine AS core-builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /app
RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY internal/ ./internal/
COPY cmd/ ./cmd/
COPY web/web.go ./web/web.go
COPY --from=web-builder /app/web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -ldflags="-s -w -X main.version=2.0.0" -o /app/bin/qy-core ./cmd/qy-core

# Cross-compile qy-agent for both linux/amd64 and linux/arm64 so qy-core can serve them directly
RUN mkdir -p /app/agents && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w -X main.version=2.0.0" -o /app/agents/qy-agent-linux-amd64 ./cmd/qy-agent && \
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
    go build -ldflags="-s -w -X main.version=2.0.0" -o /app/agents/qy-agent-linux-arm64 ./cmd/qy-agent

# Stage 3: Minimal Runtime Container
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata openssh-client curl

WORKDIR /app
COPY --from=core-builder /app/bin/qy-core /app/qy-core
COPY --from=core-builder /app/agents /app/agents
RUN cp /app/agents/qy-agent-linux-amd64 /app/qy-agent || true

# Persistent storage for SQLite database and secret keys
VOLUME ["/data"]

# Default Environment Variables
ENV LISTEN=":2026" \
    DB_PATH="/data/qy-xray.db" \
    WEB_USER="admin" \
    WEB_PASS="admin123"

EXPOSE 2026

ENTRYPOINT ["/app/qy-core"]
