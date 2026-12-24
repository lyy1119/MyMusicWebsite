# 媒体数据与处理

[开发指南](../../DEVELOPMENT.md) · [源码组织与维护](../development/coding-standards.md)

## 数据和关联

```mermaid
flowchart TD
  A["作品 A"] --> R1["关联：音频源"]
  A --> R2["关联：转码档位"]
  B["作品 B"] --> R3["关联：音频源"]
  R1 --> F1["共享文件记录"]
  R3 --> F1
  R2 --> F2["转码文件记录"]
  F1 --> Disk["媒体目录"]
  F2 --> Disk
  F1 -.->|最后一个引用移除| Orphan["标记孤立"]
  Orphan -->|保留期后仍无引用| GC["GC 回收"]
```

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

### 封面替换与并发补图

最近核实于 2026-12-24

[封面处理](../../internal/api/covers.go) 统一生成 512、128、64 像素的正方形图片。手动或后台重建 MV 首帧、重新提取内嵌图片、上传新图时，先完成渲染和文件登记，再调用 [ReplaceCoverRelations](../../internal/store/covers.go)。复用其他作品时只挂载已有尺寸，允许旧作品缺少中图。移除封面时传空集合。

删除旧关联、插入新关联及触发器维护的文件引用计数共用一次 SQLite 事务。图片解码失败不会删除旧封面。写关联中途失败会回滚整组变更。文件登记与磁盘写入在事务外，失败后可能存在未引用的文件，不能直接删除可能被其他条目复用的文件。

对缺少中图的条目，读取 `size=medium` 时可从大图补齐。写入时再次确认大图文件 ID 未变且中图仍缺失，避免并发请求挂回过期图片。封面 URL 通过内容哈希 ETag 重新验证。旧版长期缓存可能需要首次强制刷新。

### 唯一索引升级

最近核实于 2026-12-24

升级前建议备份 SQLite 数据库。启动时在执行 [schema.sql](../../schema.sql) 前[核对关联索引](../../internal/store/migrate_relation_indexes.go)，处理旧索引同名但定义过期、索引缺失两种情况。

- 每个作品的每种封面尺寸最多一条。重复中图按 `created_at` 降序保留最新记录，同秒按较大 `rowid` 保留。只移除多余关联，实体文件仍走原有引用计数和延迟回收流程。
- 音频按作品、音质、来源唯一，允许同档源文件和转码副本并存。其它角色如出现无法自动处理的冲突，修复事务回滚并报告错误，不自动删除其他媒体。
- 迁移不重新渲染图片。若历史中图只有一条但内容已经过期，需为相应 MV 重新生成封面。

回归验证使用 `go test ./internal/store -run 'Test(CoverIndexUpgrade|RepairIndexRollback|ReplaceCoverSetRollbackAndBackfill)'`。已安装 FFmpeg 时，单独运行 `MMW_TEST_FFMPEG=1 go test ./internal/api -run '^TestRegenerateMVCover

音质区间、FLAC 的 Ogg 副本、默认选档和旧文件补齐见[音质判定、播放与下载](audio-quality.md)。

```mermaid
flowchart TD
  Input{"文件大于 32 MiB？"} -->|否| Direct["普通上传"]
  Input -->|是| Tus["tus 断点续传"]
  Direct --> File["校验、去重、探测与文件登记"]
  Tus --> File
  File --> Entry["提交作品并挂载文件"]
  Entry -->|按策略| Queue["转码队列"]
  Queue --> Worker["串行处理档位"] --> Link["关联可播放文件"]
  Entry -->|适用时| Loud["独立异步响度分析"] --> Gain["更新条目 gain"]
```

1. 主站 [upload.ts](../../Web/src/api/upload.ts) 以 32 MiB 为直传阈值。大文件使用内嵌 tusd 和 4 MiB 分片，创建会话后用 HEAD 查偏移、PATCH 续传，最后读取上传结果。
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

### 改动时如何验证

用两个引用同一源文件的作品验证删除和换源。移除其中一个引用后，另一个作品仍应能播放。最后一个引用消失后检查孤立标记，并验证保留期内重新引用不会误删。对转码任务分别检查重复提交、进程重启和失败重试，核对队列状态与最终流返回的文件。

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
 -count=1`，验证连续重生成及重新提取后的图片尺寸、缓存标识与旧文件引用。

## 上传与处理

音质区间、FLAC 的 Ogg 副本、默认选档和旧文件补齐见[音质判定、播放与下载](audio-quality.md)。

```mermaid
flowchart TD
  Input{"文件大于 32 MiB？"} -->|否| Direct["普通上传"]
  Input -->|是| Tus["tus 断点续传"]
  Direct --> File["校验、去重、探测与文件登记"]
  Tus --> File
  File --> Entry["提交作品并挂载文件"]
  Entry -->|按策略| Queue["转码队列"]
  Queue --> Worker["串行处理档位"] --> Link["关联可播放文件"]
  Entry -->|适用时| Loud["独立异步响度分析"] --> Gain["更新条目 gain"]
```

1. 主站 [upload.ts](../../Web/src/api/upload.ts) 以 32 MiB 为直传阈值。大文件使用内嵌 tusd 和 4 MiB 分片，创建会话后用 HEAD 查偏移、PATCH 续传，最后读取上传结果。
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

### 改动时如何验证

用两个引用同一源文件的作品验证删除和换源。移除其中一个引用后，另一个作品仍应能播放。最后一个引用消失后检查孤立标记，并验证保留期内重新引用不会误删。对转码任务分别检查重复提交、进程重启和失败重试，核对队列状态与最终流返回的文件。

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
