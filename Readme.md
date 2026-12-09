
### 一、 项目需求详细定义

#### 1.1 用户与角色权限系统

项目主要面向个人及小规模群体，采用严格的准入机制，不开放公共注册，但保留注册功能的开发拓展，各个用户拥有唯一id可作为昵称和登录方式。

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

* **音视频分离**：上传视频时，系统提供并默认开启自动分离音频的选项（方便同时收录 MV 与歌曲）。
* **自动向下转码**：上传高音质音频或从视频提取的音频时，后台自动尝试转码并保存为适合网页播放的低音质版本。音质阶梯规定如下：
  * 流畅：96 kbps - 128 kbps AAC 
  * 高品质：192 kbps - 320 kbps AAC 
  * 无损：600 kbps - 1000 kbps FLAC (16-bit / 44.1kHz) 
  * HI-RES：2000 kbps - 4000 kbps 及以上 FLAC (24-bit / 48kHz - 192kHz) 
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
| 后台转码 | **上传完成即入队转码**，由后台 worker 执行，播放端不等待、也不提示「正在转码」：视频生成两档清晰度（`video_web` 高清 / `video_web_low` 标清），无损/Hi-Res 音频生成 AAC 320k（`hq`）与 128k（`fluent`）两档；所有产物都作为同一实体下的关联（`media_relations`），播放页与小播放器可直接切换码率/清晰度。历史内容用 `POST /api/admin/maintenance/transcode` 批量补齐 |
| 回收站 | 删除条目后关联解除、文件引用计数归零，进入回收站；超过 `gc_retention_hours`（默认 24 小时）后由后台 GC 协程真正删除物理文件，期间被重新引用则自动取消回收 |
| 歌词 | 建条目时可同时关联一个歌词文件 |

归属与私有：条目的 `owner_id` 决定「私有」的可见范围——私有条目只有归属人（与管理员）能看见。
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

页面：`/login` 登录（验证码/密码）、`/songs` 与 `/mv` 资料库（搜索、排序、封面卡片）、`/play/:id` 播放页
（进度拖动、上下首、LRC 歌词高亮滚动、MV 音视频切换、每 15 秒上报历史）、`/history` 最近收听与续播、
`/playlists` 歌单（可混放歌曲与 MV）、`/mine` 我的条目（编辑/删除）、`/upload` 上传并自动建条目、
`/me` 资料与主题（浅/深/跟随系统）。播放页与小播放器都提供码率/清晰度切换。

PWA 细节：`createSW` 预缓存应用外壳，封面/歌词走 NetworkFirst，**音频流与大文件不缓存**（NetworkOnly）；
安装后离线可打开已缓存页面。

```bash
make web-install && make web-build     # 产物 Web/dist
make frontend-build                    # 管理台 + 主站一起构建
```

媒体地址说明：`<audio>` / `<img>` 无法自定义请求头，因此 `stream`、`cover`、`lyrics` 三个只读接口
额外接受 `?access_token=` 查询参数，其余接口仍只认 `Authorization`。
