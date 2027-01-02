# MyMusicWebsite · 个人音乐站

把自己的歌曲和 MV 放在一台服务器上，在浏览器或安装后的 PWA 中收听。可以从歌单切到媒体库继续播放，也可以在 Windows 桌面上用 Rainmeter 同步显示歌词。

[快速部署](#快速部署) · [下载发行版](https://github.com/lyy1119/MyMusicWebsite/releases) · [桌面歌词](Rainmeter/README.md) · [开发文档](DEVELOPMENT.md)

## 试用

[体验演示站](https://music.demo.lycarus.cn)  
- 账号： demo
- 密码： 0yrX40fb

公开共享测试链接 https://music.demo.lycarus.cn/play/a61b77f1-f2f6-4432-b6ec-4afc096882d6

演示站由多人共用，请勿上传私人文件或填写个人信息。

## 能做什么

| 场景 | 功能 |
| --- | --- |
| 整理收藏 | 歌曲与 MV 分库、按歌手或专辑分组、编辑标签和封面、将多个 MV 关联到一首歌 |
| 上传与播放 | 批量上传、断点续传、文件去重、自动转码、音视频分离、选择音质与画质 |
| 连续收听 | 全局迷你播放器、临时队列、五种播放模式、歌单、历史续播、响度平衡、系统媒体按键 |
| 查看歌词 | 独立歌词库、LRC 同步滚动、同时间戳多行高亮、点击跳转、桌面歌词 |
| 个性化 | 明暗主题、强调色、封面背景、经典或 Dock 导航与播放条、默认音画档位 |
| 管理站点 | 账号与注册审批、配额、内容可见性、下载与播放档位限制、任务队列、审计日志 |

## 快速部署

Actions 按构建批次保留最近 3 次产物（含本次），分支和标签共用名额。单份产物最长保留 14 天，Release 附件不受影响。

### 使用仓库中的 Docker Compose

准备 Git 和带 Compose 的 Docker。以下命令在 Linux 或 macOS 终端执行。仓库中的 Compose 会从源码构建应用镜像，并启动带 AOF 的 Redis。

```sh
git clone https://github.com/lyy1119/MyMusicWebsite.git
cd MyMusicWebsite
cp .env.example .env
openssl rand -hex 32
```

将生成的随机串填入 `.env` 的 `JWT_SECRET`，后续更新时保留同一个值。配置 SMTP 后再对外开放。若未配置完整，验证码会写入服务器日志。保护好日志、凭证和备份。

```sh
docker compose up -d --build
docker compose logs --tail=80 app
docker compose exec app cat /data/admin_credentials.txt
```

首次启动会生成管理员凭证。登录 [管理台](http://localhost:8080/admin/) 检查站点设置，并在[主站](http://localhost:8080/)修改密码。远程访问时将 localhost 换成服务器地址。健康检查地址为 `/api/health`。

### 使用预构建镜像

发布版镜像内含两个前端和 FFmpeg，支持 Linux amd64 和 arm64。要沿用上面的 Redis 和卷配置，在同一目录创建 `compose.image.yml`。

```yaml
services:
  app:
    image: ghcr.io/lyy1119/mymusicwebsite:latest
```

```sh
docker compose -f docker-compose.yml -f compose.image.yml pull app
docker compose -f docker-compose.yml -f compose.image.yml up -d --no-build
```

可将 `latest` 换成已发布的固定版本标签。日常更新继续使用同一组 Compose 文件。`main` 的每次提交不一定更新 `latest`。

### 使用预编译二进制

从同一个 [Release](https://github.com/lyy1119/MyMusicWebsite/releases) 下载对应系统、CPU 的程序包（Linux 为 `.tar.gz`，Windows 为 `.zip`）和 `mymusicwebsite-web-*.tar.gz` 或 `.zip`。程序支持 Linux 和 Windows 的 amd64、arm64，**二进制不内嵌前端**。解压后从下面的工作目录启动。

```text
站点目录/
├── MyMusicWebsite-<版本>-<系统>-<架构>    # Windows 以 .exe 结尾
├── Web/dist/index.html
├── Admin/dist/index.html
├── .env
└── data/                                # 首次运行自动创建
```

将 FFmpeg 和 FFprobe 加入 PATH，在工作目录配置 `.env`，设置 `DEV_MODE=false` 和持久的 `JWT_SECRET`。Linux 程序包已保留执行权限，若解压工具丢失权限，可用 `chmod +x` 恢复。初始凭证在数据库同目录的 `admin_credentials.txt`。使用 systemd 时设置好 `WorkingDirectory` 或使用绝对路径。

## 配置与日常使用

| 变量 | 用途 |
| --- | --- |
| `APP_PORT` / `ADDR` | 仓库 Compose 的宿主机端口 / 直接运行的监听地址，默认 8080 |
| `DB_PATH` / `MEDIA_ROOT` | 直接运行默认 `./data/app.db` 与 `./data/media`，Compose 内为 `/data/app.db` 与 `/data/media` |
| `REDIS_URL` | Compose 已配置。直接运行留空会使用进程内存，重启后临时会话失效 |
| `SMTP_HOST`、`SMTP_PORT`、`SMTP_USER`、`SMTP_PASS`、`SMTP_FROM` | 邮箱验证码与注册通知 |
| `WEB_DIST` / `ADMIN_DIST` | 两个前端构建目录 |
| `FFMPEG_PATH` / `FFPROBE_PATH` | 直接运行时指定媒体工具路径 |

完整示例见 [.env.example](.env.example)。Compose 仅转发 [docker-compose.yml](docker-compose.yml) 中列出的变量，容器内路径应与挂载位置一致。

1. 在管理台配置注册开关、默认配额、访客访问及自动转码。用户可申请注册，由管理员审核，也可由管理员建号。
2. 在主站上传音频或视频，核对标题、歌手和封面。MV 默认同时保存视频和独立歌曲，也可逐个选择仅保留视频（含原声）或仅保留音频。上传后到管理台查看转码队列。
3. 在歌词库上传 LRC，再到作品编辑页关联。双语歌词请为两行写入完全相同的时间戳。
4. 在设置中选择默认音质和画质。管理台的响度目标默认是 -16 LUFS，调整后需要对已有曲目重新计算增益。大批量分析需要时间。
5. 在支持的浏览器中用 HTTPS 打开站点并安装 PWA。PWA 可预缓存应用静态文件，加载封面、歌词和播放媒体需要网络连接。Windows 桌面歌词另见 [Rainmeter 配置与安装](Rainmeter/README.md)。

### 分享前检查

- 私有作品限本人和管理员访问。共享作品对登录用户开放。全局作品在站点允许游客时可通过播放链接直接访问。
- 公开分享前检查作品可见性、允许播放的档位及下载权限。页面预览元数据与音视频流的访问控制不同，私密信息不要写入分享预览标题等字段。
- 上传权限由账号的上传限额控制：限额设为 0（或已用尽）时该账号只能收听有权限的内容并保留历史，不能上传；上传前会按文件大小与剩余配额预检，空间不够直接拒绝，服务端同样校验。歌单、历史等功能不受角色限制。

## 备份与更新

先记录当前版本和配置。停止应用写入后，将数据库目录（含可能存在的 WAL 文件）、媒体目录和 `.env` 一并备份。Compose 的应用数据在 `appdata` 卷，Redis 在 `redisdata` 卷。避免执行会删除卷的 `docker compose down -v`。

- **源码部署**在备份后执行 `git pull --ff-only` 和 `docker compose up -d --build`。
- **镜像部署**使用上面的 pull 与 up 命令。**二进制部署**同时替换程序与同版的两个静态目录，保留数据和配置。
- 重启后检查健康接口、登录、播放和上传。需要回退时核对数据库迁移兼容性，必要时恢复对应版本的数据备份。
- 从仍含听众（audience）角色的旧版本升级时：首次启动会自动把听众账号转为使用者，并把上传限额设为 0（只能收听、不能上传）。升级前仍建议先备份数据库。

## 常见问题

| 现象 | 优先检查 |
| --- | --- |
| 健康检查正常但页面 404 | 核对工作目录、两个 dist 目录和反向代理的 `/admin/` 路由 |
| 无法发送验证码 | 检查 SMTP 配置与服务日志。不要公开含验证码的日志 |
| 上传中断后无法续传 | 检查反代是否转发 HEAD、PATCH 和原始 HTTPS 协议、主机名 |
| 拖动进度无效 | 检查代理是否保留 Range 请求及 206 响应 |
| 缺少音质或视频无法播放 | 检查 FFmpeg、源文件、转码队列、档位白名单与浏览器解码能力 |
| 数据目录不可写 | 核对运行用户和挂载目录属主，尤其是手动指定容器 UID 时 |

## 参与开发

[开发指南](DEVELOPMENT.md) 介绍本地运行、源码结构、播放流程、测试和发布。[版本说明](docs/release-notes/) 记录历史发布。问题反馈请附版本、操作步骤和已脱敏的日志。

[MIT License](LICENSE)
