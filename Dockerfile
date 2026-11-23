# Minimal High-Performance Linux Runtime Container
FROM alpine:3.20

ARG TARGETARCH=amd64

# Install essential runtime tools (ssh client for optional remote management, curl for probes)
RUN apk add --no-cache ca-certificates tzdata openssh-client curl

WORKDIR /app

# Copy pre-compiled multi-arch Linux binaries directly
COPY bin/dist/${TARGETARCH}/qy-core /app/qy-dash-core
COPY bin/dist/agents /app/agents
RUN cp /app/agents/qy-agent-linux-${TARGETARCH} /app/qy-dash-agent 2>/dev/null || true && \
    ln -sf /app/qy-dash-core /app/qy-core && \
    ln -sf /app/qy-dash-agent /app/qy-agent

# Persistent storage for SQLite database and secret keys
VOLUME ["/data"]

# Default Environment Variables (No QY_ prefix)
ENV LISTEN=":2026" \
    DB_PATH="/data/qy-dash.db" \
    WEB_USER="admin" \
    WEB_PASS="admin123"

# Link container image to public documentation repository
LABEL org.opencontainers.image.title="QY-DASH" \
      org.opencontainers.image.description="Linux 节点监控 · 代理核心托管 · 声明式订阅分流转换系统" \
      org.opencontainers.image.source="https://github.com/wenfer/qy-plugins" \
      org.opencontainers.image.url="https://github.com/wenfer/qy-plugins" \
      org.opencontainers.image.documentation="https://github.com/wenfer/qy-plugins/blob/main/docs/USER_GUIDE.md"

EXPOSE 2026

ENTRYPOINT ["/app/qy-dash-core"]
