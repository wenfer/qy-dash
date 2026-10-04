# Stage 1: Build Frontend (React + TypeScript + Tailwind)
FROM node:20-alpine AS web-builder
WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build Go Backend (qy-core with embedded React SPA)
FROM golang:alpine AS core-builder
WORKDIR /app
RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY internal/ ./internal/
COPY cmd/ ./cmd/
COPY web/web.go ./web/web.go
COPY --from=web-builder /app/web/dist ./web/dist

RUN CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=2.0.0" -o /app/bin/qy-core ./cmd/qy-core

# Stage 3: Minimal Runtime Container
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata openssh-client curl

WORKDIR /app
COPY --from=core-builder /app/bin/qy-core /app/qy-core

# Persistent storage for SQLite database and secret keys
VOLUME ["/data"]

# Default Environment Variables
ENV QY_LISTEN=":2026" \
    QY_DB_PATH="/data/qy-xray.db" \
    QY_WEB_USER="admin" \
    QY_WEB_PASS="admin123"

EXPOSE 2026

ENTRYPOINT ["/app/qy-core"]
