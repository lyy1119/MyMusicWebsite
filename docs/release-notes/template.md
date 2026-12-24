## 使用方式

### Docker（推荐）

```bash
docker pull ghcr.io/lyy1119/mymusicwebsite:{{VERSION}}
docker pull ghcr.io/lyy1119/mymusicwebsite:latest
```

推荐同时部署服务和redis

```yaml
services:
  app:
    image: ghcr.io/lyy1119/mymusicwebsite:latest
    container_name: mymusicwebsite
    restart: unless-stopped
    ports:
      - "IP:PORT:8080"
    env_file:
      - .env
    environment:
      ADDR: ":8080"
      DB_PATH: /data/app.db
      MEDIA_ROOT: /data/media
      ADMIN_DIST: /app/Admin/dist
      REDIS_URL: redis://redis:6379/0
      JWT_SECRET: ${JWT_SECRET:?请在 .env 中设置 JWT_SECRET}
      SMTP_HOST: ${SMTP_HOST:-}
      SMTP_PORT: ${SMTP_PORT:-465}
      SMTP_USER: ${SMTP_USER:-}
      SMTP_PASS: ${SMTP_PASS:-}
      SMTP_FROM: ${SMTP_FROM:-}
      DEV_MODE: "false"
    volumes:
      - ./data:/data # 将数据保存在同一目录下
    depends_on:
      redis:
        condition: service_healthy
    networks:
      - mmw

  redis:
    image: redis:7-alpine
    container_name: mymusicwebsite-redis
    restart: unless-stopped
    # 会话与验证码要能跨重启存活，按 Readme 3.2 的约定开 AOF everysec
    command: ["redis-server", "--appendonly", "yes", "--appendfsync", "everysec"]
    volumes:
      - redisdata:/data
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10
    networks:
      - mmw

networks:
  mmw:

volumes:
  redisdata:
```

env 文件参考。此外，`docker-compose.yml` 中的`environment`可以覆盖下面的环境变量：
```
# ---- HTTP ----
ADDR=:8080
DEV_MODE=false

# ---- 存储 ----
DB_PATH=./data/app.db
MEDIA_ROOT=./data/media

# ---- 缓存（生产必须配 Redis；留空则退回进程内存储，仅限本地开发）----
# 形如 redis://:password@127.0.0.1:6379/0
REDIS_URL=

# ---- 会话签名密钥（生产必填，建议 openssl rand -hex 32）----
JWT_SECRET=

# ---- 邮件发送 ----
SMTP_HOST=
SMTP_PORT=
SMTP_USER=
SMTP_PASS=
SMTP_FROM=

# ---- 管理后台 ----
ADMIN_ORIGINS=http://localhost:5174,http://127.0.0.1:5174
ADMIN_DIST=./Admin/dist
```

镜像内置 ffmpeg，支持 linux/amd64 与 linux/arm64。

### 二进制

请将同版本的**程序包和前端包**解压到同一目录。以下以 amd64 为例，arm64 设备将程序包名中的 `amd64` 换成 `arm64`。

另外，二进制文件部署也可以使用环境变量文件，Linux和Windows上的环境变量加载方式请咨询AI。

| 系统 | 程序包 | 前端包 |
| --- | --- | --- |
| Linux | `MyMusicWebsite-{{VERSION}}-linux-amd64.tar.gz` | `mymusicwebsite-web-{{VERSION}}.tar.gz` |
| Windows | `MyMusicWebsite-{{VERSION}}-windows-amd64.zip` | `mymusicwebsite-web-{{VERSION}}.zip` |

Linux 程序包保留执行权限。Windows 解压后运行对应的 `.exe`。

解压后目录结构（二进制与两个 dist 目录同级）：

```
你的目录/
├── MyMusicWebsite-{{VERSION}}-linux-amd64
├── Web/dist/...
└── Admin/dist/...
```

然后在**该目录**执行 `./MyMusicWebsite-{{VERSION}}-linux-amd64`。
程序按「当前工作目录」查找前端（`WEB_DIST` / `ADMIN_DIST` 可覆盖）。

```bash
tar -xzf MyMusicWebsite-{{VERSION}}-linux-amd64.tar.gz
tar -xzf mymusicwebsite-web-{{VERSION}}.tar.gz
JWT_SECRET=$(openssl rand -hex 32) DEV_MODE=false ./MyMusicWebsite-{{VERSION}}-linux-amd64
```

校验和见 `SHA256SUMS.txt`。

### Rainmeter 桌面歌词（Windows）

Rainmeter皮肤提供压缩文件和安装文件两种方式：

`MyMusicWebsite-rainmeter-{{VERSION}}.zip` 包含插件 `MyMusicLyrics.dll` 与皮肤
`Skins/MyMusicLyrics`（另有 README）：

1. `MyMusicLyrics.dll` 放到 Rainmeter 的 Plugins 目录（默认 `%APPDATA%\Rainmeter\Plugins`）
2. `Skins/MyMusicLyrics` 放到 Rainmeter 的 Skins 目录（默认 `%APPDATA%\Rainmeter\Skins`）
同时提供了 `MyMusicWebsite-rainmeter-{{VERSION}}.rmskin`：双击即可由 Rainmeter
的 Skin Installer 自动安装（皮肤 + 插件 DLL），装好后编辑皮肤 `Lyrics.ini` 的 `Token` 与 `Port`。

3. 编辑皮肤 `Lyrics.ini` 的 `Token`（连接密钥）与 `Port`（默认 18765）
4. 网页「设置 → 桌面歌词」启用并填入同一串连接密钥（设置只保存在本地）

### 离线导入镜像

附件里的 `mymusicwebsite-{{VERSION}}-amd64.tar.gz` 是 amd64 单架构镜像，
没有 GHCR 访问条件时可以直接：

```bash
docker load -i mymusicwebsite-{{VERSION}}-amd64.tar.gz
docker run -d -p 8080:8080 -v /srv/mmw:/data \
  -e JWT_SECRET="$(openssl rand -hex 32)" \
  ghcr.io/lyy1119/mymusicwebsite:{{VERSION}}
```
