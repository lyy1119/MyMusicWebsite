# 多阶段构建：前端静态资源 → 静态编译的 Go 单文件 → Alpine + ffmpeg 运行时。
# 对应 Readme 1.6「现场编译部署」：不提供预打包的臃肿镜像。

# ---------- 1. 管理后台静态资源 ----------
FROM node:22-alpine AS admin
WORKDIR /src/Admin
COPY Admin/package.json Admin/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY Admin/ ./
COPY Shared/ /src/Shared/
RUN npm run build

# ---------- 1b. 主站 PWA 静态资源 ----------
FROM node:22-alpine AS web
WORKDIR /src/Web
COPY Web/package.json Web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY Web/ ./
COPY Shared/ /src/Shared/
RUN npm run build

# ---------- 2. Go 静态编译（CGO 关闭，产物不依赖 libc）----------
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /out/mymusicwebsite .

# ---------- 3. 运行时 ----------
FROM alpine:3.21
# su-exec 用于「以 root 修正挂载目录属主后降权运行」
RUN apk add --no-cache ffmpeg ca-certificates tzdata su-exec \
    && addgroup -S app && adduser -S -G app app

WORKDIR /app
COPY --from=build /out/mymusicwebsite /usr/local/bin/mymusicwebsite
COPY --from=admin /src/Admin/dist /app/Admin/dist
COPY --from=web /src/Web/dist /app/Web/dist

# 入口脚本：root 启动时修正 /data 属主后降权到 app，避免绑定挂载目录不可写
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh

ENV ADDR=:8080 \
    DB_PATH=/data/app.db \
    MEDIA_ROOT=/data/media \
    ADMIN_DIST=/app/Admin/dist \
    WEB_DIST=/app/Web/dist \
    TZ=Asia/Shanghai

RUN mkdir -p /data && chown -R app:app /data /app

# 默认以 root 进入入口脚本（脚本内部会 chown /data 并 su-exec 到 app），
# 因此 -v ./data:/data 这类 root 拥有的宿主机目录也能直接使用。
USER root

EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["mymusicwebsite"]
