# 开发文档 · MyMusicWebsite

> 本文档面向接手维护的开发者，说明系统的总体设计、目录结构、数据模型、后端分层与命名约定、
> 核心业务流程、全部 HTTP 接口，以及前端结构、部署方式与当前需求覆盖情况。
>
> 与之配套的文件：
> - `Readme.md`：需求定义与阶段范围决策（**需求以它为准**）
> - `openapi.yaml`：机器可读的接口定义（OpenAPI 3.1）
> - `schema.sql`：数据库结构（启动时幂等执行）

---

## 1. 系统概览

### 1.1 形态

单个 Go 可执行程序同时承担 API 与静态资源托管：

```
浏览器/PWA ─┬─ /api/*  → Go HTTP 服务（chi 风格但使用标准库 ServeMux 1.22+）
            ├─ /admin/*→ Admin/dist（React + Ant Design）
            └─ /*      → Web/dist（React PWA）
                        └─ 媒体实体文件 /data/media（Range 流式读取）
```

- 数据库：SQLite（`modernc.org/sqlite`，纯 Go、无 CGO）
- 缓存/会话：Redis（`REDIS_URL`）；未配置时降级为进程内内存实现，仅适合开发
- 媒体处理：ffmpeg / ffprobe（`os/exec` 异步调度）；缺失时功能降级而非崩溃
- 大文件上传：内嵌 tusd v2 `UnroutedHandler`（tus 1.0），不额外部署进程

### 1.2 主要目录

| 路径 | 作用 |
| --- | --- |
| `main.go` | 装配：配置 → store → cache → auth → mail → GC worker → 转码 worker → HTTP |
| `internal/config` | 环境变量与 `.env` 加载，默认值保证零配置可跑 |
| `internal/api` | HTTP 层：路由、中间件、各业务 handler、转码 worker |
| `internal/store` | 持久层：所有 SQL、实体结构、迁移 |
| `internal/auth` | 认证域逻辑：密码哈希、邮箱验证码、JWT 签发/校验/刷新/吊销 |
| `internal/media` | 媒体域逻辑：探测、哈希、标签、封面、转码、歌词编码 |
| `internal/jobs` | 后台任务：孤儿文件回收（GC） |
| `internal/mail` | SMTP 发信（未配置时验证码打到日志） |
| `internal/cache` | Redis / 内存 KV 抽象 |
| `schema.sql` + `schema_embed.go` | 结构定义与 `//go:embed` 嵌入 |
| `Web/` | 主站 PWA（React 19 + Vite + TS） |
| `Admin/` | 管理控制台（React + Ant Design，非 PWA，挂在 `/admin/`） |

---

## 2. 数据模型

### 2.1 设计原则：实体与介质分离

- **逻辑实体**：`media_entries`（歌曲/MV 的元数据）
- **物理介质**：`files`（一条记录 = 一个磁盘文件，按 SHA-256 唯一）
- **关联**：`media_relations`（一个条目挂多个文件：音频各档位、视频各清晰度、封面、歌词）
- **引用计数**：`files.ref_count` 由触发器维护，归零后进入回收站（`orphaned_at`），由 GC 延迟物理删除

这样同一份文件被多个条目复用时只占一份空间（秒传），删除条目也不会误删他人引用的文件。

### 2.2 表清单（17 张表，含 `schema_migrations`）

| 表 | 作用 | 备注 |
| --- | --- | --- |
| `users` | 账号 | 角色 `admin/user/audience`；`handle` 即登录 ID；TOTP 字段为占位 |
| `settings` | 站点设置 | KV 存储，值为 JSON |
| `user_preferences` | 用户偏好 | `color_scheme`、`locale` 走独立列；`prefs_json` 存 `nav_style` / `player_style` / `accent` 等扩展偏好 |
| `themes` | 主题 | **占位**（个性化主题暂缓） |
| `totp_recovery_codes` | TOTP 恢复码 | **占位**（TOTP 暂缓） |
| `files` | 物理文件 | `sha256` 唯一；`kind ∈ audio/video/lyrics/image/other` |
| `media_entries` | 逻辑条目 | `kind ∈ song/mv`；`visibility ∈ private/shared/global` |
| `media_relations` | 条目↔文件 | `role` + `quality` + `source`；唯一索引保证同档位唯一 |
| `media_jobs` | 异步任务 | `transcode`（转码/封面）与 `gc_file`（回收） |
| `playlists` / `playlist_items` | 歌单与条目 | 位置用浮点数，便于插队 |
| `shares` / `share_grants` | 分享码 | **占位**（定向分享码未实现） |
| `listen_history` | 收听历史 | 每人每曲一条 UPSERT |
| `lyrics` | 歌词库 | 文件引用 + 私密/公开 + 编码 |
| `audit_logs` | 审计 | 管理员操作留痕 |
| `schema_migrations` | 迁移版本 | 记录已应用的版本 |

### 2.3 `media_relations` 的角色与档位

| role | quality | 含义 |
| --- | --- | --- |
| `audio` | `hires` / `lossless` | 原始无损/高解析（上传件，永不改写） |
| `audio` | `lossless_ogg` | 无损音频的 Ogg 封装（只换容器） |
| `audio` | `hq` / `fluent` | AAC 320k / 128k（网页兜底） |
| `video` | — | 原始视频（永不改写） |
| `video_web` | — | 1080p ≤2.2 Mbps |
| `video_web_720` | — | 720p ≤1.3 Mbps |
| `video_web_low` | — | 480p ≤0.7 Mbps |
| `cover_large` / `cover_medium` / `cover_small` | — | 512×512（详情）/ 128×128（媒体库卡片）/ 64×64（列表小图） |
| `lyrics` | — | 歌词文本 |

`source ∈ upload / transcoded / extracted / replaced`，用于区分来源与展示逻辑。

### 2.4 迁移策略

启动时对 `schema.sql` 做一次**幂等执行**：所有 DDL 都是 `CREATE ... IF NOT EXISTS`，
因此旧库缺失的表/索引/触发器会被自动补齐。之后依次执行：

1. `ensureSchemaUpgrades`：列级变更（`ALTER TABLE ADD COLUMN`）
2. `migrateRelationRoles`：`media_relations` 的 CHECK 约束变更用「建新表→搬数据→改名」重建
3. `seedSettings`：插入默认设置（`INSERT OR IGNORE`）

---

## 3. 后端架构

### 3.1 分层

```
main.go
  └─ api.Server（HTTP 层，持有 *store.Store / *auth.Service / *mail.Sender / *cache.Store）
        ├─ 中间件：cors → logRequest → recover → authed/optionalAuth/adminOnly
        ├─ handlers：解析参数 → 校验 → 调用 store/media/auth → 输出 JSON/文件流
        └─ 后台 worker：转码任务（StartTranscodeWorker）、GC（jobs.GCWorker）
```

**约定：HTTP 层不写 SQL，持久层不感知 HTTP。** 唯一例外是生成文件的注册
（需要 sha 去重 + 磁盘落盘），因此放在 `api` 包内，但最终都调用 `store.CreateFile`。

### 3.2 包职责

| 包 | 职责 | 不做什么 |
| --- | --- | --- |
| `api` | 路由、鉴权、参数校验、DTO 组装、文件流、任务编排 | 不直接拼 SQL |
| `store` | 实体结构、SQL、事务、触发器依赖、迁移 | 不引入 `net/http` |
| `auth` | 密码哈希（Argon2id）、验证码、JWT、刷新/吊销 | 不知晓业务实体 |
| `media` | ffprobe 探测、ID3/MP4/FLAC 标签、封面渲染、转码、歌词编码 | 不碰数据库 |
| `jobs` | GC 常驻协程 | 不做业务判断 |
| `mail` | SMTP 发送 | 不生成验证码 |
| `cache` | KV：Get/Set/Del/Incr + TTL | 不定义业务键名 |

### 3.3 命名约定

#### 文件

- 一个文件 = 一个业务域：`entries.go`（条目）、`files.go`（文件）、`lyrics.go`（歌词库）、
  `playlists.go`（歌单）、`history.go`（历史）、`upload.go`（上传）、`worker.go`（异步任务）
- 同一业务域的 HTTP handler 与持久层方法**同名不同包**，便于对照：
  `api.handleCreateEntry` ↔ `store.CreateEntry`

#### 类型与结构

- 领域实体用单数名词、首字母大写：`Entry`、`File`、`Relation`、`Playlist`、`Lyric`、`Job`、`User`
- 列表/分页返回统一为 `XxxPage { items, total, page, page_size }`
- 请求体使用**匿名结构体**在 handler 内就地声明，字段带 `json` tag，
  可空字段用指针（`*string`）区分「不传」与「传空」
- 补丁类型显式命名为 `XxxPatch`（`EntryPatch`、`UserPatch`、`PlaylistPatch`），字段全为指针

#### 函数

- 导出的持久层方法：`动词 + 名词`，名词在后
  - `CreateEntry` / `GetEntry` / `ListEntries` / `UpdateEntry` / `DeleteEntry`
  - `AddRelation` / `DeleteEntryRelationsByRole` / `LinkEntries` / `DeleteEntryLink`
  - `EnqueueJob` / `ClaimJob` / `FinishJob` / `DeleteFileIfOrphan`
- 查询类语义化命名：`EntriesNeedingWebVideo`、`EntriesNeedingCover`、`EntriesHavingRole`
- HTTP handler：`handle + 资源 + 动作`，返回 `http.HandlerFunc`
  - `handleListEntries`、`handleGetEntry`、`handleUpdateEntry`、`handleEntryStream`
  - 媒体类特殊：`handleEntryCover` / `handleEntryLyrics` / `serveRelation`（实际输出文件）
- 内部辅助函数小写、语义化：`entryView`（实体 → 响应视图）、`ownedFile`（校验归属）、
  `resolveCover`（解析封面来源）、`enqueueTranscodeForce`（入队并可强制重转）
- 中间件以「提供的能力」命名：`authed`、`optionalAuth`、`adminOnly`、`canUpload`

#### 变量

- 上下文键用私有类型 + 短名：`ctxUser`、`ctxClaims`，读取函数 `userFrom(r)` / `claimsFrom(r)`
- 常量化 magic value：`CoverLargeSize = 512`、`CoverSmallSize = 64`、`maxEntryFileBytes`
- 领域词表固定（避免同义混用）：
  - entry（条目）/ relation（关联）/ quality（音质档位）/ role（关联角色）
  - visibility：`private` 私有、`shared` 共享（需登录）、`global` 公开
  - orphan（孤儿文件）/ gc（回收）/ transcode（转码）/ variant（转码变体）

#### 错误与响应

- 错误统一走 RFC 7807 风格：`writeProblem(w, status, title, detail)`；
  字段级错误用 `writeProblemFields`
- 错误类型由 `store` 包导出：`ErrNotFound`、`ErrConflict`，HTTP 层用 `errors.Is` 映射状态码
- 成功响应统一 `writeJSON`；无内容用 `204`

### 3.4 核心流程

#### 3.4.1 认证

```
POST /api/auth/request-code → auth.SendCode
    ├─ 限流：ratelimit:email（60s）
    ├─ 生成 6 位数字 → 只在 Redis 存 sha256 摘要（TTL 10min）
    └─ 发送：SMTP 已配置则发信，否则打印到日志（CodesLoggedToStdout）

POST /api/auth/login {type: email_code|password}
    ├─ email_code：auth.VerifyCode（失败计数 + 锁定）
    ├─ password：auth.VerifyPassword（Argon2id）
    └─ auth.Issue → access(短) + refresh(长)；会话元数据存 Redis
POST /api/auth/refresh：刷新令牌单飞校验，**旧 access 在 AccessTTL 内仍可用**（宽限期）
POST /api/auth/logout：吊销当前 jti（Redis 黑名单）
```

#### 3.4.2 上传（小于 32MB 直传）

```
POST /api/media/upload (multipart)
  ├─ 流式写临时文件 → media.HashFile(SHA-256)
  ├─ 命中 files.sha256 → 秒传（新建引用关系前不计配额）
  └─ 未命中 → ffprobe 探测 → store.CreateFile → 计入配额
```

#### 3.4.3 上传（大文件 tus）

```
POST   /api/media/uploads       → tusd 生成会话，状态存 Redis upload:{id}
HEAD   /api/media/uploads/{id}  → 返回 Upload-Offset（续传）
PATCH  /api/media/uploads/{id}  → 追加分片
finish → finalizeUpload：哈希 + 探测 + 去重 + 配额结算
```

#### 3.4.4 创建条目

```
POST /api/media/entries
  ├─ 校验 ownedFile（文件必须属于当前用户）
  ├─ 拒绝非音视频（歌词/图片返回 422）
  ├─ 建关系：audio(带 quality) 或 video
  ├─ 封面：显式图片 > 内嵌标签 > （MV）视频首帧裁剪 1:1
  ├─ 歌词：可同时挂 lyrics 关联
  ├─ 入库 store.CreateEntry（触发器维护 ref_count）
  └─ 入队转码：
       song(hires/lossless) → audio_hq + audio_fluent + audio_ogg
       song(hq)             → audio_fluent
       mv                   → video_web + video_web_720 + video_web_low
```

#### 3.4.5 转码任务

```
api.StartTranscodeWorker（每 5s 轮询，入队后立即唤醒）
  └─ store.ClaimJob(['transcode']) → processTranscodeJob
       ├─ 变体表 transcodeTargets 决定参数（分辨率/码率上限/质量）
       ├─ canUseSourceAsVariant：源已是 h264/mp4 且不超档 → 跳过（省一次有损转码）
       ├─ 编码 → registerGeneratedPathCtx（SHA-256 去重入库）
       ├─ force 时先删同角色旧关系，再挂新关系
       └─ FinishJob(succeeded|failed)
```

#### 3.4.6 回收（GC）

```
删除条目 → 触发器递减 files.ref_count → 归零写 orphaned_at
jobs.GCWorker（每 30s）
  └─ store.ClaimGcJob → DeleteFileIfOrphan（事务内二次确认 ref_count=0）
       ├─ 删 files 行 + 磁盘文件
       └─ 期间被重新引用 → 任务标记 canceled，文件保留
```

#### 3.4.7 可见性与游客

```
checkEntryVisible(ctx, user, entry)
  ├─ user != nil：admin/owner 可读；登录用户可读 shared/global
  └─ user == nil：需 guest_access_enabled，且仅 global

optionalAuth：只读媒体接口（详情/封面/歌词/流）有令牌则解析，无令牌按游客放行
```

### 3.5 函数索引（按文件）

> 只列有实质逻辑的函数；`internal/api` 内以 `handle*` 开头的都是 HTTP handler。

#### `internal/api/server.go`
| 函数 | 说明 |
| --- | --- |
| `New(cfg, st, kv, authSvc, sender, logger)` | 构造 Server，初始化 tusd handler、上传临时目录 |
| `Handler() http.Handler` | 组装路由与中间件链 |
| `authed` / `optionalAuth` / `adminOnly` / `canUpload` / `canCreatePlaylist` | 鉴权中间件 |
| `bearerToken(r)` | 解析 `Authorization`，容忍逗号合并的重复头（取最后一个） |
| `writeProblem` / `writeJSON` / `decodeJSON` | 响应与请求体工具 |
| `mountStatic` / `mountSPA` | 静态资源与 SPA 回退（带 `/api`、`/admin` 排除） |
| `SetGCTrigger` / `SetTranscodeKick` | 注入 worker 唤醒钩子（由 main 装配） |

#### `internal/api/entries.go`（核心业务，最长）
| 函数 | 说明 |
| --- | --- |
| `handlePreviewEntry` | 上传后预览：探测结果 + 自动元数据，不建条目 |
| `handleCreateEntry` | 建条目主流程（见 3.4.4） |
| `handleListEntries` / `handleGetEntry` | 列表（分页/搜索/排序/kind/owner）与详情（含歌词对象） |
| `handleUpdateEntry` | 补丁：元数据、可见性、转移归属、歌词、关联 MV、封面 |
| `handleDeleteEntry` | 软删除，释放关联 |
| `handleEntryCover` / `handleEntryStream` / `serveRelation` | 文件输出（Range） |
| `entryView(e)` | 实体 → 响应视图：qualities、has_web_video*、video_label、lyrics_file_id、has_cover 等 |
| `resolveCover` | 封面来源解析（显式图片 / 内嵌标签） |
| `videoCoverRelations` | 视频首帧 → 1:1 封面（512/64） |
| `replaceCover` | 替换封面为指定图片 |
| `adoptCoverFromEntry` | 复用他人作品的封面（引用计数 +1，不复制） |
| `regenerateVideoCover` | 重新生成首帧封面（手动 / 批量任务共用） |
| `handleRegenerateTranscode` | 单条目强制重转（视频三档 / 音频三档） |
| `videoQualityLabel` / `videoFilePlayable` | 画质标记与可播性判断 |
| `normalizeServeMIME` | 统一 MIME（`audio/x-flac` → `audio/flac` 等） |
| `checkEntryVisible` / `guestAccessEnabled` | 可见性与游客开关 |

#### `internal/api/worker.go`
| 函数 | 说明 |
| --- | --- |
| `StartTranscodeWorker(ctx)` | 常驻协程 |
| `DrainTranscode(ctx)` | 处理一轮队列 |
| `processTranscodeJob(ctx, job)` | 单个任务：解析 payload → 编码 → 入库 → 挂关系 |
| `enqueueTranscode` / `enqueueTranscodeForce` | 入队（后者可强制重转） |
| `canUseSourceAsVariant` | 判断源文件是否已满足某档位（跳过转码） |

#### `internal/api/upload.go`
`handleSmallUpload`（直传）、`handleTusPost/Head/Patch/Delete`、`finalizeUpload`（哈希+探测+去重+配额）、
`checkQuota`、`saveUploadState/loadUploadState`（Redis 会话）、`tusSubPath`（路径重写）。

#### `internal/api/auth_handlers.go`
`handleRequestCode`、`handleLogin`、`handleRefresh`、`handleLogout`、`handleGetMe`、`handleUpdateMe`、`clientIP`。

#### `internal/api/users.go` / `admin.go` / `playlists.go` / `lyrics.go` / `history.go`
分别对应：用户管理、站点设置/统计/审计/运维任务、歌单 CRUD 与条目排序、歌词库、收听历史。

#### `internal/store/*`
- `store.go`：`Open/Close/Ping/Migrate/seedSettings`、用户 CRUD、设置、审计、统计、任务查询
- `files.go`：`CreateFile/GetFileBySHA/ListFilesByOwner/AddUploadUsage`、`ensureSchemaUpgrades`
- `entries.go`：条目 CRUD、`relationsFor`（批量取关联）、`AddRelation`、`LinkEntries`
- `playlists.go` / `lyrics.go` / `history.go`：对应域 CRUD
- `ids.go`：`newID()` 统一 UUID 生成

#### `internal/media/*`
- `media.go`：`HashFile`、`KindFor`、`DetectMIME`、`ContentPath`（内容寻址路径 `ab/cd/<sha><ext>`）、`ProbeFile`
- `cover.go`：`DecodeImage`、`RenderCover`、`ExtractAudio`、`TranscodeVideoWith`、`TranscodeAudio`、
  `TranscodeAudioToOgg`、`GenerateCoverFromVideo`、`H264Encoder`
- `tags.go`：`ReadTags`（ID3/MP4/FLAC/Vorbis）、`GuessFromFilename`、`InferQuality`
- `encoding.go`：`DecodeLyrics`、`NormalizeEncoding`（GB18030/Big5/UTF-16 自动识别）

#### `internal/auth/auth.go`
`HashPassword`/`VerifyPassword`（Argon2id）、`SendCode`/`VerifyCode`（限流+尝试次数）、
`Issue`/`ParseAccess`/`Refresh`/`Logout`、登录失败计数。

---

## 4. HTTP API 参考

统一约定：

- 前缀 `/api`；请求/响应均为 JSON（文件流除外）
- 鉴权：`Authorization: Bearer <access_token>`；媒体只读接口额外接受 `?access_token=`
- 错误体：`{type, title, status, detail, fields?}`，`Content-Type: application/problem+json`
- 分页参数：`page`（默认 1）、`page_size`（默认 20，上限 100）

### 4.1 系统与认证

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/health` | 公开 | 健康检查：依赖状态（sqlite/redis/ffmpeg/ffprobe）、编码器、版本 |
| GET | `/api/config` | 公开 | 站点公开配置（站点名、注册开关等） |
| POST | `/api/auth/request-code` | 公开 | 发送邮箱验证码；`purpose ∈ login/password_change/email_change/account_init` |
| POST | `/api/auth/login` | 公开 | `type=email_code`（email+code）或 `password`（identity+credential） |
| POST | `/api/auth/refresh` | 公开 | 用 refresh_token 换新令牌对 |
| POST | `/api/auth/logout` | 登录 | 吊销当前会话 |

### 4.2 媒体与条目

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/media/upload` | 可上传 | 单次 multipart 上传（≤32MB） |
| GET | `/api/media/files` | 可上传 | 我上传的文件列表（含去重信息） |
| POST | `/api/media/uploads` | 可上传 | tus 建会话 |
| HEAD/PATCH/DELETE | `/api/media/uploads/{id}` | 登录 | 查询偏移 / 追加分片 / 终止 |
| GET | `/api/media/uploads/{id}/result` | 登录 | 收尾结果（最终 FileRef） |
| POST | `/api/media/entries/preview` | 可上传 | 预览：不建条目的探测结果 |
| POST | `/api/media/entries` | 可上传 | 建条目（见 3.4.4），返回条目 + `audio_entry?` |
| GET | `/api/media/entries` | 登录 | 列表：`q` `kind` `sort` `owner_id` 分页 |
| GET | `/api/media/entries/{id}` | 可选登录 | 详情（含 `lyrics` 对象）；游客仅 global |
| PATCH | `/api/media/entries/{id}` | owner/admin | 元数据、`visibility`、`downloadable`、`owner_id`(admin)、`lyrics_id`、`linked_entry_id`、`cover_file_id`、`cover_from_entry_id` |
| DELETE | `/api/media/entries/{id}` | owner/admin | 软删除，文件进回收站 |
| POST | `/api/media/entries/batch-delete` | 登录（逐条校验） | 批量删除：`{ids:[...]}`，最多 200 条，返回 deleted / skipped |
| GET | `/api/media/entries/{id}/stream` | 可选登录 | 流式播放：`kind=audio\|video`、`quality=...` |
| GET | `/api/media/entries/{id}/cover` | 可选登录 | 封面：`size=large`（512）\|`medium`（128）\|`small`（64）；缺失时逐级回退，medium 缺失会按需生成 |
| GET | `/api/media/entries/{id}/download` | 可选登录 | 按码率下载，`quality` 见接口文档；需上传者开启 `downloadable`（所有者/管理员始终可下） |
| GET | `/api/media/entries/{id}/lyrics` | 可选登录 | 歌词文本（已转 UTF-8，返回 `X-Lyrics-Encoding`） |
| POST | `/api/media/entries/{id}/cover/regenerate` | owner/admin | 用视频首帧重生成封面 |
| POST | `/api/media/entries/{id}/transcode` | owner/admin | 单条目强制重转 |

**流媒体选路规则**

| `kind` | `quality` | 实际文件 |
| --- | --- | --- |
| audio | 空 | AAC `hq` → Ogg 无损 → `fluent` → 任一转码产物 |
| audio | `hq/fluent/lossless_ogg/lossless/hires` | 对应档位；缺失时回退到主关联 |
| video | 空 / `high` | `video_web`（1080p）→ 原始 `video` |
| video | `medium` | `video_web_720` → 1080p → 原始 |
| video | `fluent` | `video_web_low` → 720p → 1080p → 原始 |
| video | `original` | 原始 `video` |

### 4.3 歌词库

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/lyrics` | 可上传 | 登记歌词文件（`file_id`，可选 `name`/`visibility`/`encoding`） |
| GET | `/api/lyrics` | 登录 | 列表：`q`、`mine=1`、分页；返回自己的 + 公开的 |
| PATCH | `/api/lyrics/{id}` | owner/admin | 改名 / 可见性 / 编码 |
| DELETE | `/api/lyrics/{id}` | owner/admin | 删除登记并摘除所有指向该文件的歌词关联 |

### 4.4 个人与历史

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/me` | 登录 | 当前用户 + 配额 + 偏好 |
| PATCH | `/api/me` | 登录 | 改 `handle`（听众禁止）、`display_name`，以及偏好 `color_scheme`（light/dark/auto）、`locale`、`nav_style` / `player_style`（dock/classic）、`accent`（#rrggbb，空串恢复默认） |
| POST | `/api/me/password` | 登录 | 设置/修改/删除密码，必须带 `purpose=password_change` 的邮箱验证码；`new_password` 为空表示删除 |
| POST | `/api/me/history` | 登录 | 上报播放进度（UPSERT，每人每曲一条） |
| GET | `/api/me/history` | 登录 | 历史列表（最近/断点/次数） |
| DELETE | `/api/me/history` | 登录 | 清空历史 |
| DELETE | `/api/me/history/{entryId}` | 登录 | 删除某条历史 |

### 4.5 歌单

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/playlists` | 登录 | 我的歌单（分页，带条目数） |
| POST | `/api/playlists` | 非听众 | 新建 |
| GET | `/api/playlists/{id}` | owner/admin | 详情（含条目摘要，已删除条目自动跳过） |
| PATCH | `/api/playlists/{id}` | owner/admin | 改名/描述/封面 |
| DELETE | `/api/playlists/{id}` | owner/admin | 软删除 |
| POST | `/api/playlists/{id}/items` | owner/admin | 追加条目（重复 409） |
| PATCH | `/api/playlists/{id}/items/{itemId}` | owner/admin | 调整 position（浮点） |
| DELETE | `/api/playlists/{id}/items/{itemId}` | owner/admin | 移除条目 |

### 4.6 用户管理（管理员）

`GET /api/users`、`POST /api/users`、`GET|PATCH|DELETE /api/users/{id}`；
`PATCH` 支持角色、状态、显示名、配额；降级最后一个管理员会被拒。

### 4.7 站点管理（管理员）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET/PATCH | `/api/admin/settings` | 站点设置：`site_name`、`registration_open`、`default_upload_limit_bytes`、`gc_retention_hours`、`lyrics_encoding`、`guest_access_enabled` |
| GET | `/api/admin/audit-logs` | 审计日志 |
| GET | `/api/admin/stats` | 统计（用户/内容/存储） |
| GET | `/api/admin/jobs` | 任务队列 |
| POST | `/api/admin/maintenance/gc` | 触发一轮回收 |
| POST | `/api/admin/maintenance/covers` | 批量补首帧封面（`?force=1` 覆盖已有） |
| POST | `/api/admin/maintenance/transcode` | 批量补转码；`?force=1` 强制重转（需 body `{ids:[...]}`，只作用于所选条目） |

---

## 5. 前端

### 5.1 Web（主站 PWA）

```
src/
  api/         axios 实例 + 各域接口封装（typed）
  auth/        AuthProvider（status: loading|anonymous|authenticated）、token 存取、RequireAuth
  player/      全局播放器：player.ts（状态与副作用）、queue.ts（队列纯逻辑）、hooks.ts、usePlayEntry.ts
  components/  AppShell、MiniPlayer、EntryCard/EntryRow、Modal、SearchSelect、ShareButton…
  pages/       LibraryPage、PlayPage、EntryDetailPage、EntryEditPage、PlaylistsPage、LyricsPage…
  styles.css   单文件样式，CSS 变量主题
```

关键设计：

- **控件主题色**：`theme.ts` 由 `#rrggbb` 在 JS 里推导出 `--accent` / `--accent-strong` / `--accent-soft`
  三个变量（深色主题往白偏、浅色往黑偏，soft 用低透明度 rgba），**不使用 CSS `color-mix`**——
  旧内核不支持时整条变量会失效，表现为「部分控件突然没颜色」。
  三处保证一致：`index.html` 首屏内联脚本（防闪烁）、`applyTheme`（切明暗时重算）、
  `AuthProvider` 的状态派生 effect（任何路径改到 accent 都会重新应用到 DOM）。
- **封面毛玻璃背景**：偏好 `cover_background` + 作用域 `cover_background_songs` / `cover_background_mv`
  + 强度 `cover_background_blur`(0-80px)，全部由服务端存储、客户端渲染。
  渲染条件：开关开启 && 该类型页面启用 && 条目 `has_cover` 为真；
  封面加载失败（`onError`）或没有封面时**不渲染背景层**，自动回退到普通主题背景。
  实现为一个 `position: fixed` 的图片层（`filter: blur(var(--cover-blur))` + 主题色蒙版）。
  **层级坑**：背景层必须用 `z-index: -1` + 页面容器 `isolation: isolate`，
  不能给"每个直接子元素"设 `z-index: 1`——单列布局里 `.player` 是 `display: contents`
  不生成盒子，它的子元素会被背景层整片盖住（表现为播放控件消失）。
- **播放页控件外观**：开启封面背景时，播放器容器**完全透明**（封面/信息/控制区直接浮在模糊背景上），
  各类按钮改为半透明小胶囊 + `backdrop-filter`，主播放键保持实心主题色；
  歌词面板与 MV 的信息块各自是带底的毛玻璃卡片，MV 的视频控制条保持透明。
  未开启封面背景时维持原样。

- **全局播放器**：`<audio>`/`<video>` 常驻 `body`，通过 `useSyncExternalStore` 暴露快照；
  切歌用单例状态机，视频用「fixed 覆盖层 + 占位框矩形同步」的方式显示（避免移动 DOM 节点导致的首帧不绘制）。
- **播放队列**：`queue.ts` 提供纯函数（增删/移位规划），`player.ts` 执行副作用。
- **PWA**：`vite-plugin-pwa` + Workbox，`navigateFallback` 排除 `/api`、`/admin`；
  部署后旧 chunk 失效通过 `vite:preloadError` 自动重载，配合 `ErrorBoundary` 避免白屏。
- **访客模式**：`/play/:id` 不在登录守卫内；游客态外壳只保留「媒体库」并显示登录入口。

### 5.2 Admin（管理控制台）

React + Ant Design，挂在 `/admin/`（Vite `base: '/admin/'`，非 PWA）。
页面：仪表盘、用户、媒体库（含批量补转码/补封面）、上传、任务、审计、设置。

---

## 6. 部署与运维

### 6.1 环境变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `ADDR` | `:8080` | 监听地址 |
| `DB_PATH` | `./data/app.db` | SQLite 路径 |
| `MEDIA_ROOT` | `./data/media` | 媒体实体根目录 |
| `REDIS_URL` | 空 | 为空则用进程内内存实现（仅开发） |
| `JWT_SECRET` | 随机 | 生产必须显式指定 |
| `ADMIN_DIST` / `WEB_DIST` | `./Admin/dist` / `./Web/dist` | 前端产物 |
| `DEV_MODE` | `true` | 开发模式（放宽 CORS 等） |
| `ADMIN_ORIGINS` | 本地 5174 | 管理端开发时的跨域来源 |
| `SMTP_HOST/PORT/USER/PASS/FROM` | 空 / 465 | 邮件；未配置时验证码打印到日志 |
| `FFMPEG_PATH` / `FFPROBE_PATH` | PATH 内查找 | 自定义二进制位置 |

### 6.2 构建与运行

```bash
make build            # 编译 Go 单文件（含 schema embed）
make frontend-build   # 构建 Web 与 Admin 到各自的 dist
make run              # 本地运行
docker compose up -d --build   # 容器部署（Alpine + ffmpeg，非 root，/data 卷）
```

镜像内已包含 ffmpeg/ffprobe；启动日志会打印媒体能力（`ffmpeg/ffprobe/编码器`）。

**启动自检**：进程启动时依次做三件事，失败会直接退出并给出可操作的错误：

1. `ensureWritableDirs`：确保 `DB_PATH` 的父目录与 `MEDIA_ROOT` 存在，并用临时文件实测可写
   （只看权限位不可靠），不可写时打印路径、当前 UID/GID 与 chown 建议
2. `store.Open`：`os.MkdirAll` 建目录 → `O_CREATE|O_RDWR` 显式探一次文件 →
   打开 SQLite（外键 + WAL + busy_timeout）
   - SQLite 打开是惰性的，若不提前探测，目录不可写要等到第一次写库才报
     `attempt to write a readonly database`，报错点远离真正的起因
3. `Migrate`：幂等执行 `schema.sql` 并补列/重建约束

**容器内的目录权限**：镜像默认以 root 进入 `docker-entrypoint.sh`，
脚本把 `/data`、`dirname(DB_PATH)`、`MEDIA_ROOT` 的属主改成 `app`，然后
`su-exec app:app mymusicwebsite` 降权运行。这样 `-v ./data:/data`（宿主机 root 所有）
也能开箱可用；若 compose 里显式指定了 `user:`，脚本会跳过 chown，需自行保证目录可写。

### 6.3 持续集成（`.github/workflows/build.yml`）

| 触发 | 行为 |
| --- | --- |
| push 到 `main` | 跑单测 → 交叉编译 4 个平台二进制 + 本地构建 Docker 镜像校验；**只产出工作流产物，不发 Release、不推镜像** |
| push tag（`v*`） | 同上，另外把多架构镜像推送到 GHCR，并把二进制与 `SHA256SUMS.txt` 发布到该 tag 的 GitHub Release |
| 手动触发 | 同 `main` |

- 产物命名：`MyMusicWebsite-<version>-<platform>-<arch>[.exe]`（如 `MyMusicWebsite-v1.0.0-linux-amd64`、`MyMusicWebsite-v1.0.0-windows-amd64.exe`）
  - tag 构建时 `version` 就是标签名（如 `v1.2.3`）
  - 普通提交时 `version` 为 `main-<7 位短 SHA>`
  - Windows 产物带 `.exe` 后缀
- 平台矩阵：linux/amd64、linux/arm64、windows/amd64、windows/arm64
- 镜像：普通提交只本地构建校验（`load: true`）；打标签时推送到
  `ghcr.io/lyy1119/mymusicwebsite`，同时打 `v0.0.0`、`0.0.0`（去 v 前缀）、`latest` 三个标签，
  多架构 `linux/amd64` + `linux/arm64`，附带 OCI 标注（标题/描述/源码/版本/commit）
- 版本号通过 `-ldflags "-X main.version=<version>"` 注入，`/api/health` 会返回它

---

## 7. 需求覆盖情况（对照 `Readme.md`）

### 7.1 已实现

- 1.1 角色与权限：管理员建/删账号、内容管理（备注、删除）、上传限额、随机初始管理员；
  使用者上传/歌单/改 ID；听众只读、不可改 ID、不可上传、不可建歌单；收听历史
- 1.2 认证：邮箱验证码登录、令牌刷新与吊销、验证码限流与登录失败锁定
  （密码登录的校验链路已具备，但**没有设置密码的入口**，见 7.2 第一条）
- 1.3 上传与媒体：音视频分离（拆为独立条目）、多档转码、元数据/封面解析（512/64）、
  封面可更换（上传/首帧生成/复用他人）、歌词上传与关联、SHA-256 秒传、引用计数 + 回收站
- 1.4 分享：`private/shared/global` 三级可见性、分享链接、游客可看 global（含站点开关）
- 1.5 前端：PWA 可安装、登录页、媒体库、播放页（含歌词）、上传页、管理员控制台；
  内置白/黑主题
- 1.6 部署：Docker 现场编译、Go 单文件、ffmpeg 内置、环境变量注入、SQLite 实体/介质分离

### 7.2 未实现 / 与需求有差异（按优先级，均**未开发**）

> 本节只做记录，供排期决策；补齐顺序建议：设置密码 → 定向分享码 / 歌单接收 →
> 公开欢迎页 → 建号邮件与改邮箱 → 无损档位规格。

| 需求 | 状态 | 说明 |
| --- | --- | --- |
| ~~1.2 设置/修改密码~~ | ✅ 已实现 | `POST /api/me/password`：邮箱验证码二次校验后设置/修改/删除密码，前端在「我的 → 登录密码」入口操作 |
| **1.2 建号后邮件通知** | ❌ 缺失 | 创建用户时不发邮件（无邀请/引导邮件） |
| **1.2 修改邮箱** | ❌ 缺失 | `email_change` 用途已定义，但没有接口 |
| ~~1.2 敏感操作二次校验~~ | ✅ 部分 | 修改/删除密码已强制校验邮箱验证码；删除账号、改邮箱等其它敏感操作仍待补 |
| **1.4 分享码定向分享** | ❌ 缺失 | `shares` / `share_grants` 表为占位，无接口与前端 |
| **1.1 歌单接收（`kind=received`）** | ❌ 缺失 | 歌单只有自建；听众「以歌单形式收取分享」无从实现 |
| **1.5 公开欢迎页** | ❌ 缺失 | `/` 直接跳到需登录的媒体库，没有对公众开放的首页 |
| **1.3 无损档位规格** | ⚠️ 差异 | 要求转出 FLAC 16/44.1；实现为「保留原文件 + Ogg 封装」，未降采样转码 |
| **1.5 前端由 Nginx 托管** | ⚠️ 差异 | 实际由 Go 直接托管静态资源（少一个组件，功能等价） |
| **1.6 前后端分离部署选项** | ⚠️ 部分 | 支持 `ADMIN_ORIGINS` 跨域，但没有独立的后端地址变量 |
| 3.1 TOTP / 个性化主题 | ⏸ 暂缓 | 已按 Readme 记录，结构保留占位 |

### 7.3 其他已知技术债

- `openapi.yaml` 覆盖了主要接口，但新增的 `cover_file_id` / `cover_from_entry_id` 等字段说明可再细化
- 表单与错误提示以 `react-hooks` 手写校验为主，没有统一表单库
- 转码为单机串行队列，缺少并发上限配置（大量上传时会排队较久）
- 没有集成测试（当前为 Go 单元测试 + 手工 API 验证）

---

### 7.3 页面元数据（SEO / 社交卡片）

SPA 的所有路由都回落同一个 `index.html`，爬虫不执行 JS 时只能看到默认标题。
因此前端路由的回落改由 `internal/api/seo.go` 的 `serveIndex` 处理：

- 命中 `/entry/{id}` 或 `/play/{id}` 且条目存在时（**不按可见性过滤**，分享链接需要正确预览），
  在 `<!--seo-->` 占位处注入：`<title>`、`description`、`canonical`、
  `og:*`（type/title/description/url/image 512×512）、`image_src` 与 `itemprop=image`（64×64）、
  `twitter:*`、`music:musician` / `music:album` / `music:duration`，以及 JSON-LD
  （歌曲 `MusicRecording`、MV `VideoObject`，含 byArtist / inAlbum / duration / image）
- 私有 / 共享条目同样注入标题与封面：描述性元数据对所有拿到链接的人可见，
  但**内容本身**（音频/视频流、歌词）仍按可见性严格校验；
  封面接口也因此允许匿名读取（社交平台抓取器没有登录态），条目不存在或已删除则回退默认元数据
- 站点根地址由 `X-Forwarded-Proto` / `X-Forwarded-Host` 推导，适配反向代理
- 注入过的页面返回 `Cache-Control: public, max-age=60`，其余为 `no-cache`

客户端侧（`Web/src/utils/meta.ts` 的 `usePageMeta`）在站内跳转时同步更新
标题、描述与 OG 标签，保证标签页标题与分享预览随页面变化。

### 7.4 弱网大文件上传（tus）排障

大文件走 tus 分片，要点：

- **HEAD 不走 tusd 的锁**：`handleTusHead` 直接读 `<tmp>/<id>` 的分片文件大小回答
  `Upload-Offset`。tusd 自己的 HEAD 也要拿 upload 锁，若上一次 PATCH 还卡在读 body，
  HEAD 会被阻塞到超时，浏览器侧表现为
  `failed to resume upload ... response code: n/a`
- **日志中间件必须透出 `Unwrap`**：tusd 用 `http.ResponseController` 设置读写超时，
  包装过的 ResponseWriter 若不实现 `Unwrap()`，这一步会失败（日志里是
  `NetworkControlError`），断网的 PATCH 就再也不会超时，锁一直被占用
- **access token 15 分钟过期**：前端 tus 客户端在每次请求前检查 `exp`，
  临近过期先 `refreshSession()`，避免长传中途 401
- CORS 必须允许 `HEAD`（跨源部署时预检会拦住 tus 的进度探测）

**反向代理必须传递协议头**：tus 创建会话返回的 `Location` 是绝对 URL，
后端只能从 `X-Forwarded-Proto` / `X-Forwarded-Host`（或标准 `Forwarded`）得知真实协议。
若代理没传或后端不信任这些头，返回的就是 `http://...`，而页面在 https 下，
浏览器会把后续分片请求按「混合内容」直接拦掉——现象是**服务端一条日志都收不到**，
客户端报 `failed to resume upload ... response code: n/a`。
Caddy 默认会传这两个头，本服务也做了兜底改写（`locationRewriter`）。

排障顺序：先用 `curl -D -` 看创建会话响应的 `Location` 协议是否与站点一致；
再看后端日志（`tus 上传会话不存在` / `NetworkControlError`）→ Caddy 访问日志
（同样的 HEAD 是否有记录）→ 客户端 Network 面板（看 HEAD 的 status 是 n/a 还是有码）。
HEAD 在 Caddy 有记录、应用无记录 ⇒ 代理层问题；两边都有记录但应用很慢 ⇒ 应用侧锁或磁盘。

### 7.5 传输性能与排障

上传/流媒体都走 `net/http`，没有额外的缓冲或代理层；实测本地回环：

| 场景 | 结果 |
| --- | --- |
| tus 单次 PATCH 写入 286 MiB | 约 0.6 s（≈500 MiB/s） |
| 20 MB 直传 multipart | 约 0.1 s（≈170–230 MiB/s） |
| `/stream` 读取 24 MB | 约 2.6 GB/s（page cache） |
| `/api/admin/maintenance/speedtest?bytes=64MiB` | 约 2.8 GB/s |

因此跨网络变慢时，先怀疑链路与反向代理，而不是业务代码。排障顺序：

1. `curl -o /dev/null "<站点>/api/admin/maintenance/speedtest?bytes=67108864" -H "Authorization: Bearer <token>" -w '%{speed_download}\n'`
   —— 直连后端与经过代理各测一次，两者差距大就说明瓶颈在代理
2. 反向代理上：上传要 `proxy_request_buffering off`、`client_max_body_size` 足够大；
   流媒体/下载要 `proxy_buffering off`（否则大文件被整段缓冲）
3. 检查上行带宽（家用宽带常见 100–300 Mbps 下行、只有 20–40 Mbps 上行，对应 2–5 MB/s）

实现上有一个容易被忽略的点：日志中间件包装的 `ResponseWriter`
必须透出 `ReadFrom` / `Flush` / `Unwrap`，否则 `http.ServeContent` 用不上 `sendfile`，
大流量下发会退化成 32 KB 的用户态拷贝（`statusRecorder` 已实现透传，并有单测覆盖）。

### 7.6 音量控制

- 顶栏右侧固定一个音量按钮（`components/VolumeControl.tsx`），**不随导航样式变化**：
  经典样式下它在导航按钮左侧（更靠内），dock 样式下导航在底部、它单独靠右
- 点开是竖直滑条（用 `transform: rotate(-90deg)` 实现，兼容性好）；
  移动端滑条高度取 `80vh`，方便精细拖动
- 音量作用于 `audio` 与 `video` 两个媒体元素（`player.setVolume`），
  同时作为用户偏好 `volume`(0-100) 存服务端，拖动结束才写回，避免频繁请求
- 首屏用 localStorage 缓存立即生效，登录后以服务端偏好为准

### 7.5.1 播放进度（续播点）的存法

- 数据在 `listen_history`，主键 `(user_id, entry_id)` —— **按用户隔离**：
  同一台设备上先后登录不同账号，各自只看到自己的进度
- 续播点取自「未完成」的记录（`completed=0` 且 `position_ms>0`），
  完成判定：`position_ms >= duration*0.9`
- **切歌即清空续播点**：上一首/下一首、顺序、循环、随机、直接点另一首，
  切歌前都会以 `completed=true` 上报上一首（`POST /api/me/history` 的 `completed` 字段），
  记录仍在，但不会再作为「继续播放」的位置
- 队列切歌进来的曲目**不读历史续播点**（`playerStartsTrackFresh()` 10 秒内为真），
  一律从 0 开始，避免"接着上一首的半截放"
- 切换账号（登录/退出）时调用 `resetForAccountSwitch()`：
  停播 + 清队列，且**不写历史**；退出登录则是先 `stop()`（此时令牌还在，
  进度正确记在退出者名下）再清令牌

### 7.6.1 下载权限

| 谁 | 能下什么 |
| --- | --- |
| 上传者 / 管理员 | **始终可以**下载自己条目的任意码率文件（不受「是否开放下载」与「画质白名单」限制），以及自己上传的歌词原始文件 |
| 其他登录用户 | 仅当条目 `downloadable=1` 且该码率在白名单内，且条目对其可见（shared/global） |
| 游客 | 仅当条目 `downloadable=1`、`visibility=global` 且码率在白名单内 |

- 歌词：`GET /api/lyrics/{id}/download`，上传者/管理员随时可下；其他人仅「公开」歌词可下（未登录 401、无权限 403）
- 这两个下载接口都被直接放进 `<a href>` 由浏览器导航，不带 `Authorization` 头，
  所以令牌只能走 `?access_token=`；对应白名单位于 `isMediaReadPath`（路径以 `/download` 结尾）

### 7.5.1 默认音质 / 画质（取代「自动」档）

- 取消音频菜单里的「自动」档：音频和视频都按「默认档位」直接选
- 用户偏好新增 `default_audio_quality`（默认 `hq` 高品质）与 `default_video_quality`
  （默认 `high` 1080p），在「设置 → 播放」标签页里修改；
  选项标签不带「（默认）」，页面不放说明文字（说明写在 Readme 功能说明里）
- 播放器（`player.ts`）持有 `defaultQualityFor(track, mode)`：
  `pickDefaultQuality(available, preferred)` 在偏好缺失时取 `available[0]`
  （`AUDIO_QUALITY_ORDER` / `VIDEO_QUALITY_ORDER` 都是高→低排序，白名单先过滤）
- 服务端兜底也改成取最高档：`/stream?quality=` 请求的音频档位不存在时，
  按 `audioQualities` 顺序取可用的最高一档（白名单仍是严格 403）
- 音量不再写服务端偏好：只存 `localStorage['pmusic_volume']`；
  PATCH /api/me 仍接受 `volume` 字段但忽略（兼容旧前端）

### 7.6.9 Rainmeter 桌面歌词（增量新增，不动核心逻辑）

- `Web/src/desktop/`：`types.ts`（协议与本地设置类型）、`store.ts`（settings/status 的
  localStorage 存储与订阅）、`bridge.ts`（WebSocket 客户端 + 播放器订阅 + 歌词拉取 + 重连）、
  `DesktopLyricsSettings.tsx`（设置页「桌面歌词」标签页）
- 挂载点：`AppShell` 里渲染 `<DesktopLyricsBridge />`（桥接与路由无关，常驻到应用关闭；
  start 幂等，StrictMode 安全）。播放器模块未改动：只用 `getSnapshot/subscribe/
  getCurrentTime/subscribeTrackChange` 这些现有导出
- 歌词独立拉取（`/media/entries/{id}/lyrics` + `parseLrc`），不依赖播放页的 React 状态
- 设置（开关/地址/连接密钥）只存 `localStorage['pmusic_desktop_lyrics_v1']`，不上传
- `Rainmeter/dll/`：C++ 插件（Winsock WebSocket 服务端、最小 JSON 解析、SHA1+Base64 握手、
  单调时钟外推、歌词二分查找、Rainmeter Measure 导出）；`Rainmeter/skin/MyMusicLyrics/Lyrics.ini`
  示例皮肤（`Token`/`Port`/`AllowedOrigin` 变量）；`Rainmeter/README.md` 构建安装说明；
  `.github/workflows/rainmeter.yml` 在 windows-latest 上 cmake 构建并打包
- 占位：无连接 / 无歌词 / 无曲目时 `CurrentLyric` 返回 `rainmeter歌词组件`

### 7.5.20 提取封面 / 提取 meta；换源移到编辑页

- 新接口 `POST /api/media/entries/{id}/cover/extract`：歌曲取源音频内嵌封面、MV 取视频首帧，
  渲染 3 份封面并替换现有封面（无可用封面时 422，不改动现有封面）；`Store` + `extractCoverFromSource`
- 新接口 `POST /api/media/entries/{id}/meta/extract`：`detectFile(源文件)` → 更新
  title/artist/album/genre/track_no/release_year（标签缺失用文件名兜底）
- 权限均为 owner 或管理员；写审计 `media.extract_cover` / `media.extract_meta`
- 网页编辑页「维护」区新增「提取封面」「提取 meta」「换源」按钮；作品详情页不再放「换源」
- 管理台条目详情抽屉新增「提取封面」「提取 meta」按钮
- 测试：`TestExtractMetaFromSource`、`TestExtractCoverNoEmbedded`

### 7.5.19 FLAC 源统一转 Ogg

- FLAC 音频源的转码阶梯包含「自身档位」：无损/Hi-Res → Ogg FLAC（码率不变），
  有损档（如 FLAC 但码率落在 320–700k、被标成原声的高品质档）→ 该档码率的 Ogg Vorbis（向下转）
- 新增 `media.TranscodeTiersForSourceWithFlac(sourceTier, flacSource)`；`enqueueAudioLadder` 多一个
  `flacSource` 参数（上传、拆出音轨、条目重转、后台强制重转都按 `isFlacSource` 传入）
- 测试：`TestTranscodeTiersForSourceWithFlac`

### 7.5.18 媒体库分组

- Web 媒体库（歌曲 / MV）新增「分组方式」下拉：不分组 / 按歌手 / 按专辑（`localStorage['pmusic_library_group']`）
- 分组标题是一条可折叠的横条（名称 + 数量），空值归「未知歌手 / 未知专辑」并排最后，其余按中文名称字典序排序；
  同一歌手 / 同一专辑的条目按标题字典序排序
- 分组只针对**已加载**的条目（分页不变，加载更多后自动重新分组）；卡片视图与详细信息视图都支持
- 播放队列顺序仍按原始排序
- 排序新增 `artist` / `album`（按歌手 / 按专辑，同值内按标题字典序）；`play_count` 排序改为按全站播放次数
- 播放次数：条目的 `play_count` 不再读 `media_entries.play_count`（该列未维护），改为
  `listen_history` 里该条目所有用户的 `play_count` 之和（`Store.playCountsFor`），列表与详情一致

### 7.5.16 声音平衡（响度增益）

- `media_entries.gain`（REAL，默认 1）：线性振幅增益；`ALTER TABLE` 迁移
- `internal/media/loudness.go`：`MeasureLoudness`（ffmpeg `-af loudnorm=...:print_format=json`，
  解析 `input_i`）与 `ParseLoudnormOutput`
- 增益公式：`G = 10^((L_target - L_track) / 20)`，目标响度站点设置 `loudness_target_lufs`（默认 -16，
  范围 -40..0），增益钳在 0.1~10
- 初次导入：`handleCreateEntry` 创建条目后按**原文件**（上传的音频/视频、抽出的音轨）后台计算
- 后台手动：`POST /api/admin/maintenance/loudness`（可选 `{ids}`），按**最低音质文件**计算
  （歌曲取最低档 audio、MV 取最低的 video_web* ），逐个后台执行；管理台「计算响度增益」按钮（勾选则只算所选）
- 换源后按新源重新计算
- 前端：`PlayerTrack.gain` 带到播放器，Web Audio `MediaElementSource → GainNode → destination`，
  play / 恢复会话时应用；AudioContext 在用户手势（play）后恢复
- 管理台：条目详情显示增益；站点设置可改目标响度
- 测试：`TestParseLoudnormOutput`、`TestLoudnessGainFormula`、`TestLowestQualityPlaybackFile`

### 7.5.15 换源

- 接口：`POST /api/media/entries/{id}/source` `{file_id}`（owner 或管理员；歌曲只能换音频、MV 只能换视频）
- `Store.ReplaceSourceRelation`：旧源关联删除 → 新文件以 `source='replaced'` 重新插入（保持 is_primary，
  标记为原声 `original_quality=1`）；旧的派生转码关联（audio 的 `source='transcoded'` / 视频三档 `video_web*`）
  **保留不动**；旧源文件引用归零后交给 GC
- **不排任何转码任务**，与「自动转码」设置无关（换源后的转码由用户自己决定）
- 网页「作品详情」页：owner/管理员可见「替换源」按钮，选择文件（小文件直传、大文件走 tus），
  上传完成后替换并刷新条目（旧源转码产物提示已清除）
- 审计 `media.replace_source`；测试 `TestReplaceSource`

### 7.5.14 强制重转只作用于所选条目

- `POST /api/admin/maintenance/transcode` 可带 body `{ids:[...]}`：只处理这些条目；
  `force=1` 时必须带（否则 422），响应多返回 `entries`（实际涉及条目数）
- 管理台「强制重转（N）」：未勾选时禁用，只对勾选的条目排队；「补齐转码」在有勾选时同样只处理所选条目
- 测试：`TestForceTranscodeScopedToSelectedEntries`

### 7.5.13 清空任务队列

- 新增「清空任务队列」按钮：`POST /api/admin/jobs/clear-all` `{include_running}` →
  `Store.DeleteAllJobs`：默认删除所有**非运行中**的任务（运行中保留），勾选「同时清除运行中的任务」则全部清空
- 审计日志 `jobs.clear_all`；测试 `TestDeleteAllJobs`

### 7.5.12 任务队列可读性

- `store.Job` 增加 `payload`；`ListJobs` 一并取出 `payload_json`
- `GET /api/admin/jobs` 的每条任务附带：`variant` / `variant_label`（如「标准（192k）」「网页版 720p（≤1300kbps）」）、
  `force`（是否强制重转）、`entry_title` / `entry_kind`、`file_name` / `file_codec` / `file_bitrate_kbps` / `file_size_bytes`
- 管理台任务队列新增「内容」「条目」「源文件」列（条目与文件 ID 放在 tooltip 里），
  原来空的「目标音质」列合并进「内容」；`gc_file` 任务会显示回收的文件路径
- 测试：`TestAdminListJobsShowsDetails`

### 7.5.11 任务队列清理增强

- 「清除已完成任务」按钮：`POST /api/admin/jobs/clear-finished` `{include_running}` →
  删除 succeeded + failed（`include_running` 时连 running 一起）
- 工具栏复选框「同时清除运行中的任务」：对「清除所选」与「清除已完成任务」都生效
- 运行中任务被删除后，正在执行的 ffmpeg 不会中断；任务结果不再写回任务表
- `StartTranscodeWorker` 启动时把上次进程遗留的 `running` 重新排队（`Store.RequeueRunningJobs`）：
  崩溃 / 强制重启后任务不会永远卡在 running
- 测试：`TestClearFinishedJobsAndRequeue`、`TestDeleteJobs`

### 7.5.12 按代码审查修复 Rainmeter 连接

- 移除 Go TLS 反代（`cmd/lyricstls`、皮肤 `ProxyExe`/`TlsPort`、CI 打包 exe、相关文档）
- 网页默认地址恢复 `ws://127.0.0.1:18765/ws`，不再强制把 ws 改成 wss（用户填写的地址原样保存）；
  校验地址只允许本机回环；密钥输入框改为 password；输入在失焦/回车后才应用（不再每字符重连）
- DLL 握手：`Upgrade`/`Connection` 的 token 按 ASCII 不区分大小写、逗号分隔精确匹配；
  校验请求行 `GET /ws HTTP/1.1`、`Sec-WebSocket-Version: 13`、Key 格式；错误分类记录到日志
- SDK：改为从 Rainmeter.dll 解析真实导出 `RmReadString` / `RmReadFormula` / `RmLog`
  （`RmReadInt`/`RmReadDouble` 按官方 SDK 用 RmReadFormula 实现）；x86 装饰名按参数长度查找
- 启动：Initialize 不再起监听；Reload 读到配置后再启动；`Config=1` 的 Measure 决定全局配置
- 线程：客户端 socket/线程统一跟踪，StopServer 先 shutdown 再 join；限制 8 个并发连接；
  10 秒内未认证的连接关闭
- 新鲜度：区分「连接活性」（lastRecvMs，ping 也刷新）与「播放状态新鲜度」（lastPlaybackMs，
  只由 snapshot/state 刷新）；断线或状态过期后位置冻结不再外推
- 前端：补回断线后 stateTimer 重启、空闲发 ping、未知时长时保留完整歌词并在时长确定后补发快照、
  关闭功能后不再同步/请求、认证超时、保留应用层错误、跨标签页订阅

### 7.5.9 任务队列清除

- 管理台「任务队列」支持多选（跨分页保留选择）+「清除所选（N）」按钮（带确认）
- 后端：`POST /api/admin/jobs/delete` `{ids:[...]}` → `Store.DeleteJobs`
  - 排队/成功/失败/已取消 的任务会被删除；**运行中**的任务不删，返回在 `skipped` 里
  - 单次最多 500 个；写审计日志 `jobs.delete`
- 测试：`internal/store/jobs_test.go` 的 `TestDeleteJobs`

### 7.5.8 转码串行化

- `Server.transcodeMu`：`DrainTranscode` 先拿锁再循环领取任务，周期 worker 与
  「入队后立即唤醒」的 goroutine 共享这把锁 ⇒ 同一时间只有一个 ffmpeg（含后台批量强制重转）
- `transcodeKickPending`（atomic）：入队后的唤醒只保留一个待处理协程，批量重转不再起上千个 goroutine
- 下载弹窗：去掉列表项右侧箭头；「同时下载歌词 / 同时下载封面」改为与音质条目一致的横条行（带复选框）

### 7.5.7 音质档位重构（按码率区间）

- `media.InferAudioTier(codec, bitrate, bits, rate) (tier, original)`：
  流畅 (0,98]、标准 [128,192]、高品质 (192,320]、无损 [700,1411]、Hi-Res [1500,∞)；
  没落区间取相邻更低档并返回 original=true（原声）。`media.TranscodeTiersForSource(tier)`
  给出需要转码的下级档位（Hi-Res 源额外含 hires）。
- 新增档位 `standard`：`media_relations.quality` 的 CHECK 允许 standard（`migrateQualityTiers`
  重建表，仅 schema 级，不改写既有数据），唯一索引改为 (entry_id, quality, source)
  —— Hi-Res 源允许「原声 + 1500k 转码」两条 hires 并存；新增列 original_quality。
- 转码变体：audio_fluent 98k / audio_standard 192k / audio_hq 320k / audio_lossless FLAC 16-44.1 /
  audio_hires FLAC 24-48（旧 audio_ogg 保留兼容不再入队）。上传后按源档位入队下级阶梯。
- 选路（`pickAudioRelation`）：`quality=original` 直接取源文件；档位精确匹配优先转码产物
  （同档位同时有源文件与转码产物时）；缺档回退到可用最高档时只在档位里选。
  `original` 是「虚拟档位」：不落库，`entryView.qualities` 在存在源音频文件时自动补上，
  `downloadOptions` 也总是补一条「原声」。前端 `availableAudioQualities` 排除 original
  （默认音质只在这 5 个档位 + 历史 lossless_ogg 里选），菜单里仍可手动选原声。
- FLAC 源（`isFlacSource`：codec / MIME / 扩展名）：转码产物用 Ogg 容器 ——
  有损档 → `TranscodeAudioToOggVorbis`（libvorbis，98/192/320k，.ogg）；
  无损/Hi-Res 档 → `TranscodeAudioToFlacOgg`（16bit/44.1k 与 24bit/48k，.oga）。
- 手动重新转码：`handleTranscodeMissing(force)` 与条目级 `handleRegenerateTranscode`
  先 `DeleteTranscodedAudioRelations` 删旧转码产物，再按源文件码率重判档位并转码。

### 7.5.6 下载附加内容 / 上传分离音频开关 / 自动转码开关

- 下载弹窗新增「附加内容」：`歌词`（`/api/lyrics/{id}/download`）与 `封面（512×512）`
  （`/api/media/entries/{id}/cover?size=large&download=1`，后端按附件返回并带曲名文件名）
- 上传队列：视频条目带「分离音频」复选框（默认勾选），创建条目时传 `extract_audio`
  （后端已有该字段，之前前端没传）
- 管理后台新增站点设置 `auto_transcode`（默认 true）：关闭后新建条目不再自动入队转码，
  手动「重新转码」仍可用

### 7.5.5 底部 dock 避让

- AppShell 用 ResizeObserver 观察 `.bottom-stack`（导航 dock + 迷你播放器），
  把实际高度写入 `document.documentElement` 的 `--dock-h`
- `.app .app-main { padding-bottom: calc(var(--dock-h,0px) + var(--safe-b) + 24px) }`
  （放在样式表末尾，覆盖各模式下的固定 padding）；`.bulk-bar` 等吸底控件
  `bottom: calc(var(--dock-h,0px) + 10px)`
- `usePlayFit` 的可用高度改为只用 app-main 的 padding（dock 已包含其中），不再重复扣除

### 7.5.4 注册开关 / 后台拒绝申请修复

- `registration_open` 设置之前只是一个不起作用的开关（注册接口从不检查它）：
  现在 `handleRegister` 会检查它，关闭时返回 403「当前未开放注册」；
  默认值改为 `true`，老库启动时用 `migrateRegistrationOpen()` 做一次性迁移
  （把旧的 false 改成 true，避免升级瞬间把注册关掉）
- Web 注册页会读 `/api/config` 的 `registration_open`，关闭时直接显示「当前未开放注册」
- 管理后台「注册审核」的拒绝按钮之前用 `Modal.confirm` 静态方法，
  在 React 19 + antd v5 下不可用（点了没反应）；改成 `App.useApp()` 的 `modal.confirm`

### 7.5.3 可见性默认值反转 + 批量设置

- 新建条目的默认可见性由 `private` 改为 `global`（公开共享）；
  文案统一为：公开共享 / 仅用户（登录用户可见）/ 私人
- `POST /api/media/entries/batch-update`：`{ids, visibility?, downloadable?}`，
  逐条校验归属（owner/管理员），返回 `{updated, total, skipped[]}`；单次最多 200 条
- 「我的条目」新增「多选」入口：进入后每行出现复选框，底部批量栏可
  「应用共享状态」「允许下载」「禁止下载」「删除所选」
  （原来的多选状态没有入口，这次补上了）

### 7.5.2 播放会话持久化与自动播放判定

- 会话存 `sessionStorage['pmusic_playback_session_v1']`（每标签页）：当前曲目、模式、码率、
  是否正在播放、进度、队列与下标；在 play/pause、seeked、切换码率、切歌、timeupdate（3s 节流）
  以及 pagehide/beforeunload/visibilitychange 时写入
- 播放器模块加载时 `restorePlaybackSession()`：有会话就把曲目装回去并 seek 到原进度；
  **只有保存时正在播放**才自动 `play()`，否则 `pendingAutoPlay=false` 保持暂停
  （`loadedmetadata` 里据此决定是否起播）
- 自动播放判定（PlayPage 加载条目时）：
  `wantsPlay = consumePlayIntent(id) || ?t= || (!alreadyCurrent && player.playing && 非 POP)`
  - 明确播放意图用 `requestPlayIntent(id)`（模块变量，不进路由 state，
    这样浏览器前进/后退不会重放）—— 入口：详情页「播放」「看 MV」、播放页「看 MV」、
    历史页「继续播放/重新播放」、歌单「播放全部」、媒体库点 MV
  - 没有任何意图且播放器未在播放时：只展示，不动播放器、也不改写队列
- 前进/后退（`useNavigationType() === 'POP'`）回到播放页：按「导航前的播放状态」处理——
  在播放就继续、已暂停就保持暂停；若正在播放的是另一首，页面 `replace` 跟到当前曲目，
  不抢播也不换曲
- 其余：MiniPlayer 跳播放页不登记意图（已在播放）；队列切歌沿用 autoAdvanceRef

### 7.6.0 单歌曲多 MV 挂载

- 数据：`entry_mv_links(song_entry_id, mv_entry_id, created_at)`，`UNIQUE(song_entry_id, mv_entry_id)`；
  旧的 `media_entries.linked_mv_entry_id` 启动时由 `MigrateLegacyMVLinks()` 搬进本表（幂等），
  仍保留用于兼容
- 接口：
  - `GET /api/media/entries/{id}/mvs` → `{ items, linked_ids }`
  - `POST /api/media/entries/{id}/mvs` body `{ mv_id }` → 挂载（幂等）
  - `DELETE /api/media/entries/{id}/mvs/{mvId}` → **只删这条挂载关系**，MV 条目本身不受影响
  - 条目视图新增 `linked_mv_ids` 与 `linked_mvs`（含 title/artist/cover/video_label）；
    `linked_mv_id` 仍返回第一个挂载的 MV 保持兼容
  - PATCH `linked_entry_id` 对歌曲仍是覆盖式（只允许这一首 MV）；对 MV 会先摘掉旧的歌曲挂载
- 前端：
  - 编辑页把「挂载 MV」「挂载歌词」拆成两行；歌曲的挂载列表在 MV 选择框下方，
    每行右侧是删除（解除挂载）按钮；挂载/解除都是立即生效（不走「保存」）
  - 播放页 / 详情页的「看 MV」：只挂了一个直接跳；挂了多个弹 `LinkedMvPicker` 选择

### 7.6.2 播放页高度适配（usePlayFit）

- 目标：播放页「播放组件 + 歌词」总高度不超过可视高度，避免出现纵向滚动
- `Web/src/utils/usePlayFit.ts`：测量可用高度（视口 − 顶栏 − 底部 dock − 页面内边距），
  按类型收缩可变元素：
  - 歌曲：先缩封面（下限 96px，上限仍是原来的 `min(62vw, 272px)`），再缩歌词框（下限 120px）
  - MV：按视频实际宽高比收窄视频舞台（`--video-aspect` 由播放器写入），歌词框同样可缩
  - 单列布局（含窄屏）按「上下堆叠」计算总高；split 布局按两列取较大值
- 只在窗口 resize 及少量依赖（条目 id、歌词状态、布局、时长）变化时重算；
  不监听被改尺寸的元素，避免 ResizeObserver 循环
- 通过 CSS 变量生效：`--cover-size`、`--lyrics-box-h`（无 JS 时回退到各布局原有默认值）

### 7.7 可播放画质白名单（上传者控制）

- 条目表新增 `allowed_qualities TEXT`（JSON，`{"audio":[...],"video":[...]}`）：
  - 空串 ⇒ 不限制；某类型未列出 ⇒ 该类型不限制；列出空数组 ⇒ 该类型全部禁止
  - 画质键用客户端取值：音频 `hires/lossless/lossless_ogg/hq/fluent`，
    视频 `high/medium/fluent/original`（`low/720/1080p` 等别名会归一）
- 服务端（`internal/api/qualities.go`）是唯一权威：
  - `GET /stream`：指定 `quality` 但不在白名单 ⇒ **403**；`quality` 为空（自动）时
    逐级回退并**跳过被关闭的档位**，所以"自动"也绕不过去
  - `GET /download`：同样校验，被关闭的码率不能通过下载接口拿到
  - `PATCH /entries/{id}`：取值严格校验，未知档位 422；传 `{}` 清除限制
- 前端（`Web/src/utils/qualities.ts`）只负责把被关闭的档位从菜单里去掉
  （纯函数，带单测）；即使有人直接改 URL，也会被后端拦住

### 7.7.1 Media Session

- 元数据：`updateMediaSession(track)` 写入 title / artist / album（条目 album 字段）与三档封面
  （512、128、64，不写 type 交给浏览器嗅探）
- `playbackState`：play/pause 事件与停止时显式设置（playing / paused / none）
- 动作：play / pause / stop / seekbackward / seekforward / seekto / nexttrack / previoustrack；
  其中 next/prev 只在队列超过 1 首时注册，否则传 null 取消，`update()` 在队列变化时自动同步
- 位置：`setPositionState` 在 timeupdate、loadedmetadata、seeked 以及暂停时刷新，
  playbackRate 取媒体实际值；停止动作 = 暂停并回到开头、保留队列
- 队列清空（`haltPlayback`）时 metadata 置空、playbackState=none 并取消上一首/下一首

### 7.8 歌词渲染约定

- 解析在 `Web/src/utils/lrc.ts`：`parseLrc` 先把带时间戳的行按时间排序，
  再把**时间戳完全相同**的行合并成一个歌词块（`{ time, texts[] }`），不设容差，
  避免把相邻两句误合并
- 渲染在 `Web/src/components/LyricsLines.tsx`：一个块 = 一个 `<p class="lyrics__line">`，
  块内每行一个 `<span class="lyrics__line-text">`，因此双语/合唱的同一时刻多行
  会整块一起高亮、点击跳同一时间点
- 无时间戳的续行**仍不支持**（按标准 LRC 忽略），需要双语请给每行各自的时间戳

**同步机制（`Web/src/components/LyricsPanel.tsx`）**：

- 独立的 `requestAnimationFrame` 循环，每帧调用 `player.getCurrentTime()` 直接读
  `HTMLMediaElement.currentTime`，**不读** `currentSec`（那是 `timeupdate` 更新的，
  浏览器约 4 次/秒）。`timeupdate` 只服务进度条等普通 UI
- 循环内用闭包变量记录上一次索引，**只有索引变化才 `setState`**；
  同一索引期间不产生任何 React 重渲染
- `LyricsPanel` 用 `React.memo` 包，父组件因 `timeupdate` 重渲染不会带动歌词列表
- 覆盖：暂停（降频到 150ms 一次）/ 恢复 / 切歌（`blocks` 变化重建循环）/ 拖动（draft 预览）/
  倍速（按真实时间算）/ 缓冲（currentTime 不动）/ 页面隐藏（rAF 自动暂停，回前台首帧校准）
- 短歌词（相邻间隔 < 350ms）：给容器加 `is-fast` 关掉高亮过渡，并用瞬时滚动，
  保证 50–200ms 的句子也能完整显示；高亮切换与滚动动画解耦（滚动在 effect 里，不阻塞）

## 8. 测试

Go 侧单测覆盖 8 个包（`go test ./...`，共 70+ 个用例）：

| 包 | 测试文件 | 覆盖内容 |
| --- | --- | --- |
| `internal/api` | `testhelpers_test.go`、`*_test.go` | 用真实路由 + 临时库跑 HTTP 级用例：密码设置/修改/删除、条目可见性（本人/他人/游客）、更新权限、批量删除、歌单增删改、历史 UPSERT 与隔离、歌词登记与摘除、管理员设置校验、用户管理保护规则、健康检查 |
| `internal/store` | `store_test.go`、`files_test.go`、`entries_test.go`、`history_test.go`、`lyrics_test.go`、`playlists_test.go`、`migrate_relations_test.go` | 用户/设置/审计、文件引用计数与孤儿标记、任务抢占与完成、条目与关联约束、历史、歌词、歌单、关系表迁移 |
| `internal/auth` | `auth_test.go` | Argon2id 往返、验证码与限流、JWT 签发/解析/吊销、刷新轮换 |
| `internal/media` | `media_test.go`、`encoding_test.go` | 类型识别、MIME、内容寻址路径、音质推断、封面渲染、歌词编码识别 |
| `internal/cache` | `cache_test.go` | 内存实现：读写、TTL 过期、自增与 TTL 保持、非法 Redis URL |
| `internal/config` | `config_test.go` | 默认值、环境变量覆盖、`.env` 加载优先级、SMTP 判定、CSV 解析 |
| `internal/jobs` | `gc_test.go` | GC 删除孤儿文件、保留有引用的文件 |
| `internal/mail` | `mail_test.go` | 启用判定、From 回退、未配置时发送报错 |
| `Web`（前端） | `src/utils/lrc.test.ts`、`src/components/LyricsLines.test.tsx` | LRC 解析与同时间戳分组、`findActiveBlock` 定位；歌词列表渲染出的 HTML 结构（每块一个 `<p>`、块内多 `<span>`、只有当前块带 `is-active`、文本转义） |

前端单测用 Vitest（`npm test`），渲染测试基于 `renderToStaticMarkup`，不依赖 jsdom。
CI 的 `test` 任务在跑完 Go 测试后会执行 `npm ci && npm test`。

约定：API 层测试用 `newTestEnv(t)` 构造「临时 SQLite + 内存 KV + 真实路由」，
直接打 HTTP，不 mock store；需要验证码时调用 `auth.Service.SendCode` 并清理限流键。

## 9. 开发约定

新增一个功能时的推荐顺序：

1. **改 schema**：`schema.sql` 用 `IF NOT EXISTS` 追加表/索引；列级变更写进
   `store.ensureSchemaUpgrades`；约束变更走 `migrate_relations.go` 式重建
2. **写 store 方法**：命名 `动词+名词`，返回实体或 `ErrNotFound/ErrConflict`
3. **写 handler**：在 `internal/api/<域>.go`，用匿名结构体解析请求、`writeProblem` 报错
4. **注册路由**：`internal/api/server.go` 的 `Handler()`，注意选择正确的中间件
   （`authed` / `optionalAuth` / `canUpload` / `adminOnly`）
5. **补 `entryView`**：新增在列表/详情里要出现的字段
6. **前端**：`api/types.ts` 加类型 → `api/<域>.ts` 加请求方法 → 页面/组件
7. **测试**：`store`/`media`/`auth` 层有单测（`go test ./...`）；接口改动用 curl 验证
8. **文档**：更新 `openapi.yaml` 与 `Readme.md` 的范围说明

代码风格要点：Go 侧 `gofmt` + `go vet` 必须干净；前端 `tsc --noEmit` 无错误，
组件保持函数式 + hooks，样式集中在 `styles.css` 并用 CSS 变量。
