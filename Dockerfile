# 运行时镜像：**不在镜像里编译**。
#
# 前端产物与 Go 二进制都由 CI（或本地 make）先构建好，这里只做装配：
#   dist/docker/<arch>/mymusicwebsite   静态二进制（CGO 关闭，不依赖 libc）
#   dist/docker/<arch>/Web/dist         主站静态资源
#   dist/docker/<arch>/Admin/dist       管理后台静态资源
#
# 这样多架构构建时，arm64 只需要跑一次很小的 apk 安装，
# 不用在 QEMU 里模拟 npm ci / go build（那会拖到几十分钟甚至几小时）。
#
# 本地用法：
#   make docker-artifacts      # 构建当前平台的前端 + 二进制到 dist/docker/<arch>/
#   make docker-build          # 组装镜像（等价于上面的 + docker build）

FROM alpine:3.21

# TARGETARCH 由 buildx 按 --platform 自动注入（amd64 / arm64）；
# 直接用 docker build 时没有该变量，默认 amd64
ARG TARGETARCH=amd64

# su-exec 用于「以 root 修正挂载目录属主后降权运行」
RUN apk add --no-cache ffmpeg ca-certificates tzdata su-exec \
    && addgroup -S app && adduser -S -G app app

WORKDIR /app

COPY dist/docker/${TARGETARCH}/mymusicwebsite /usr/local/bin/mymusicwebsite
COPY dist/docker/${TARGETARCH}/mymusicwebsite-Web /app/Web
COPY dist/docker/${TARGETARCH}/mymusicwebsite-Admin /app/Admin
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh

RUN chmod +x /usr/local/bin/mymusicwebsite /usr/local/bin/docker-entrypoint.sh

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
