# 墨水屏信息终端 · 服务端 Dockerfile（多阶段构建）
# 构建：CGO_ENABLED=0 纯静态二进制（modernc.org/sqlite 无 CGO）

# ---------- 阶段 1：构建 ----------
# BUILDPLATFORM 上交叉编译，NAS 为 arm64 时不必用 qemu 跑 Go 编译。
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64

WORKDIR /build

# 国内镜像加速
ENV GOPROXY=https://goproxy.cn,direct \
    CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH

# 先复制依赖清单，利用 Docker 层缓存
COPY go.mod go.sum ./
RUN go mod download

# 复制源码并构建
COPY . .
RUN go build -ldflags="-s -w" -o /epd-server ./cmd/server

# ---------- 阶段 2：运行 ----------
FROM alpine:3.20

# 时区数据（time 库需要）+ CA 证书（和风/词典 HTTPS 调用）
RUN apk add --no-cache ca-certificates tzdata

ENV TZ=Asia/Shanghai

WORKDIR /app

# 复制二进制
COPY --from=builder /epd-server /app/epd-server

# 数据目录（SQLite + 图片 + 固件），compose 挂载持久化
RUN mkdir -p /app/data/images /app/data/firmware

# 非 root 运行（安全）
RUN adduser -D -u 1000 epd
RUN chown -R epd:epd /app
USER epd

EXPOSE 8080

# 启动
ENTRYPOINT ["/app/epd-server"]
