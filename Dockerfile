# syntax=docker/dockerfile:1
# Multi-stage rootless Linux container for ContextlessAI (`cx`).
# Build:  docker build -t contextlessai:latest .
# Demo:   docker run --rm contextlessai:latest demo
# Web UI: docker run --rm -p 8787:8787 -v "$HOME/.contextless:/data" \
#           -e CONTEXTLESS_ROOT=/data contextlessai:latest ui <workspace> -addr 0.0.0.0:8787

FROM golang:1.26-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/cx ./cmd/cx

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates git bubblewrap \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 cxuser \
    && useradd --uid 10001 --gid 10001 --create-home --home-dir /var/lib/cx --shell /usr/sbin/nologin cxuser \
    && mkdir -p /data \
    && chown -R cxuser:cxuser /data /var/lib/cx

COPY --from=builder /out/cx /usr/local/bin/cx

USER 10001:10001
WORKDIR /data
ENV HOME=/var/lib/cx \
    CONTEXTLESS_ROOT=/data \
    GIT_AUTHOR_NAME="ContextlessAI Vault" \
    GIT_AUTHOR_EMAIL="noreply@localhost" \
    GIT_COMMITTER_NAME="ContextlessAI Vault" \
    GIT_COMMITTER_EMAIL="noreply@localhost"

EXPOSE 8787
ENTRYPOINT ["/usr/local/bin/cx"]
CMD ["demo"]
