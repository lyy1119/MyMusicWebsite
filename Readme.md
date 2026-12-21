# MyMusicWebsite · 个人音乐站

自建的音乐 / MV 站点：上传、自动转码、歌单、歌词、封面管理、分享与访客访问。
条目详情页与播放页会输出完整的页面元数据（标题、作者、专辑、封面、时长、
Open Graph / Twitter Card / JSON-LD），分享链接在社交平台有正确的预览卡片。
元数据对所有条目生效（含私有与共享），但播放内容本身仍按可见性鉴权。
后端 Go 单文件可执行程序，前端 React PWA + Ant Design 管理台，数据用 SQLite，媒体处理用 FFmpeg。

Demo: music.demo.lycarus.cn  
账号： demo  
密码： 0yrX40fb  

公开共享测试： https://music.demo.lycarus.cn/play/a61b77f1-f2f6-4432-b6ec-4afc096882d6

---

## 获取与使用

### 方式一：Docker 镜像（推荐）

镜像发布在 GitHub Container Registry，内置 FFmpeg，支持 `linux/amd64` 与 `linux/arm64`。

```bash
# 最新版本
docker pull ghcr.io/lyy1119/mymusicwebsite:latest

# 指定版本（版本号见 Releases 页面）
docker pull ghcr.io/lyy1119/mymusicwebsite:0.0.0
```

直接运行（数据与媒体文件都落在挂载的 `/data`）：

```bash
docker run -d --name mymusicwebsite \
  -p 8080:8080 \
  -v /srv/mymusicwebsite:/data \
  -e JWT_SECRET="$(openssl rand -hex 32)" \
  -e TZ=Asia/Shanghai \
  ghcr.io/lyy1119/mymusicwebsite:latest
```

或写进 `docker-compose.yml`：

```yaml
# 用法，需要repo下的example .env：cp .env.example .env && 填好 SMTP/JWT_SECRET，然后 docker compose up -d --build
services:
  app:
    image: ghcr.io/lyy1119/mymusicwebsite:latest
    restart: unless-stopped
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
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data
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

volumes:
  redisdata:

networks:
  mmw:
```
首次启动会自动建库并生成管理员账号，**初始账号密码会打印在容器日志**，
同时写入 `/data/admin_credentials.txt`（权限 0600）：

```bash
docker logs mymusicwebsite 2>&1 | grep 初始管理员
# 或
docker exec mymusicwebsite cat /data/admin_credentials.txt
```

登录后请立即在「设置 → 账号 → 登录密码」里改成自己的密码。

> **关于数据目录权限**：镜像启动时会先把 `/data`（以及 `DB_PATH` / `MEDIA_ROOT` 所在目录）
> 的属主改成镜像内的 `app` 用户，再降权运行。所以用 root 拥有的宿主机目录做绑定挂载也能直接跑。
> 如果你在 compose 里显式写了 `user:`，则跳过这一步，需要自己保证挂载目录可写：
>
> ```bash
> sudo chown -R 1000:1000 ./data    # 换成你 docker-compose 里指定的 UID
> ```
>
> 目录不可写时，程序启动会直接报「目录不可写」并提示需要 chown 的路径，不会只抛底层 SQLite 错误。

### 方式二：预编译二进制

在 [Releases](../../releases) 页面下载对应平台的文件，命名规则为
`MyMusicWebsite-<version>-<platform>-<architecture>`（Windows 带 `.exe`）：

| 平台 | 文件 |
| --- | --- |
| Linux x86_64 | `MyMusicWebsite-v0.0.0-linux-amd64` |
| Linux ARM64 | `MyMusicWebsite-v0.0.0-linux-arm64` |
| Windows x86_64 | `MyMusicWebsite-v0.0.0-windows-amd64.exe` |
| Windows ARM64 | `MyMusicWebsite-v0.0.0-windows-arm64.exe` |

#### 前端静态资源包（二进制必须配套）

**二进制本身不含前端页面**，只包含 Go 程序。同一个 Release 里另有前端资源包：

| 平台 | 文件 |
| --- | --- |
| Linux / macOS | `mymusicwebsite-web-v0.0.0.tar.gz` |
| Windows | `mymusicwebsite-web-v0.0.0.zip` |

把**二进制和前端包解压到同一个目录**（程序按「当前工作目录」查找前端）：

```
你的目录/
├── MyMusicWebsite-v0.0.0-linux-amd64     ← 二进制
├── README-放置说明.txt
├── Web/dist/...                    ← 主站（含 index.html）
└── Admin/dist/...                  ← 管理后台
```

```bash
tar -xzf mymusicwebsite-web-v0.0.0.tar.gz -C /srv/mymusicwebsite
cp MyMusicWebsite-v0.0.0-linux-amd64 /srv/mymusicwebsite/
cd /srv/mymusicwebsite
chmod +x MyMusicWebsite-v0.0.0-linux-amd64
JWT_SECRET=$(openssl rand -hex 32) DEV_MODE=false ./MyMusicWebsite-v0.0.0-linux-amd64
```

Windows（资源管理器右键解压 `.zip` 也行）：

```bat
tar -xzf mymusicwebsite-web-v0.0.0.zip
set "JWT_SECRET=换成随机字符串" && set "DEV_MODE=false" && MyMusicWebsite-v0.0.0-windows-amd64.exe
```

- 想放到别处：`WEB_DIST=/path/to/Web/dist`、`ADMIN_DIST=/path/to/Admin/dist` 指定即可
- 目录不存在时前端**不会挂载**（访问页面会 404），日志里也不会有明显报错，注意别漏解压
- 只想更新前端时，替换 `Web/dist` 与 `Admin/dist` 后刷新即可，不用重新下载二进制
- 本地也可以自己打一份：`make web-package` → `dist/mymusicwebsite-web-<版本>.tar.gz` / `.zip`

媒体处理依赖系统已安装的 ffmpeg / ffprobe（`FFMPEG_PATH` / `FFPROBE_PATH` 可指定路径）。
下载后用 `SHA256SUMS.txt` 校验完整性。

#### 直接运行二进制时的环境变量

程序有两种配置来源，**进程环境变量优先**：

1. 进程环境变量（下面各 shell 的写法）
2. **当前工作目录**下的 `.env` 文件（自动加载，可 `cp .env.example .env` 后修改）

支持的全部变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `ADDR` | `:8080` | 监听地址 |
| `DB_PATH` | `./data/app.db` | SQLite 数据库路径（目录会自动创建） |
| `MEDIA_ROOT` | `./data/media` | 媒体文件目录 |
| `JWT_SECRET` | 空 | 会话签名密钥，**生产必填**，建议 `openssl rand -hex 32` |
| `DEV_MODE` | `true` | **生产务必设为 `false`**（开发模式会放宽 CORS、验证码打印到日志） |
| `REDIS_URL` | 空 | 形如 `redis://:密码@127.0.0.1:6379/0`；留空退回进程内存，仅适合单实例 |
| `WEB_DIST` | `./Web/dist` | 主站静态资源目录 |
| `ADMIN_DIST` | `./Admin/dist` | 管理后台静态资源目录 |
| `ADMIN_ORIGINS` | `http://localhost:5174,http://127.0.0.1:5174` | 管理后台允许的来源（逗号分隔） |
| `SMTP_HOST` | 空 | 邮件服务器 |
| `SMTP_PORT` | `465` | 邮件端口（SSL） |
| `SMTP_USER` / `SMTP_PASS` | 空 | 发信账号 / 密码 |
| `SMTP_FROM` | 同 `SMTP_USER` | 发件人 |
| `FFMPEG_PATH` / `FFPROBE_PATH` | 空 | 显式指定 ffmpeg / ffprobe 路径；留空则从 `PATH` 查找 |

**bash / zsh（Linux、macOS、WSL）**

```bash
# ① 只在这一次命令生效
JWT_SECRET=abcdef DEV_MODE=false ./MyMusicWebsite-v0.0.0-linux-amd64

# ② 当前终端会话内都生效
export JWT_SECRET=abcdef
export DEV_MODE=false
./MyMusicWebsite-v0.0.0-linux-amd64

# ③ 用 .env（推荐，和 docker compose 共用同一份）
cp .env.example .env && vi .env
./MyMusicWebsite-v0.0.0-linux-amd64
```

**PowerShell（Windows）**

```powershell
# ① 只在这一次命令生效（同一行用分号）
$env:JWT_SECRET="abcdef"; $env:DEV_MODE="false"; .\MyMusicWebsite-v0.0.0-windows-amd64.exe

# ② 当前 PowerShell 会话内都生效
$env:JWT_SECRET = "abcdef"
$env:DEV_MODE   = "false"
.\MyMusicWebsite-v0.0.0-windows-amd64.exe

# ③ 写入用户环境变量（之后新开的终端都生效，需要重新打开终端）
[Environment]::SetEnvironmentVariable("JWT_SECRET", "abcdef", "User")

# 查看当前值
$env:JWT_SECRET
```

**cmd（Windows 命令提示符）**

```bat
REM ① 只在这一次命令生效（同一行用 && 连接）
set "JWT_SECRET=abcdef" && set "DEV_MODE=false" && MyMusicWebsite-v0.0.0-windows-amd64.exe

REM ② 当前 cmd 窗口内都生效
set "JWT_SECRET=abcdef"
set "DEV_MODE=false"
MyMusicWebsite-v0.0.0-windows-amd64.exe

REM ③ 写入用户环境变量（之后新开的窗口都生效）
setx JWT_SECRET "abcdef"
```

**容易踩的坑**

- `set "KEY=VALUE"` 一定要用引号包住整行：写成 `set KEY = VALUE` 时，`KEY` 和 `VALUE` 会**带上空格**，程序读到的就是不正确的值。
- `.env` 是按**当前工作目录**找的，不是可执行文件所在目录。用 systemd / 计划任务启动时，要么设 `WorkingDirectory`，要么直接把变量写进服务定义。
- `.env` 只支持 `KEY=VALUE` 与整行 `#` 注释；**不要把注释写在值的后面**（`ADDR=:8080  # 注释` 会把注释当成值的一部分）。
- `.env` 里的值两侧的引号会被去掉（`KEY="v"` 等价于 `KEY=v`），但变量引用（`${VAR}`）不会被展开。
- 已存在的环境变量**不会**被 `.env` 覆盖，所以「临时用环境变量试一下、长期靠 `.env`」可以并存。
- Windows 上如果没把 ffmpeg 放进 `PATH`，请显式设置 `FFMPEG_PATH` 与 `FFPROBE_PATH`（转码、封面、时长探测都依赖它们）。

### 方式三：从源码构建

```bash
make frontend-build   # 构建 Web 与 Admin
make build            # 编译 Go 单文件
make docker-build     # 一键构建镜像（容器内编译前端 + Go）
make docker-build-prebuilt  # 装配式构建（复用已构建产物，更快）
docker compose up -d --build   # 或在本地构建镜像
```

### 构建产物（每次 main 更新）

推送到 `main` 时 CI 会产出两类可下载文件，在 **Actions → 对应运行记录 → Artifacts** 里：

| 产物 | 内容 |
| --- | --- |
| `MyMusicWebsite-<version>-<arch>-<goos>` | 各平台二进制（linux/windows × amd64/arm64） |
| `mymusicwebsite-<version>-amd64-image` | 镜像 tar.gz，下载后 `docker load -i` 即可本地测试 |

<version> 形如 `main-1daaf1d`。镜像 tar 用法：

```bash
docker load -i mymusicwebsite-main-1daaf1d-amd64.tar.gz
docker images | grep mymusicwebsite
docker run -d -p 8080:8080 -v /srv/mmw:/data -e JWT_SECRET="$(openssl rand -hex 32)" \
  mymusicwebsite:main-1daaf1d
```

打标签发布时，同样的二进制与镜像 tar 会作为 Release 附件提供，同时镜像推送到 GHCR。

### 发布新版本（维护者）

`main` 每次更新会自动编译多平台二进制并构建镜像（不发版）；打标签才会发布：

```bash
git tag -a v0.0.0 -m "首个版本"
git push origin v0.0.0
```

CI 会：跑单测 → 编译 4 个平台二进制 → 推送多架构镜像到 `ghcr.io/lyy1119/mymusicwebsite`
（镜像标签同时打 `v0.0.0`、`0.0.0`、`latest`）→ 创建 GitHub Release（附二进制与 `SHA256SUMS.txt`）。

> 标签统一用 `v` 前缀（`v0.0.0`、`v1.2.3`）；二进制文件名里的 `<version>` 就是标签名，
> 所以会是 `MyMusicWebsite-v0.0.0-linux-amd64` / `MyMusicWebsite-v0.0.0-windows-amd64.exe`。

---


### 一、 项目需求详细定义

#### 1.1 用户与角色权限系统

项目主要面向个人及小规模群体，采用**邀请/审核制**：访客可在登录页「申请注册」填写邮箱与想要的用户 ID，
提交后会通知所有管理员，由管理员在后台「注册审核」里同意或拒绝；
通过后即可用邮箱验证码登录，并在设置里自行设置密码。
每个用户拥有唯一 ID（handle），可作昵称，也可作为登录方式。
自助注册由后台「站点设置 → 开放注册」开关控制（默认开放；关闭后访客提交会被拒绝，
注册页会直接提示当前未开放，只能由管理员在「用户管理」里建号）。

* **管理者 (Admin)**：
  * 管理用户账号（创建、删除）。
  * 管理全站上传内容，出于内容安全考虑，可修改上传音乐的备注或直接删除内容。
  * 设定“使用者”角色的上传限额（设定为 `-1` 代表无限制）。
  * 配置全站默认的自定义 UI 样式（用于同好会等特定圈子展示）。
  * 项目初始化部署时，系统自动随机生成默认 Admin 的 ID 和密码。

* **使用者 (User)**：
  * 通过邮箱号或者id登录，可修改id。
  * 可以手动上传音视频文件。
  * 可以创建及管理个人歌单，接受他人分享。
  * 支持自定义个人的 UI 样式。

* **听众 (Audience)**：
  * 通过邮箱号或者id登录，不可修改id。
  * 仅能以歌单形式听取他人分享的内容，不支持上传和独立建单。
  * 保留收听历史（最近播放、断点续播位置、播放次数），这是听众找回内容的主要入口。
  * 支持自定义个人的 UI 样式。

#### 1.2 认证与安全生命周期

系统实施以邮箱为核心的最高安全级别鉴权流。

* **账户创建与引导**：由管理员手动创建账号后，系统自动通过邮件发送包含系统引导提示的通知至用户邮箱，此时账号处于无密码、无 TOTP 的初始状态。
* **首次登录与初始化**：用户初次访问必须且仅能通过“邮箱验证码”进行登录。验证成功后，用户可以在设置页自行设定常规登录密码或绑定 TOTP（时间同步动态密码）。
* **日常登录支持**：支持密码登录、TOTP 登录，以及无密码登录（无密码登录仅依赖邮箱验证码或 TOTP）。
* **敏感操作二次校验**：邮箱验证码具有最高安全级别，任何修改密码、删除密码、修改或解绑 TOTP 的操作，均强制要求通过邮箱验证码进行二次验证。

> **本阶段范围说明**：TOTP 双因素认证暂缓实现，登录仅支持邮箱验证码与密码两种方式；邮箱验证码与会话 Token 的存放介质改为 Redis（见第三节 3.2）。

#### 1.3 内容上传与媒体管理

* **音视频分离**：上传视频时，上传队列里每个视频条目都有一个「分离音频」复选框（默认勾选），
  勾选时会把视频的音频抽出另存为独立的歌曲条目；取消勾选则只建 MV 条目。
* **自动转码**：管理后台「站点设置 → 自动转码」可关闭上传后的自动转码
  （关闭后不会自动生成 AAC 档位 / 网页版视频清晰度，需要时可在条目里手动重新转码）。
  转码任务串行执行：同一时间只运行一个 ffmpeg（后台「强制重转」排队的上千个任务也逐个处理）。
* **自动向下转码**：上传音频或从视频提取音频时，按码率判定所属档位，再把源文件转码成更低的档位。
  音质区间（按上传文件码率）与转码目标码率如下：

  | 档位 | 上传码率区间 | 转码目标 |
  | --- | --- | --- |
  | 流畅（fluent） | (0, 98] kbps | 98 kbps AAC |
  | 标准（standard） | [128, 192] kbps | 192 kbps AAC |
  | 高品质（hq） | (192, 320] kbps | 320 kbps AAC |
  | 无损（lossless） | [700, 1411] kbps | FLAC 16bit/44.1kHz |
  | Hi-Res（hires） | [1500, +∞) kbps | FLAC 24bit/48kHz（约 1500kbps） |

  * 上传文件的码率落在哪个区间就算哪个档位；**没落在任何区间**（(98,128)、(320,700)、(1411,1500)）
    时取相邻更低一档（该档位由源文件本身充当），并标记为原声
  * 转码只生成比源档位更低的档位，目标码率为各区间上限；
    Hi-Res 源例外：即使源本身就是 Hi-Res，也会再转一个目标约 1500kbps 的 Hi-Res
  * **原声（original）**：每个有源音频文件的条目都多出「原声」一档，指向原文件；
    原声可以手动在菜单里选择、可以下载，但**不参与「默认音质」的判断与回退**
    （默认音质设置里也只有 流畅/标准/高品质/无损/Hi-Res 五档）
  * **FLAC 源**：所有转码产物统一用 Ogg 容器 —— 无损文件转 Ogg FLAC（16bit/44.1kHz）、
    Hi-Res 转 Ogg FLAC（24bit/48kHz）、有损档位转 Ogg Vorbis（98/192/320 kbps）。
    另外 FLAC 源会额外转一份「自身档位」的 Ogg（无损/Hi-Res → Ogg FLAC，码率不变；
    有损档 → 该档码率的 Ogg Vorbis）；若 FLAC 码率没落在任何区间，则按相邻更低档向下转成 Ogg
  * 手动「重新转码」时会先删掉旧的转码产物，再按当前规则重新判定源档位并转码
    （后台「强制重转」会清理全部音频转码产物后重转，历史条目的档位也会随之对齐） 
* **智能解析与封面处理**：自动尝试解析音频的封面与 meta 信息（支持手动替换选项）。封面图片自动处理并保存为 512x512（大图展示）和 64x64（小图展示）两种尺寸的文件。
* **文件关联系统**：视频需与分离出的各音质音频保持关联，音频需与歌词文件（支持手动上传关联）及封面图片保持关联。
* **去重与垃圾回收 (GC)**：
  * 基于文件哈希值（如 SHA-256）计算，若重复则实现秒传，直接复用底层现有内容以节约空间。
  * 底层物理文件维护 `Ref_Count`（引用计数）字段，当上层逻辑实体（歌曲/视频）被删除或替换导致引用计数降为 0 时，系统自动清理真实物理文件。

#### 1.4 分享交互机制

* **分享类型**：提供“分享码定向分享”与“全局共享”两种模式。全局共享内容对所有已登录用户可见。
* **游客限制**：暂不对非注册用户（未登录访客）提供分享查看功能，但系统底层保留后续拓展该能力的接口。

#### 1.5 前端界面与 UI 引擎

* **核心页面**：主页（唯一允许任何人公开访问的欢迎页面）、登录页、管理员管理页、使用者上传页、音乐/MV 选择库、音乐/MV 播放页（包含歌词展示）。
* **PWA 与轻量化**：采用 PWA（Progressive Web Apps）技术支持用户直接“安装”为桌面/移动端应用。页面 DOM 与 CSS 追求极简，最小化 JS 依赖，以保障低性能设备的流畅加载与兼容。
* **下载**：条目所有者可开放下载；下载弹窗里除各档位音频/视频文件外，
  还可以勾选「同时下载歌词」与「同时下载封面（512×512）」。
* **默认音质 / 默认画质**：不再提供「自动」码率档。开始播放新作品时使用用户设置的默认音质与默认画质
  （在「设置 → 播放」标签页里切换）：
  * 默认音质：高品质（初始值，未设置过的用户即为高品质）；可选 Hi-Res / 无损 / 无损 Ogg / 高品质 / 流畅
  * 默认画质（MV）：1080p（初始值）；可选 1080p / 720p / 480p / 原画
  * 若该作品没有对应档位（或该档位已被上传者关闭），会自动选取其可用的最高码率
  * 音量只保存在浏览器本地（localStorage），不上传服务器
* **播放状态与自动播放**：
  * 播放会话保存在浏览器 sessionStorage（仅当前标签页，刷新保留、关闭标签页清除）：
    记录是否正在播放、当前曲目、进度、队列与码率
  * 刷新页面后：原来在播放 → 自动继续播放（无论当前停留在哪个页面）；
    原来已暂停 → 恢复为暂停状态，不会突然出声
  * 进入播放详情页时不再无条件自动播放：只有「点播放 / 看 MV / 继续播放 / 播放全部」
    这类明确意图，或者全局播放器当前本来就在播放（例如从共享链接进入时自己正在听歌）才会起播；
    直接打开分享链接且当前没有播放时，只展示详情，不自动出声
  * 浏览器前进/后退回到播放页时按「导航前的播放状态」决定：导航前在播放就继续播放、
    导航前已暂停就保持暂停；不会因为后退/前进而重新起播（播放意图只在点击入口的当下有效）。
    若正在播放的是另一首，播放页会直接跟到正在播放的那首
  * 若浏览器自动播放策略拦截了刷新后的续播，会保持暂停并在控制台记录原因，点一下播放即可
* **歌单自动封面**：歌单没有自定义封面时，自动取歌单里排在最上面（position 最小）
  的那首歌的封面；若它没有封面则取后面第一个有封面的条目；都没有则显示占位图标
* **加入歌单**：弹层默认不选中任何目标（包括「当前播放列表」），需要手动点选
* **受限的自定义主题系统**：
  * 内置基础的“白色”与“黑色”两套主题样式。
  * 提供主题自定义能力，允许用户调整背景、颜色、元素布局与外观。
* **安全隔离**：只允许上传 CSS 文件和补充性质的 JSON 配置文件，从根本上禁止上传 JS 脚本以杜绝 XSS 风险。
* **生效范围**：登录页等公共可访问网页保持全局隔离，不受任何自定义样式的覆盖和干扰。

> **本阶段范围说明**：个性化主题（用户自定义 CSS/JSON 上传、管理员配置全站默认样式）暂缓实现，先只内置“白色”“黑色”两套主题，不开放自定义入口（见第三节 3.1）。

#### 1.6 部署架构与底层设计

* **数据库设计原则（实体与介质分离）**：
  * 采用分离式设计：将业务逻辑实体（`Songs` 歌曲元数据表）与底层物理介质（`Files` 物理文件表）拆分。
  * 通过 `Media_Relations`（媒体关联表）将多个不同音质的音频文件、MV 视频文件、歌词等关联至同一个逻辑歌曲 ID 下。
* **部署模式 (现场编译部署)**：采用 Docker-First 理念，默认进行现场编译（Build from source），不提供打包好的臃肿镜像。
* **后端**：Go 语言单文件可执行程序，通过 Alpine 基础镜像部署。镜像构建阶段通过 `apk add ffmpeg` 安装音视频处理底层依赖。
* **前端**：React 编译为静态 HTML/JS/CSS 文件，通过 Nginx 镜像部署托管。
* **路由代理**：默认前后端同服务器部署，Nginx 处理前端路由并通过统一前缀（如 `/api`）反向代理至后端，同时保留指定后端地址以实现完全分离部署的选项。
* **环境参数注入 (`Environment`)**：所有核心配置（如 SMTP 邮件服务器参数、自定义音频物理存储路径等）均要求能通过 Docker 的环境变量直接指定。

> 开发实现细节（目录结构、数据模型、后端分层与命名约定、核心流程、全部接口说明）
> 见根目录 [`DEVELOPMENT.md`](./DEVELOPMENT.md)。

### 二、 涉及的技术栈总览

根据上述需求与架构设计，项目的技术栈清单如下：

#### 2.1 前端技术栈 (Frontend)

* **核心框架**：React.js 
* **应用特性**：PWA (Progressive Web App) + Service Worker 
* **样式与状态**：纯原生 CSS 变量注入（用于主题引擎）、受控的 JSON 配置解析、轻量级状态管理（如 Zustand 或 Context API） 
* **媒体播放内核**：HTML5 原生 `<audio>` / `<video>` 结合 Range Requests 缓冲控制 
* **部署托管**：Nginx (Alpine) 处理静态资源与反向代理 

#### 2.2 后端技术栈 (Backend)

* **核心语言**：Go (Golang) - 负责高并发 API 响应、数据库读写、文件切片流传输 
* **数据库**：SQLite (默认嵌入式使用，通过 ORM 或接口层保留向 MySQL/PostgreSQL 迁移的拓展性) 
* **媒体处理引擎**：FFmpeg (通过 `os/exec` 在 Go 后端异步调度调用) 
* **上传通道**：小文件走单次 multipart；大文件（> 32 MB）走 tus 1.0 断点续传，Go 侧内嵌 tusd 处理（MIT，不额外部署进程） 
* **认证机制**：基于 JWT/Session 的会话管理（会话 Token 与邮箱验证码存放于 Redis）、SMTP 邮件发送服务；TOTP 算法库暂缓引入 

#### 2.3 运维与基础设施 (DevOps & Infra)

采用容器化部署，但是也提供可执行程序直接部署的可能。

* **容器化**：Docker & Docker Compose 
* **基础镜像**：Alpine Linux (用于运行 Go 可执行文件并安装 FFmpeg 依赖) 
* **存储机制**：Docker Volume 宿主机目录挂载 (物理分离媒体文件与数据库 `.db` 文件)
* **缓存与临时态**：Redis (承载邮箱验证码、会话 Token、限流计数等短生命周期数据，开启 AOF 持久化)

### 三、 开发范围与存储决策调整

> 本节记录对前文需求的裁剪与实现约定，与上文冲突时以本节为准。

#### 3.1 本阶段暂缓的功能

* **TOTP 双因素认证**：暂不实现。登录仅支持「邮箱验证码」与「密码」两种方式；`users` 表的 `totp_secret`、`totp_enabled` 字段与 `totp_recovery_codes` 表保留为占位结构，后续启用时以非破坏性迁移补上，不影响既有数据。
* **个性化主题**：暂不实现。仅提供内置「白色 / 黑色」两套主题（跟随 `user_preferences.color_scheme`），不开放用户自定义 CSS/JSON 上传，也不开放管理员配置全站默认样式；`themes` 表保留为占位结构，待后续启用。

#### 3.2 认证类数据改用 Redis

邮箱验证码与会话 Token 属于短生命周期、高频读写、允许失效后重登的数据，统一存放于内存数据库 Redis，不落 SQLite：

| 用途 | 键 | 类型 | TTL |
| --- | --- | --- | --- |
| 邮箱验证码 | `auth:code:{purpose}:{email}` | HASH（code_hash / attempts / max_attempts） | 10 分钟 |
| 验证码发送限流 | `auth:code:ratelimit:{email}` | STRING（计数） | 60 秒 |
| 会话元数据 | `auth:session:{jti}` | HASH（user_id / auth_method / ua / ip） | 7 天 |
| 刷新令牌映射 | `auth:refresh:{token_hash}` | STRING（对应 jti） | 30 天 |
| 令牌吊销黑名单 | `auth:revoked:{jti}` | STRING | 令牌剩余有效期 |
| 登录失败锁定 | `auth:login_fail:{email}` | STRING（计数） | 15 分钟 |
| 通用接口限流 | `ratelimit:{ip}:{route}` | STRING（计数） | 1 分钟 |

约定：

* SQLite 只保存长期业务数据（用户、内容、歌单、审计、任务队列），认证临时态一律不入库。
* Redis 必须开启 AOF 持久化（`appendfsync everysec`），保证重启后未过期的登录态不丢；极端情况下最多容忍 1 秒写入丢失。
* Redis 不可用时降级为「所有人需重新登录、暂时无法发送验证码」，不影响业务数据完整性；相关接口应返回明确错误而非 500。
* 所有键统一使用 `auth:` / `ratelimit:` 前缀；连接串、密码、DB 号通过环境变量注入（如 `REDIS_URL`），不写死在代码或镜像里。

#### 3.3 与数据库结构的一致性

* `schema.sql`（schema v4）已同步调整：移除 `email_codes`、`sessions` 两张表；`themes`、`totp_recovery_codes` 以及 `users` 的 TOTP 字段均标注为「暂缓 / 预留」占位；新增 `listen_history` 承载收听历史；`files` 增加 `uploaded_by` 记录首个上传者（秒传不改写、不重复计费）。

#### 3.4 大文件上传

* 超过 32 MB 的音视频一律走分片上传，采用 tus 1.0 协议（接口 `/api/media/uploads`），Go 侧内嵌 tusd handler，不额外部署进程、不引入对象存储。
* 分片建议 5–10 MB；客户端断线后按 `HEAD` 返回的 `Upload-Offset` 续传，不会重头再传。
* 上传会话与偏移状态存 Redis（`upload:{id}`），24 小时内未完成的会话自动过期并清理临时分片。
* 收尾阶段流式计算 SHA-256 并 ffprobe 探测：命中 `files.sha256` 即秒传复用、不计入配额；否则落库并结算配额。

#### 3.5 游客与历史记录

* 游客（未登录访客）访问分享**暂不实现**，与 1.4 节一致：`shares.allow_guest` 字段仅作为后续拓展的占位，当前所有分享内容都要求登录后访问。
* 收听历史面向全部角色开放，听众（Audience）借此找回他人分享的内容；历史按「每人每曲一条」UPSERT 存储，不做逐次播放的流水记录。

> CI：`.github/workflows/build.yml` 在每次 main 更新时编译多平台二进制并构建镜像（不发版），
> 打 `v*` 标签时自动发布 Release。详见 [`DEVELOPMENT.md`](./DEVELOPMENT.md) 第 6.3 节。

### 四、 本地开发与运行

#### 4.1 后端（Go + SQLite，Redis 可选）

```bash
cp .env.example .env    # 按需填写 SMTP / REDIS_URL / JWT_SECRET
make run                # 或 go run .
```

* 首次启动自动建库并执行 `schema.sql`，同时随机生成初始管理员（Readme 1.1 的要求），
  凭证打印在标准输出并写入 `data/admin_credentials.txt`（已 gitignore，登录后请立即改密码）。
* 未配置 SMTP 时验证码打印到日志；未配置 `REDIS_URL` 时退回进程内存储（仅限本地开发，
  重启即丢失登录态）。
* 数据库与媒体文件默认落在 `./data/`，可用 `DB_PATH` / `MEDIA_ROOT` 覆盖。

#### 4.2 管理后台（React + Ant Design，非 PWA）

```bash
make admin-install
make admin-dev          # http://localhost:5174，/api 由 Vite 代理到 :8080
```

管理后台是独立 SPA，不做 PWA（无 service worker / manifest），与面向听众的主站前端分离。

#### 4.3 构建与部署

```bash
make build              # 单文件可执行程序 mymusicwebsite
make admin-build        # 产物 Admin/dist，后端会自动托管在 /admin/
```

后端启动时若检测到 `Admin/dist`，会把它挂在 `/admin/` 下（`ADMIN_DIST` 可改路径），
因此小规模部署可以只跑一个进程；生产环境仍推荐 Nginx 托管静态资源并反代 `/api`。

#### 4.4 文件上传

两条通道，按大小自动选择：

| 通道 | 接口 | 适用 |
| --- | --- | --- |
| 单次上传 | `POST /api/media/upload`（multipart，字段 `file`） | ≤ 32 MB 的音频、歌词、封面 |
| 分片续传 | `POST /api/media/uploads` 创建 → `PATCH` 逐片 → `GET .../result` | 大于 32 MB 的音视频，基于 tus 1.0 协议，断点续传 |

* 去重：按 SHA-256 秒传，命中已有文件直接复用，不重复占用空间也不计入配额。
* 落盘：`MEDIA_ROOT/ab/cd/<sha256><ext>`，内容寻址，便于备份与迁移。
* 元数据：有 `ffprobe` 时自动写入时长、码率、编码、采样率、位深、声道与分辨率；未安装时跳过探测，上传照常成功。
* 配额：`users.upload_limit_bytes = -1` 表示无限制；听众角色（audience）不允许上传。
* 上传但尚未挂到媒资条目的文件 `ref_count = 0`，不会立刻被 GC（只有引用计数从正数降到 0 才会标记 `orphaned_at`）。

管理台已内置上传页（`/admin/upload`）：小文件直传、大文件自动切到 tus 分片并支持暂停 / 继续 / 取消，完成后显示秒传结果与 `file_id`。
上传成功后默认**自动创建媒资条目**（页面上有开关），省去手动点一次的步骤。

#### 4.5 Docker 本地编译部署

```bash
cp .env.example .env        # 至少设置 JWT_SECRET（openssl rand -hex 32）
docker compose up -d --build
```

* 多阶段构建：`node:22-alpine` 构建管理台 → `golang:1.27-alpine` 静态编译（`CGO_ENABLED=0 -trimpath -ldflags "-s -w"`）→ `alpine:3.21` 运行时安装 ffmpeg，镜像内不需要 Go / Node。
* `redis` 服务开启 AOF（`appendfsync everysec`），承载验证码与会话；容器重启后未过期的登录态仍可用。
* 数据落在 `appdata` 卷（`/data`：SQLite 与媒体文件）与 `redisdata` 卷，重建容器不丢数据。
* 首次启动仍会随机生成管理员，凭证写入容器内 `/data/admin_credentials.txt`，可用
  `docker compose exec app cat /data/admin_credentials.txt` 查看。
* 不用 Docker 也可以 `make build` 得到静态单文件（约 15 MB），直接跑在 Alpine + ffmpeg 上。

#### 4.6 元数据识别与建条目

上传只是把文件落成了「物理介质」，还需要创建**条目**（`media_entries`）才算入库为歌曲/MV：

| 能力 | 说明 |
| --- | --- |
| 自动识别 | 读取内嵌标签（ID3v1/v2、MP4/M4A、FLAC、Vorbis）拿标题/艺术家/专辑/年份/曲目号/流派；没有标签时用「艺术家 - 标题」形式的文件名兜底 |
| 技术元数据 | ffprobe 提供时长、码率、编码、采样率、位深、声道与分辨率（未安装则跳过，不影响建条目） |
| 音质推断 | FLAC/ALAC/APE/WAV 且位深 >16 或采样率 >48k → `hires`；无损 16bit/44.1k → `lossless`；有损 ≥192kbps → `hq`；其余 → `fluent` |
| 封面 | 内嵌封面或单独上传的图片，中心裁切后自动生成 512×512（`cover_large`）与 64×64（`cover_small`）两份 PNG，按内容哈希去重入库 |
| 音视频分离 | 上传 MV 且环境有 ffmpeg 时，抽出 AAC 192k（faststart）音轨，**单独建成一个歌曲条目**，与 MV 互不关联：可以分别归属、分别加入歌单 |
| 后台转码 | **上传完成即入队转码**，由后台 worker 执行，播放端不等待、也不提示「正在转码」：视频生成三档清晰度（capped-CRF，上限：1080p 2.2 Mbps / 720p 1.3 Mbps / 480p 0.7 Mbps；实测合成最坏画面下 1080p 2.08 Mbps、720p 1.24 Mbps、480p 0.57 Mbps）。播放默认 **720p**，可手动切高清/流畅；原始文件永不被修改，作为「原画」档保留（仅当用户主动选择或没有任何转码产物时才会被播放），浏览器开启「省流量」或 2G/3G 网络时自动降档，无损/Hi-Res 音频生成 AAC 320k（`hq`）、128k（`fluent`）两档（统一重采样 48kHz），
以及一档 **Ogg 封装的 FLAC**（`lossless_ogg`，只换容器不重量化，位深/采样率原样保留，
对裸 .flac 接受度差的浏览器更友好）；所有产物都作为同一实体下的关联（`media_relations`），播放页与小播放器可直接切换码率/清晰度。历史内容用 `POST /api/admin/maintenance/transcode` 批量补齐；加 `?force=1`（管理端「强制重转」）会**重新编码并替换**网页版产物，原始视频文件始终不动。管理台的「强制重转」**只对表格里勾选的条目生效**（不再全库重转） |
| 资源文件统一管理 | 音频、视频、封面、歌词全部是 `files` 表里的记录（`kind` 区分种类），按 SHA-256 去重；条目通过 `media_relations` 引用它们，因此同一份文件被多个条目复用只占一份空间 |
| 回收站 | 删除条目后关联解除、文件引用计数归零，进入回收站；超过 `gc_retention_hours`（默认 24 小时）后由后台 GC 协程真正删除物理文件，期间被重新引用则自动取消回收 |
| 歌词编码 | 歌词常是 GB2312/GBK：登记时会自动探测编码（UTF-8 / GB18030 / Big5 / UTF-16，带 BOM 也认），**读取时统一转成 UTF-8 输出**；单份歌词可手动指定编码，管理端设置里也有全局默认（`lyrics_encoding`） |
| 歌词库 | 歌词文件（.lrc/.txt）单独成库，**不会**被当成歌曲建条目（上传后自动登记到歌词库）：登记、改名、**私密/公开**两种可见性；文件按 SHA-256 去重，同一文件可被多个条目复用。条目所有者可在编辑里指定用哪份歌词 |

MV 与歌曲关联：条目所有者可以把一个或多个 MV 挂载到某首歌曲（挂在歌曲侧的列表里，可逐个解除）；
音乐播放页会出现「看 MV」入口 —— 只挂了一个时直接跳转，挂了多个时弹出选择框。

可见性：条目默认 **公开共享**（上传后的初始状态），可改为 **仅用户**（登录用户可见）或 **私人**（只有自己可见）。
「我的条目」每行都带复选框（类似资源管理器），工具栏有全选框（全选当前筛选下的**全部**条目，
不只是已加载的一页）、共享状态与是否允许下载的批量设置控件以及批量删除
（`POST /api/media/entries/batch-update`）。

底部 dock（导航 dock / 迷你播放器）通过 `--dock-h` 变量把自己的高度暴露出来：
页面可滚动内容的底部会留出 dock 高度 + 间隔，吸底控件也会自动浮到 dock 上方，不会被遮挡。

归属与私有：条目的 `owner_id` 决定「私人」的可见范围——私人条目只有归属人（与管理员）能看见。
管理台可以在编辑弹窗里把条目**转移给指定用户**（`PATCH /api/media/entries/{id}` 的 `owner_id`，仅管理员可用），
配合 `visibility=private` 就是「分配给某人私有」。

接口：`POST /api/media/entries/preview` 只识别不落库（前端用来预填表单），`POST /api/media/entries` 创建条目。管理台「媒资库」页提供手动建条目与编辑，上传完成后也可直接对刚上传的文件建条目。

依赖说明：标签解析用 `github.com/dhowden/tag`，缩放用 `golang.org/x/image/draw`（CatmullRom）；ffmpeg/ffprobe 可用 `FFMPEG_PATH` / `FFPROBE_PATH` 指定路径，Docker 镜像里已内置。

#### 4.7 主站 PWA（Web/）

面向听众/使用者的主站前端，React + Vite + TypeScript，**可安装为 PWA**（manifest + service worker），
与「控制台」是两个独立应用：

| 应用 | 目录 | 访问路径 | 定位 |
| --- | --- | --- | --- |
| 主站 PWA | `Web/` | `/`（根路径） | 产品本体：资料库、播放、历史、上传、个人设置 |
| 管理控制台 | `Admin/` | `/admin/` | 管理员工具：用户、配额、审计、设置；上传/媒资页也主要作调试用 |

两者都由 Go 服务托管（检测到 `Web/dist`、`Admin/dist` 即挂载），也可交给 Nginx。

上传页支持一次多选或拖入多个文件，按队列逐个上传并自动建档（歌词进歌词库、图片作为封面资源）。

页面：`/login` 登录（验证码/密码）、`/songs` 与 `/mv` 资料库（搜索、排序、封面卡片）、`/play/:id` 播放页
（进度拖动、上下首、LRC 歌词高亮滚动、MV 音视频切换、每 15 秒上报历史）、`/history` 最近收听与续播、
`/playlists` 歌单（可混放歌曲与 MV）、`/mine` 我的条目（编辑/删除）、`/upload` 上传并自动建条目、
`/me` 资料与主题（浅/深/跟随系统）。播放页与小播放器都提供码率/清晰度切换。MV 播放器为「浮层控制条」式（类似 B 站）：进度条、播放/暂停、时间、清晰度、倍速、
静音、网页全屏、全屏都在画面底部叠放，播放中鼠标静止会自动淡出，点击画面空白处可播放/暂停。
MV 播放页还提供两种全屏：**全屏**走 `<video>` 自身的
原生全屏（界面由浏览器提供，退出后恢复自定义控制），**网页全屏**在页面内铺满视口并把控件叠在画面底部。

播放页的**「当前播放列表」**以弹层形式展示当前播放范围（哪几首、正在放第几首），点任意条目可跳转、
也可在弹层里直接删掉某首；资料库卡片的「＋」既能加入服务端歌单，也能加入这个临时的当前歌单。
右上角的循环按钮在 4 种方式间循环：**单曲播放**（播完当前即停）、**列表循环**、**随机播放**、**单曲循环**，
选择会持久化到本地。

PWA 细节：`createSW` 预缓存应用外壳，封面/歌词走 NetworkFirst，**音频流与大文件不缓存**（NetworkOnly）；
安装后离线可打开已缓存页面。

```bash
make web-install && make web-build     # 产物 Web/dist
make frontend-build                    # 管理台 + 主站一起构建
```

媒体地址说明：`<audio>` / `<img>` 无法自定义请求头，因此 `stream`、`cover`、`lyrics` 三个只读接口
额外接受 `?access_token=` 查询参数，其余接口仍只认 `Authorization`。

## Rainmeter 桌面歌词

Windows 上可用 Rainmeter 在桌面显示当前歌曲的歌词（不需要停留在播放详情页）：

- 仓库 `Rainmeter/` 目录：`dll/` 为 Rainmeter 插件（C++ WebSocket 服务端 + 歌词时间轴），
  `skin/MyMusicLyrics/` 为示例皮肤；构建与安装见 `Rainmeter/README.md`
- 网页 **设置 → 桌面歌词** 中启用并填写连接地址与连接密钥；**这些设置只保存在浏览器本地**
  （localStorage），不会上传到服务器；开关默认关闭
- 连接地址默认 `ws://127.0.0.1:18765/ws`（插件只监听本机回环）；不引入额外的反代/常驻程序
- 连接密钥保存在皮肤文件 `Lyrics.ini` 的 `Token` 选项，网页里填同一串
- 皮肤只显示上一句 / 本句 / 下一句；缺哪句就为空字符串。
  没有打开网页、没有歌词或没有播放时，本句显示占位文字 `rainmeter歌词组件`
- 后台「强制重转 / 补齐转码」会自动区分条目类型：MV 重新编码网页版清晰度，
  歌曲先删旧转码音频再按新音质阶梯重新生成
- CI：主工作流 `.github/workflows/build.yml` 里有一个 Windows 任务，构建 DLL 并打包
  `MyMusicWebsite-rainmeter-<版本>.zip` 与 `.rmskin`（用 rmskin-action 生成，可直接双击安装）：
  普通提交上传为工作流产物，打 tag 时进入 Release
