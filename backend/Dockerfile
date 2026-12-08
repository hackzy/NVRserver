# 构建上下文是仓库根目录：
#   docker build -f backend/Dockerfile -t nvr-nas:2.5.0 .
# 多阶段构建：静态编译 Go 后端，运行层只带 ffmpeg、MediaMTX 与 curl。

FROM golang:1.24-alpine AS builder
WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN go build -trimpath -ldflags "-s -w" -o /out/nvr-server ./cmd/nvr-server

FROM alpine:3.20 AS mediamtx
ARG MEDIAMTX_VERSION=v1.22.1
ARG TARGETARCH=amd64
RUN apk add --no-cache curl tar \
    && curl -fsSL "https://github.com/bluenviron/mediamtx/releases/download/${MEDIAMTX_VERSION}/mediamtx_${MEDIAMTX_VERSION}_linux_${TARGETARCH}.tar.gz" \
       | tar -xz -C /usr/local/bin mediamtx

FROM alpine:3.20
RUN apk add --no-cache ffmpeg tzdata ca-certificates curl \
    && adduser -D -H -u 10001 nvr
WORKDIR /app

COPY --from=builder /out/nvr-server /app/nvr-server
COPY --from=mediamtx /usr/local/bin/mediamtx /usr/local/bin/mediamtx
COPY backend/config.example.yaml /app/config.yaml
COPY backend/web /app/web
COPY index.html app.js style.css data.js /app/www/

RUN mkdir -p /app/data /record /snapshot /export && chown -R nvr:nvr /app /record /snapshot /export

ENV TZ=Asia/Shanghai \
    NVR_DB=/app/data/nvr.db \
    NVR_RECORD_ROOT=/record \
    NVR_SNAPSHOT_ROOT=/snapshot \
    NVR_EXPORT_ROOT=/export \
    NVR_WEB_ROOT=/app/www \
    NVR_FFMPEG=/usr/bin/ffmpeg \
    NVR_MEDIAMTX_BIN=/usr/local/bin/mediamtx

USER nvr
EXPOSE 8088
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8088/api/health || exit 1

ENTRYPOINT ["/app/nvr-server", "-config", "/app/config.yaml"]
