# MyMusicWebsite 开发指南

部署、备份和首次登录见 [README](README.md)。本文说明当前实现及扩展时需要维持的行为。变更历史放在 [release notes](docs/release-notes/)。

## 从源码运行

按照 [go.mod](go.mod) 使用 Go 1.27，前端使用与 CI 一致的 Node.js 22 和 npm。准备 FFmpeg、FFprobe。两个前端各有锁文件，分别安装。以下命令均从仓库根目录开始。

```sh
cp .env.example .env    # 已有本地配置时跳过，填入 JWT_SECRET 和开发环境的邮件配置
go mod download
go run .
```

在另外两个终端按需启动前端。

```sh
(cd Web && npm ci && npm run dev)     # http://localhost:5173
(cd Admin && npm ci && npm run dev)   # http://localhost:5174
```

开发服务器将 /api 代理到 127.0.0.1:8080。也可在两个前端分别执行 `npm run build`，由 Go 一并提供静态资源。访问 `/api/health` 核对运行版本。未配置 Redis 时使用进程内 KV，未配置完整 SMTP 时在开发日志中查看验证码。请用独立的开发数据库和媒体目录。

## 运行时边界

```text
浏览器 ── /             Web/dist         React PWA
       ├─ /admin/       Admin/dist       React + Ant Design
       └─ /api/         Go ServeMux
                         ├─ store → SQLite + 本地媒体目录
                         ├─ auth → cache → Redis 或内存
                         ├─ mail → SMTP
                         └─ worker → FFmpeg / FFprobe
Web 主站 ── 本机 WebSocket ── Rainmeter DLL ── 皮肤
```

[main.go](main.go) 加载配置、检查数据目录、打开数据库并迁移、装配缓存与认证、初始化管理员、启动回收和转码任务，再启动 HTTP 服务。Go 程序嵌入 schema，两个前端构建目录单独部署。配置定义见 [internal/config](internal/config)。

| 修改目标 | 先看这里 |
| --- | --- |
| 路由、中间件、SPA 回退 | [internal/api/server.go](internal/api/server.go) |
| 登录、注册审核、账号 | `internal/api/{auth_handlers,registrations,users}.go`、`internal/{auth,mail,cache}` |
| 上传、建条目、换源、封面、MV | `internal/api/{upload,entries,extract,mvlinks}.go` |
| 档位选择、转码、响度 | `internal/api/{qualities,worker,loudness}.go`、`internal/media` |
| 歌单、历史、歌词、下载 | `internal/api/{playlists,history,lyrics,download}.go` |
| 持久化、迁移、文件回收 | `internal/store`、`internal/jobs/gc.go`、[schema.sql](schema.sql) |
| 主站与管理台 | 各自的 `src/App.tsx`、`pages/`、`components/`、`auth/`、`api/` |
| 播放、歌词和系统集成 | [player](Web/src/player)、[desktop](Web/src/desktop)、[Rainmeter](Rainmeter/README.md) |

## 数据和权限

### 逻辑条目与物理文件

`media_entries` 是歌曲或 MV，`files` 是按 SHA-256 去重的实际文件，`media_relations` 通过角色、档位和来源连接两者。同一作品可同时引用源文件、转码副本、三种尺寸的封面和歌词。一个文件也可被多个作品引用。原声是选源时使用的虚拟档位。不要把媒体条目 ID 当作物理文件 ID。

| 数据域 | 表 |
| --- | --- |
| 版本与站点 | `schema_migrations`、`settings`、`audit_logs` |
| 用户与审批 | `users`、`user_preferences`、`registration_requests` |
| 媒体与任务 | `files`、`media_entries`、`media_relations`、`media_jobs`、`lyrics`、`entry_mv_links` |
| 歌单与历史 | `playlists`、`playlist_items`、`listen_history` |
| 预留 | `themes`、`totp_recovery_codes`、`shares`、`share_grants` |

启动时幂等应用 schema。改列时兼顾新库和 `ensureSchemaUpgrades` 的旧库升级，改 CHECK 或唯一约束时参考 `internal/store/migrate_*.go` 的重建迁移和测试。文件引用由数据库维护。删除关联后归零的文件标记孤立，经过保留期再由 GC 处理。刚上传尚未挂载的文件与从正数归零的文件要区别处理。

### 身份与访问控制

- 支持管理员建号与注册申请审批。邮箱验证码和密码可用于登录。密码修改需验证码，邮箱和用户偏好由 `PATCH /api/me` 更新。认证临时态、限流和令牌吊销由 KV 处理。
- 登录用户可读取 shared、global，游客仅在站点允许时读取 global。private 限所有者和管理员。听众不能上传和自建歌单。检查入口中间件后仍需检查具体条目的权限。
- `entryView` 输出列表和详情的公共字段，歌单也使用此投影。历史条目是独立精简投影。播放档位白名单、下载开关和条目可见性分别校验。客户端缓存不授予访问权。
- `Web/src/api/client.ts` 负责令牌和刷新，媒体元素 URL 可携带查询令牌。日志、截图和测试记录应移除令牌。社交预览由 `internal/api/seo.go` 生成，检查预览字段与实际文件访问两个层面。

## 上传与处理

1. 主站 [upload.ts](Web/src/api/upload.ts) 以 32 MiB 为直传阈值。大文件使用内嵌 tusd 和 4 MiB 分片，创建会话后用 HEAD 查偏移、PATCH 续传，最后读取上传结果。
2. 服务端计算摘要、检查去重与配额，探测元数据并建立文件记录。提交作品时挂载文件，可提取封面、拆分音轨并建立关联。一个歌曲可通过 `entry_mv_links` 挂载多个 MV。
3. 后台转码任务串行执行。检查 `transcodeTargets`、`isFlacSource` 和 `TranscodeTiersForSourceWithFlac` 决定实际档位。自动转码开关与管理员手动补齐、强制重转是不同入口。换源保留旧派生关联，必要时重转并检查实际播放文件。
4. 播放与下载按角色、档位及来源选文件。媒体通过 HTTP Range 读取。更新音质逻辑时同时检查后端选择、主站菜单、下载选项和用户默认值。

| 档位 | 输出或用途 |
| --- | --- |
| fluent / standard / hq | 98 / 192 / 320 kbps，通常 AAC，FLAC 源走 Ogg Vorbis |
| lossless / hires | FLAC 16 bit / 44.1 kHz 与 24 bit / 48 kHz，FLAC 源使用 Ogg FLAC |
| lossless_ogg / original | 兼容历史档位 / 直接选择源文件 |
| video_web / video_web_720 / video_web_low | 1080p / 720p / 480p，原画使用 video 关联 |

### 响度平衡

`internal/media/loudness.go` 用 FFmpeg loudnorm 读取 input_i。导入、换源按源文件异步分析，手动维护按最低可播放档位逐个分析。此任务独立于转码 worker。管理接口返回 queued 代表已安排，完成情况看日志和条目增益。

```text
gain = clamp(10 ^ ((targetLUFS - inputLUFS) / 20), 0.1, 10)
```

结果保留三位小数，默认目标为 -16 LUFS。`media_entries.gain` 是线性振幅系数，前端直接应用。调整站点目标后旧曲目需重新分析。目前未存储实测 LUFS 和真峰值，播放链没有限制器。单曲归一化保留曲内动态，正增益可能造成削波。批量分析共享 60 分钟超时，较大的库应分批检查。

## HTTP 接口与前端

完整路由以 [server.go](internal/api/server.go) 的 Handler 注册为准。[OpenAPI](openapi.yaml) 用于查询请求及响应结构。新增字段时检查实际序列化、文档以及两个前端中相应的类型。

| 路径前缀 | 职责 |
| --- | --- |
| `/api/health`、`/api/config`、`/api/auth` | 健康、公开配置、验证码、注册、登录和刷新 |
| `/api/media/upload`、`/api/media/uploads`、`/api/media/files` | 直传、断点续传、文件列表 |
| `/api/media/entries` | 预览、创建、批量操作、详情、流、封面、歌词、换源和下载 |
| `/api/lyrics`、`/api/playlists`、`/api/me` | 歌词资源、持久歌单与顺序、个人资料、密码与历史 |
| `/api/users`、`/api/registrations`、`/api/admin` | 用户、审批、设置、统计、审计、任务与维护 |

主站 `/play/:id` 支持分享直达，其他业务页面按路由鉴权。页面发起操作，组件负责展示，`utils/` 放 LRC、音质等可测试逻辑。主题和布局偏好由登录状态与主题模块应用。管理台独立构建，生产路径为 `/admin/`。

主站的 [Vite 配置](Web/vite.config.ts) 注册 PWA。导航回退排除 API 与管理台。封面和歌词用 NetworkFirst，媒体流走网络。排查旧版本时先核对当前静态包、Service Worker 和会话数据。

## 播放器开发

### 调用路径

```text
媒体库 / 歌单 / 详情 / 历史 / 系统上下首 / 自动切歌 / 会话恢复
    → playTrack(媒体摘要或队列项, 选项)
    → toQueueItem → PlayerTrack 或按 ID 补查详情
    → startTrack → 更新快照与增益 → 写 Media Session → load / play
    → 媒体事件 → 状态订阅、进度上报、会话持久化
```

从 [index.ts](Web/src/player/index.ts) 导入公开能力。常驻的 audio 和 video 由播放器拥有，React 页面只认领显示区域。不要在页面里重新创建媒体源或手写一个仅含 ID、标题、时长的播放对象。

| 模块（均在 Web/src/player） | 修改入口 |
| --- | --- |
| player.ts | 统一起播、恢复、暂停、停止、上下首和队列操作的协调 |
| types.ts、metadata.ts | 快照与音频参数类型、API 摘要到 PlayerTrack 的唯一映射、增益校验 |
| queue.ts、playback.ts | 队列创建与移除策略、随机下标、默认档位、菜单及流地址 |
| usePlayEntry.ts、intent.ts | 页面交互、显式播放意图、切歌从头播放标记 |
| media.ts、mediaEvents.ts | 媒体元素、真实时钟、seek、加载完成、播放结束与错误 |
| audioGraph.ts、controls.ts | Web Audio 节点复用、用户音量、音质和循环方式 |
| state.ts、hooks.ts | 快照、订阅、切歌通知、useSyncExternalStore 与视频容器认领 |
| video.ts、mediaSession.ts | 视频容器、全屏、系统元数据、进度和按键回调 |
| history.ts、persistence.ts、preferences.ts | 进度上报、标签页恢复、音量与播放模式偏好 |

### 调用与状态约定

- 列表已带摘要时，`toPlayQueue` 与追加操作都调用 `toQueueItem`。队列只缓存播放字段。完整数据同步起播，避免在用户点击与 play 之间插入网络等待。MV 可先通过 `requestPlayIntent` 导航，浏览器前进后退不能无条件抢播。
- 历史摘要和旧会话可能缺少 track 或 gain。缺失时查询详情，递增请求序号使过期响应失效。新曲、暂停、停止和切换账号后，旧请求不得再起播。有效的恢复快照先加载再后台校验。详情页拿到当前曲目时用 `refreshCurrentTrack` 更新参数，无需重载媒体。
- 默认档位优先用户偏好，否则从可用且获准的档位中选择。切换音质保留时间与暂停状态。只有活动元素的事件可写状态，另一元素需停播并清除 src。
- 初始化时注入系统控制回调。切歌先写 Media Session 元数据，再设置 src，加载和播放事件再次同步。队列长度决定上下首按键。系统 stop 回到开头并保留队列，站内 stop 清队列。
- 单曲播放、顺序播放、列表循环、随机播放、单曲循环分别测试列表边界。切歌前上报旧曲完成，队列切歌从零开始。历史按用户和条目 UPSERT，页面隐藏时补报。切换账号的清理不能把旧历史写给新用户。
- `sessionStorage` 的 `pmusic_playback_session_v1` 保存当前媒体、队列、下标、模式、音质、进度及播放状态。恢复时保留暂停语义。持久歌单由服务端管理。

### 增加一个音频参数

1. 在 API 输出与 `MediaEntrySummary` 描述来源，明确缺失值及合法范围。需要新存储时一并处理迁移。
2. 在 `AudioProcessingParams` 中声明归一化后的必填字段。在 `metadata.ts` 唯一构造点赋值。旧缓存不会由 TypeScript 自动升级，请同步更新缓存有效性判断和兼容测试。
3. 在 `audioGraph.ts` 应用参数。每个媒体元素只创建一次 MediaElementSource，复用 AudioContext 与节点。用户音量由媒体元素维护，避免二次放大。
4. 验证列表直播、追加、切歌、移除当前项、MV、旧会话与恢复。通过实际节点或输出振幅检查效果。只看媒体元素 volume 无法确认增益。

### 歌词和桌面扩展

`utils/lrc.ts` 排序后合并时间戳完全相同的歌词，忽略无时间戳续行。`LyricsPanel` 用 requestAnimationFrame 读取 `getCurrentTime()`，只在歌词索引变化时更新高亮。进度条可用 timeupdate。保留拖动预览和短句快速切换。

`desktop/bridge.ts` 订阅 getSnapshot、subscribe、subscribeTrackChange 和真实时钟，自行加载歌词并发送快照、状态和心跳。网页本地设置与皮肤 Token 配对，默认连接 `ws://127.0.0.1:18765/ws`。DLL 在 Reload 读取配置后监听，使用单调时钟外推位置，断线或播放状态过期时冻结。检查端口、允许来源、密钥、认证与重连，区分心跳在线和播放状态新鲜度。详见 [Rainmeter 指南](Rainmeter/README.md)。

## 验证与发布

```sh
go vet ./...
go test ./... -count=1
(cd Web && npm ci && npm test && npm run build)
(cd Admin && npm ci && npm run build)
```

Go 接口测试使用临时 SQLite、内存 KV 和真实路由。Web 构建包含 Hooks 检查、TypeScript 和 Vite。播放器测试见 [playback.test.ts](Web/src/player/__tests__/playback.test.ts)，使用媒体元素替身验证调度。浏览器与操作系统行为还需独立验收。

- 用同一测试音频配置两个不同 gain，固定用户音量，从媒体库、歌单及历史连续切换。检查实际输出、专辑和允许的档位。模拟慢请求后切歌或退出账号。
- 切换播放页和小窗，检查全屏、拖动、暂停切档、刷新恢复、短行歌词。Windows 分别测试浏览器与已安装 PWA 的系统面板、媒体键和 Rainmeter 重连。
- 改接口时同步相关类型、OpenAPI 和测试。改部署或用户操作时更新 README，架构变化更新本文。Go 使用 gofmt。

[build.yml](.github/workflows/build.yml) 监听 main 推送、v* 标签和手动执行。当前没有 pull_request 触发器。普通 main 构建可下载二进制、双前端静态包、Rainmeter 和镜像归档。发布标签流程推送多架构 GHCR 镜像并生成 Release。Rainmeter 在 Windows 上分别生成 x86、x64 DLL，发布 ZIP 和 RMSKIN。

### 发布前编写版本日志

1. 确定版本号，在 [docs/release-notes/](docs/release-notes/) 下新增与标签同名的 Markdown 文件，保留前缀 `v`。例如，标签 `v1.1.1` 对应 [v1.1.1.md](docs/release-notes/v1.1.1.md)。
2. 标题写成 `# MyMusicWebsite <标签名>`，按需列出功能、改动、修复和测试。涉及配置变更或数据迁移时，写清升级步骤。通用安装说明统一维护在 [template.md](docs/release-notes/template.md) 中。
3. 将版本日志随代码合入 `main`，确认目标提交包含该文件后再打标签并推送。CI 从标签指向的提交读取文档。

Release 正文依次包含版本日志、通用使用说明和 GitHub 自动生成的变更记录。CI 会把模板中的 `{{VERSION}}` 替换为完整标签名。如果版本日志缺失、为空或只有空白字符，CI 会发出警告并继续发布，正文从通用使用说明开始。

## 已知边界

TOTP、自定义主题上传、定向分享码和接收型歌单仍有预留结构。站点没有完整离线曲库。不要从预留表或旧版本说明推断功能已开放。

## 上传与代理排障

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
