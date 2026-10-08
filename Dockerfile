# Minimal High-Performance Linux Runtime Container
FROM alpine:3.20

ARG TARGETARCH

# Install essential runtime tools (ssh client for optional remote management, curl for probes)
RUN apk add --no-cache ca-certificates tzdata openssh-client curl

WORKDIR /app

# Copy pre-compiled multi-arch Linux binaries directly
COPY bin/dist/${TARGETARCH}/qy-core /app/qy-core
COPY bin/dist/agents /app/agents
RUN cp /app/agents/qy-agent-linux-${TARGETARCH} /app/qy-agent 2>/dev/null || true

# Persistent storage for SQLite database and secret keys
VOLUME ["/data"]

# Default Environment Variables (No QY_ prefix)
ENV LISTEN=":2026" \
    DB_PATH="/data/qy-xray.db" \
    WEB_USER="admin" \
    WEB_PASS="admin123"

EXPOSE 2026

ENTRYPOINT ["/app/qy-core"]
