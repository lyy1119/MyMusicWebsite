-- =============================================================================
--  MyMusicWebsite · 数据库结构 (SQLite · schema v11)
-- =============================================================================
--  v11 变更（2026-12）
--    · media_relations.quality 增加 lossless_ogg：无损音频的 Ogg 封装版本
--      （FLAC in Ogg，避免部分浏览器对裸 .flac 流/异常的接受度问题）
--  v10 变更（2026-12）
--    · media_relations.role 增加 video_web_720（720p 网页版，码率上限 2.5 Mbps），
--      配合 video_web（1080p，上限 4.5 Mbps）与 video_web_low（480p，上限 1.2 Mbps）形成清晰度阶梯
--  v8 变更（2026-12）
--    · lyrics.encoding：歌词文件编码（auto/utf-8/gb18030/big5/utf-16le/utf-16be），
--      读取时转成 UTF-8 输出，解决 GB2312/GBK 歌词乱码
--  v7 变更（2026-12）
--    · 新增 lyrics：歌词库（歌词文件 + 归属人 + 私密/公开），文件层面按 sha256 去重
--    · media_entries 增加 linked_mv_entry_id / linked_audio_entry_id：
--      MV 与歌曲可以互相关联，音乐播放页据此提供「看 MV」入口
--  v6 变更（2026-12）
--    · media_relations.role 增加 video_web_low：视频的低码率网页版本，
--      供播放页/小播放器切换清晰度（上传时后台转码生成）
--  v5 变更（2026-12）
--    · media_relations.role 增加 video_web：浏览器通用版本（H.264/AAC MP4），
--      源视频编码不被浏览器支持时（如 HEVC/mkv）由后端转码生成，播放时优先使用
--  v4 变更（2026-12）
--    · files 新增 uploaded_by：记录首个上传者，用于「我上传的文件」列表与配额归属；
--      同一 sha256 秒传命中时不改归属，也不重复计费
--  v3 变更（2026-12）
--    · 新增 listen_history：收听历史、断点续播位置与播放次数（每人每曲一条，UPSERT）
--    · 大文件分片上传走 tus 协议（内嵌 tusd），上传会话与偏移状态存 Redis，故不新增表
--  v2 变更（2026-12）
--    · 邮箱验证码与会话 token 改由 Redis 承载，从 SQLite 移除 email_codes / sessions 两张表
--    · TOTP 与个性化主题本阶段暂缓，相关表与字段仅作占位保留（详见 Readme 第三节）
--  设计目标：严格对齐 Readme.md 的存储相关需求
--    · 1.1 角色权限：admin / user / audience，账号由管理员创建，默认仅邮箱验证码可登录
--    · 1.2 认证生命周期：邮箱验证码、密码、会话吊销、邮箱二次校验（TOTP 暂缓）
--        —— 验证码与令牌属短生命周期数据，落 Redis，不落 SQLite
--    · 1.3 内容与媒体：实体(Songs 逻辑层) 与 介质(Files 物理层) 分离，
--        Media_Relations 关联多音质音频 / MV / 歌词 / 封面；SHA-256 秒传 + Ref_Count 引用计数 GC
--    · 1.4 分享：分享码定向分享 / 全局共享，预留游客查看能力
--    · 1.5 UI 引擎：主题只允许 CSS + JSON 配置（禁止 JS），全站默认可被管理员配置
--    · 1.6 部署：SQLite 嵌入式，保留迁移到 MySQL/PostgreSQL 的结构清晰度
--
--  命名映射（Readme 术语 → 本结构）
--    Songs         → media_entries        （逻辑实体；kind=song|mv，MV 与歌曲共用一套元数据）
--    Files         → files                （物理文件；sha256 唯一、ref_count 引用计数）
--    Media_Relations → media_relations    （entry × file 的关联，role 表示用途）
--
--  启动时整份脚本都会以 IF NOT EXISTS 方式执行（幂等），
--  因此旧库升级时缺失的表/索引/触发器会被自动补齐；列级与约束级变更另由 Go 侧迁移处理。
--
--  通用约定
--    · 主键统一 TEXT UUID（v4/v7），业务可读的编号另设 UNIQUE 列（如 users.handle）
--    · 时间统一 INTEGER Unix 秒（unixepoch()），便于排序、索引与 Go 侧直读
--    · 金额/容量统一 INTEGER 字节数，避免浮点误差
--    · 软删除：业务层用 *_at 标记，GC 任务负责物理回收
--    · 所有外键在连接上开启 PRAGMA foreign_keys = ON; （SQLite 默认关闭）
--    · 最低 SQLite 版本 3.38（unixepoch()）; 已在 3.40 上验证
-- =============================================================================

PRAGMA foreign_keys = ON;

-- 迁移版本表：由后端启动时读取/写入，单一来源记录 schema 版本
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL,
    applied_at INTEGER NOT NULL DEFAULT (unixepoch())
);

-- =============================================================================
--  1. 系统配置（运行时可改；SMTP/存储路径等敏感项仍由环境变量注入，不落库）
-- =============================================================================
CREATE TABLE IF NOT EXISTS settings (
    key         TEXT PRIMARY KEY,
    value       TEXT NOT NULL,                       -- 标量或 JSON 文本
    description TEXT,
    updated_by  TEXT REFERENCES users(id) ON DELETE SET NULL,
    updated_at  INTEGER NOT NULL DEFAULT (unixepoch())
);

-- =============================================================================
--  2. 用户与角色（Readme 1.1）
--     · 不开放公共注册：账号由管理员创建，status='pending' 表示待首次激活
--     · handle 即“用户ID/昵称”，可登录；audience 不允许修改（应用层限制）
--     · password_hash 为空 => 只能走邮箱验证码登录（TOTP 相关字段暂缓启用，仅占位）
-- =============================================================================
CREATE TABLE IF NOT EXISTS users (
    id                  TEXT PRIMARY KEY,
    handle              TEXT NOT NULL COLLATE NOCASE UNIQUE,
    email               TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name        TEXT,
    role                TEXT NOT NULL DEFAULT 'audience'
                        CHECK (role IN ('admin', 'user', 'audience')),

    -- 认证材料
    password_hash       TEXT,                        -- Argon2id 编码串；NULL = 未设置密码
    password_updated_at INTEGER,
    totp_secret         TEXT,                        -- 预留：Base32 密钥；NULL = 未绑定 TOTP
    totp_enabled        INTEGER NOT NULL DEFAULT 0 CHECK (totp_enabled IN (0, 1)),  -- 预留：TOTP 暂缓

    -- 上传配额（Readme 1.1：-1 代表无限制；audience 不允上传，恒为 0）
    upload_limit_bytes  INTEGER NOT NULL DEFAULT -1 CHECK (upload_limit_bytes >= -1),
    upload_used_bytes   INTEGER NOT NULL DEFAULT 0  CHECK (upload_used_bytes  >= 0),

    status              TEXT NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending', 'active', 'suspended')),

    -- 管理员可禁止某个账号自助修改密码（只影响 /me/password，管理员仍可代改）
    password_change_locked INTEGER NOT NULL DEFAULT 0 CHECK (password_change_locked IN (0, 1)),
    last_login_at       INTEGER,
    created_at          INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at          INTEGER NOT NULL DEFAULT (unixepoch()),

    CHECK (role <> 'audience' OR upload_limit_bytes = 0),
    CHECK (upload_used_bytes = 0 OR upload_limit_bytes = -1 OR upload_used_bytes <= upload_limit_bytes),
    CHECK (totp_enabled = 0 OR totp_secret IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS ix_users_role_status ON users(role, status);

-- =============================================================================
--  3. 主题与 UI 引擎（Readme 1.5 · 本阶段暂缓）
--     · 个性化主题暂不实现，先只提供内置「白色 / 黑色」两套样式；
--       本表仅作占位，管理员全站默认样式与用户自定义 CSS 待后续启用
--     · 只允许 CSS 文本 + 补充性 JSON 配置，禁止上传 JS
--     · scope='global' 为全站默认样式（管理员配置，唯一一行）
--     · scope='user'   为个人自定义样式，owner_id 必填
--   注意：CSS 的内容安全（禁 @import / expression / javascript: 等）在应用层校验，
--         数据库只保证结构与归属。
-- =============================================================================
CREATE TABLE IF NOT EXISTS themes (
    id           TEXT PRIMARY KEY,
    owner_id     TEXT REFERENCES users(id) ON DELETE CASCADE,   -- 全局主题为 NULL
    scope        TEXT NOT NULL DEFAULT 'user' CHECK (scope IN ('global', 'user')),
    name         TEXT NOT NULL,
    base_variant TEXT NOT NULL DEFAULT 'dark' CHECK (base_variant IN ('light', 'dark')),
    css_text     TEXT NOT NULL DEFAULT '',            -- 用户自定义 CSS
    config_json  TEXT NOT NULL DEFAULT '{}',          -- 背景/颜色/布局等结构化配置
    is_active    INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch()),

    CHECK ((scope = 'global' AND owner_id IS NULL) OR (scope = 'user' AND owner_id IS NOT NULL))
);

-- 全站默认主题只能有一条
CREATE UNIQUE INDEX IF NOT EXISTS ux_themes_single_global ON themes(scope) WHERE scope = 'global';
CREATE INDEX IF NOT EXISTS ix_themes_owner ON themes(owner_id, is_active);

-- 个人偏好（独立成表，避免 users ↔ themes 相互外键成环）
CREATE TABLE IF NOT EXISTS user_preferences (
    user_id      TEXT PRIMARY KEY REFERENCES users(id)   ON DELETE CASCADE,
    theme_id     TEXT          REFERENCES themes(id)     ON DELETE SET NULL,
    color_scheme TEXT NOT NULL DEFAULT 'dark' CHECK (color_scheme IN ('light', 'dark', 'auto')),
    locale       TEXT NOT NULL DEFAULT 'zh-CN',
    prefs_json   TEXT NOT NULL DEFAULT '{}',          -- 播放器/布局等扩展偏好
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch())
);

-- =============================================================================
--  4. 认证扩展（本阶段暂缓，仅保留占位）
--     · 邮箱验证码与会话 token 改由 Redis 承载，不再落 SQLite：
--       这类数据高频读写、TTL 短、允许失效后重登，是内存库的典型场景；
--       键设计见 Readme 第三节《3.2 认证类数据改用 Redis》
--     · TOTP 双因素认证本阶段不实现，下方恢复码表仅作占位，
--       后续启用时补一次非破坏性迁移即可
-- =============================================================================

-- TOTP 一次性恢复码（预留，当前版本不写入）
CREATE TABLE IF NOT EXISTS totp_recovery_codes (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  TEXT NOT NULL,
    used_at    INTEGER,
    created_at INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE INDEX IF NOT EXISTS ix_recovery_user ON totp_recovery_codes(user_id, used_at);

-- =============================================================================
--  5. 物理介质层 Files（Readme 1.3 / 1.6）
--     · sha256 唯一 => 秒传：命中既有记录直接复用，ref_count 增加
--     · ref_count 由触发器随 media_relations 增删自动维护
--     · orphaned_at 在引用计数归零时写入，供 GC 任务延迟物理删除
-- =============================================================================
CREATE TABLE IF NOT EXISTS files (
    id              TEXT PRIMARY KEY,
    sha256          TEXT    NOT NULL UNIQUE,          -- 内容寻址，秒传/去重依据
    size_bytes      INTEGER NOT NULL CHECK (size_bytes > 0),
    mime_type       TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('audio', 'video', 'lyrics', 'image', 'other')),
    storage_path    TEXT    NOT NULL UNIQUE,          -- 相对 MEDIA_ROOT 的路径
    original_name   TEXT,
    uploaded_by     TEXT REFERENCES users(id) ON DELETE SET NULL,  -- 首次上传者（秒传不改写）
    ref_count       INTEGER NOT NULL DEFAULT 0 CHECK (ref_count >= 0),
    orphaned_at     INTEGER,
    last_ref_at     INTEGER,

    -- ffprobe 探测结果（供音质阶梯判断与前端展示）
    duration_ms     INTEGER,
    bitrate_kbps    INTEGER,
    codec           TEXT,
    sample_rate     INTEGER,
    bits_per_sample INTEGER,
    channels        INTEGER,
    width           INTEGER,
    height          INTEGER,
    probe_json      TEXT,

    created_at      INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE INDEX IF NOT EXISTS ix_files_kind   ON files(kind);
CREATE INDEX IF NOT EXISTS ix_files_owner ON files(uploaded_by, created_at);
CREATE INDEX IF NOT EXISTS ix_files_gc     ON files(orphaned_at) WHERE orphaned_at IS NOT NULL;

-- =============================================================================
--  6. 逻辑实体层 media_entries（对应 Readme 的 Songs 表）
--     · 一个实体 = 一首歌 或 一支 MV，对外的“歌曲 ID”
--     · 与 files 完全解耦：实体存在与否不直接对应物理文件（由 relations 绑定）
-- =============================================================================
CREATE TABLE IF NOT EXISTS media_entries (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL DEFAULT 'song' CHECK (kind IN ('song', 'mv')),
    title        TEXT NOT NULL,
    artist       TEXT,
    album        TEXT,
    track_no     INTEGER,
    release_year INTEGER,
    genre        TEXT,
    description  TEXT,
    admin_note   TEXT,                                -- 管理员可改的备注（内容安全要求）
    -- 音频 ↔ MV 关联：歌曲指向自己的 MV，MV 指回音频条目
    linked_mv_entry_id    TEXT REFERENCES media_entries(id) ON DELETE SET NULL,
    linked_audio_entry_id TEXT REFERENCES media_entries(id) ON DELETE SET NULL,

    owner_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    visibility   TEXT NOT NULL DEFAULT 'private'
                 CHECK (visibility IN ('private', 'shared', 'global')),
    -- 是否允许他人下载原始/各码率文件；由上传者或管理员开关
    downloadable INTEGER NOT NULL DEFAULT 0,
    -- 画质白名单 JSON：{"audio":[...],"video":[...]}；空串表示不限制
    allowed_qualities TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'processing'
                 CHECK (status IN ('processing', 'ready', 'failed', 'deleted')),
    play_count   INTEGER NOT NULL DEFAULT 0 CHECK (play_count >= 0),
    -- 声音平衡增益（线性振幅，1 = 不调整）；由响度分析计算：10^((目标 LUFS - 实测 LUFS)/20)
    gain         REAL    NOT NULL DEFAULT 1,

    created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    deleted_at   INTEGER
);

CREATE INDEX IF NOT EXISTS ix_entries_owner   ON media_entries(owner_id, status);
CREATE INDEX IF NOT EXISTS ix_entries_public  ON media_entries(visibility, status);
CREATE INDEX IF NOT EXISTS ix_entries_title   ON media_entries(title);

-- =============================================================================
--  7. 关联层 media_relations（对应 Readme 的 Media_Relations 表）
--     role：audio（按 quality 多档）/ video（MV）/ lyrics / cover_large(512) / cover_small(64)
--     · quality 档位对齐 Readme 1.3：fluent 96-128k、hq 192-320k、lossless FLAC16/44.1、
--       hires FLAC24/48-192
--     · is_primary：实体主音频（原始上传或最高可用音质），全实体唯一
--     · derived_from_relation_id：转码/分离产物回溯到来源音轨
-- =============================================================================
CREATE TABLE IF NOT EXISTS media_relations (
    id                      TEXT PRIMARY KEY,
    entry_id                TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    file_id                 TEXT NOT NULL REFERENCES files(id)         ON DELETE RESTRICT,
    role                    TEXT NOT NULL CHECK (role IN ('audio', 'video', 'video_web', 'video_web_720', 'video_web_low', 'lyrics', 'cover_large', 'cover_medium', 'cover_small')),
    quality                 TEXT CHECK (quality IN ('fluent', 'standard', 'hq', 'lossless', 'hires', 'lossless_ogg', 'original')),
    is_primary              INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
    source                  TEXT NOT NULL DEFAULT 'upload'
                            CHECK (source IN ('upload', 'transcoded', 'extracted', 'replaced')),
    original_quality        INTEGER NOT NULL DEFAULT 0 CHECK (original_quality IN (0, 1)),
    derived_from_relation_id TEXT REFERENCES media_relations(id) ON DELETE SET NULL,
    created_at              INTEGER NOT NULL DEFAULT (unixepoch()),

    CHECK (role <> 'audio' OR quality IS NOT NULL),
    CHECK (role =  'audio' OR quality IS NULL)
);

-- 同一实体每种音质（按 source 区分）仅一条：
-- Hi-Res 源会同时存在「原声（upload）」与「1500kbps 转码（transcoded）」两条 hires
CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_audio ON media_relations(entry_id, quality, source) WHERE role = 'audio';
-- 视频各版本、歌词、封面各尺寸分别仅一条
CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_single ON media_relations(entry_id, role)
    WHERE role IN ('video', 'video_web', 'video_web_720', 'video_web_low', 'lyrics', 'cover_large', 'cover_medium', 'cover_small');
-- 每个实体只有一个主音轨
CREATE UNIQUE INDEX IF NOT EXISTS ux_relations_primary ON media_relations(entry_id) WHERE is_primary = 1;
CREATE INDEX IF NOT EXISTS ix_relations_file ON media_relations(file_id);

-- ---- 引用计数自动维护（Readme 1.3：Ref_Count 归零后由 GC 清理物理文件）----
CREATE TRIGGER IF NOT EXISTS trg_relations_ref_inc
AFTER INSERT ON media_relations
BEGIN
    UPDATE files
       SET ref_count   = ref_count + 1,
           last_ref_at = unixepoch(),
           orphaned_at = NULL
     WHERE id = NEW.file_id;
END;

CREATE TRIGGER IF NOT EXISTS trg_relations_ref_dec
AFTER DELETE ON media_relations
BEGIN
    UPDATE files
       SET ref_count   = MAX(ref_count - 1, 0),
           orphaned_at = CASE WHEN ref_count <= 1 THEN unixepoch() ELSE orphaned_at END
     WHERE id = OLD.file_id;
END;

-- 关联改指向另一个文件时，计数随之平移（正常流程不会出现，防御性兜底）
CREATE TRIGGER IF NOT EXISTS trg_relations_ref_move
AFTER UPDATE OF file_id ON media_relations
WHEN OLD.file_id <> NEW.file_id
BEGIN
    UPDATE files
       SET ref_count   = MAX(ref_count - 1, 0),
           orphaned_at = CASE WHEN ref_count <= 1 THEN unixepoch() ELSE orphaned_at END
     WHERE id = OLD.file_id;

    UPDATE files
       SET ref_count   = ref_count + 1,
           last_ref_at = unixepoch(),
           orphaned_at = NULL
     WHERE id = NEW.file_id;
END;

-- =============================================================================
--  8. 异步任务队列（ffmpeg 转码/分离/封面/探测 + GC 清理由 Go 侧 worker 消费）
-- =============================================================================
CREATE TABLE IF NOT EXISTS media_jobs (
    id             TEXT PRIMARY KEY,
    job_type       TEXT NOT NULL CHECK (job_type IN (
                       'probe', 'transcode', 'extract_audio',
                       'extract_cover', 'extract_lyrics',
                       'gc_file', 'rehash')),
    entry_id       TEXT REFERENCES media_entries(id) ON DELETE CASCADE,
    file_id        TEXT REFERENCES files(id)         ON DELETE CASCADE,
    target_quality TEXT CHECK (target_quality IN ('fluent', 'standard', 'hq', 'lossless', 'hires')),
    status         TEXT NOT NULL DEFAULT 'queued'
                   CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'canceled')),
    attempts       INTEGER NOT NULL DEFAULT 0,
    max_attempts   INTEGER NOT NULL DEFAULT 3,
    last_error     TEXT,
    payload_json   TEXT,
    created_at     INTEGER NOT NULL DEFAULT (unixepoch()),
    started_at     INTEGER,
    finished_at    INTEGER
);

CREATE INDEX IF NOT EXISTS ix_jobs_pick ON media_jobs(status, created_at);

-- =============================================================================
--  9. 歌单与分享（Readme 1.4）
-- =============================================================================
CREATE TABLE IF NOT EXISTS playlists (
    id             TEXT PRIMARY KEY,
    owner_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    description    TEXT,
    cover_entry_id TEXT REFERENCES media_entries(id) ON DELETE SET NULL,
    kind           TEXT NOT NULL DEFAULT 'normal' CHECK (kind IN ('normal', 'received')),
    created_at     INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at     INTEGER NOT NULL DEFAULT (unixepoch()),
    deleted_at     INTEGER
);

CREATE INDEX IF NOT EXISTS ix_playlists_owner ON playlists(owner_id, deleted_at);

CREATE TABLE IF NOT EXISTS playlist_items (
    id          TEXT PRIMARY KEY,
    playlist_id TEXT NOT NULL REFERENCES playlists(id)     ON DELETE CASCADE,
    entry_id    TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    position    REAL NOT NULL,                        -- 浮点排序，便于拖拽插入
    added_by    TEXT REFERENCES users(id) ON DELETE SET NULL,
    added_at    INTEGER NOT NULL DEFAULT (unixepoch()),
    UNIQUE (playlist_id, entry_id)
);

CREATE INDEX IF NOT EXISTS ix_playlist_items_order ON playlist_items(playlist_id, position);

-- 分享：定向分享码 或 全局共享；allow_guest 为后续开放游客查看预留
CREATE TABLE IF NOT EXISTS shares (
    id          TEXT PRIMARY KEY,
    code        TEXT NOT NULL UNIQUE,                 -- 定向分享码（人可读口令）
    target_type TEXT NOT NULL CHECK (target_type IN ('playlist', 'entry')),
    playlist_id TEXT REFERENCES playlists(id)     ON DELETE CASCADE,
    entry_id    TEXT REFERENCES media_entries(id) ON DELETE CASCADE,
    created_by  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    mode        TEXT NOT NULL DEFAULT 'code' CHECK (mode IN ('code', 'global')),
    permission  TEXT NOT NULL DEFAULT 'read' CHECK (permission IN ('read', 'clone')),
    max_uses    INTEGER CHECK (max_uses IS NULL OR max_uses > 0),
    use_count   INTEGER NOT NULL DEFAULT 0 CHECK (use_count >= 0),
    allow_guest INTEGER NOT NULL DEFAULT 0 CHECK (allow_guest IN (0, 1)),
    expires_at  INTEGER,
    revoked_at  INTEGER,
    created_at  INTEGER NOT NULL DEFAULT (unixepoch()),

    CHECK ((target_type = 'playlist' AND playlist_id IS NOT NULL AND entry_id IS NULL)
        OR (target_type = 'entry'    AND entry_id    IS NOT NULL AND playlist_id IS NULL))
);

CREATE INDEX IF NOT EXISTS ix_shares_creator ON shares(created_by, created_at);

-- 接受分享后的授权关系（audience 以此“以歌单形式听取他人内容”）
CREATE TABLE IF NOT EXISTS share_grants (
    id         TEXT PRIMARY KEY,
    share_id   TEXT NOT NULL REFERENCES shares(id)  ON DELETE CASCADE,
    grantee_id TEXT NOT NULL REFERENCES users(id)   ON DELETE CASCADE,
    granted_at INTEGER NOT NULL DEFAULT (unixepoch()),
    UNIQUE (share_id, grantee_id)
);

CREATE INDEX IF NOT EXISTS ix_grants_grantee ON share_grants(grantee_id);

-- =============================================================================
--  10. 收听历史（Readme 1.1 听众：支持收听历史与断点续播）
--     · 每人每曲一条，重复收听做 UPSERT，避免历史表无限膨胀
--     · position_ms 供「继续播放」，total_played_ms 与 play_count 供统计
--     · completed 标记是否听完（>= 90% 由应用层判定）
-- =============================================================================
CREATE TABLE IF NOT EXISTS listen_history (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES users(id)         ON DELETE CASCADE,
    entry_id        TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    last_played_at  INTEGER NOT NULL DEFAULT (unixepoch()),
    position_ms     INTEGER NOT NULL DEFAULT 0 CHECK (position_ms >= 0),
    total_played_ms INTEGER NOT NULL DEFAULT 0 CHECK (total_played_ms >= 0),
    play_count      INTEGER NOT NULL DEFAULT 1 CHECK (play_count >= 0),
    completed       INTEGER NOT NULL DEFAULT 0 CHECK (completed IN (0, 1)),
    last_source     TEXT NOT NULL DEFAULT 'direct'
                    CHECK (last_source IN ('playlist', 'share', 'global', 'direct')),
    playlist_id     TEXT REFERENCES playlists(id) ON DELETE SET NULL,
    UNIQUE (user_id, entry_id)
);

CREATE INDEX IF NOT EXISTS ix_history_user_recent ON listen_history(user_id, last_played_at);
CREATE INDEX IF NOT EXISTS ix_history_resume      ON listen_history(user_id, completed, last_played_at);
CREATE INDEX IF NOT EXISTS ix_history_entry       ON listen_history(entry_id);

-- =============================================================================
--  11. 歌词库（Readme 1.3：歌词支持手动上传关联）
--     · 只存「哪个文件属于谁、叫什么、公开还是私密」，歌词内容在 files 里
--     · 同一文件（sha256）在 files 层已去重；这里再用 (owner_id, file_id) 防止重复登记
-- =============================================================================
CREATE TABLE IF NOT EXISTS lyrics (
    id         TEXT PRIMARY KEY,
    owner_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    file_id    TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'public')),
    -- 歌词文件编码；auto 表示读取时自动判断（GB2312/GBK 会按 GB18030 解码）
    encoding   TEXT NOT NULL DEFAULT 'auto'
               CHECK (encoding IN ('auto', 'utf-8', 'gb18030', 'big5', 'utf-16le', 'utf-16be')),
    created_at INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
    UNIQUE (owner_id, file_id)
);

CREATE INDEX IF NOT EXISTS ix_lyrics_owner ON lyrics(owner_id, created_at);
CREATE INDEX IF NOT EXISTS ix_lyrics_public ON lyrics(visibility, created_at);

-- =============================================================================
--  12. 审计日志（管理动作留痕：建删用户、改配额、改备注、删内容等）
-- =============================================================================
CREATE TABLE IF NOT EXISTS audit_logs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_id    TEXT REFERENCES users(id) ON DELETE SET NULL,
    action      TEXT NOT NULL,                        -- user.create / media.delete / quota.update ...
    target_type TEXT,
    target_id   TEXT,
    detail_json TEXT,
    client_ip   TEXT,
    user_agent  TEXT,
    created_at  INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE INDEX IF NOT EXISTS ix_audit_created ON audit_logs(created_at);
CREATE INDEX IF NOT EXISTS ix_audit_actor   ON audit_logs(actor_id, created_at);
CREATE INDEX IF NOT EXISTS ix_audit_target  ON audit_logs(target_type, target_id);

-- 注册申请：访客填邮箱 + 想要的用户 ID 提交，管理员在后台审核
CREATE TABLE IF NOT EXISTS registration_requests (
    id            TEXT PRIMARY KEY,
    handle        TEXT NOT NULL COLLATE NOCASE,
    email         TEXT NOT NULL COLLATE NOCASE,
    note          TEXT,                              -- 申请人留言（可选）
    status        TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'approved', 'rejected')),
    reject_reason TEXT,
    reviewed_by   TEXT REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at   INTEGER,
    created_at    INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at    INTEGER NOT NULL DEFAULT (unixepoch()),
    -- 申请来源，便于排查刷注册
    ip            TEXT,
    user_agent    TEXT
);

-- 同一个邮箱/ID 同时只能有一条待审申请（历史记录可以有多条）
CREATE UNIQUE INDEX IF NOT EXISTS idx_reg_pending_email
    ON registration_requests(email) WHERE status = 'pending';
CREATE UNIQUE INDEX IF NOT EXISTS idx_reg_pending_handle
    ON registration_requests(handle) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_reg_status_created
    ON registration_requests(status, created_at DESC);

-- 歌曲与 MV 的多对多挂载关系（一首歌可以挂多个 MV）。
-- 旧字段 media_entries.linked_mv_entry_id 保留做兼容，迁移时会把它的值搬进本表。
CREATE TABLE IF NOT EXISTS entry_mv_links (
    id            TEXT PRIMARY KEY,
    song_entry_id TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    mv_entry_id   TEXT NOT NULL REFERENCES media_entries(id) ON DELETE CASCADE,
    created_at    INTEGER NOT NULL DEFAULT (unixepoch()),
    UNIQUE (song_entry_id, mv_entry_id)
);
CREATE INDEX IF NOT EXISTS idx_entry_mv_links_song ON entry_mv_links(song_entry_id);

-- 播放副本 → 单文件 fMP4 + VOD 清单。以文件为单位去重，源关联仍由 media_relations 管理。
CREATE TABLE IF NOT EXISTS media_streams (
    file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    media_file_id TEXT NOT NULL REFERENCES files(id) ON DELETE RESTRICT,
    manifest_file_id TEXT NOT NULL REFERENCES files(id) ON DELETE RESTRICT,
    created_at INTEGER NOT NULL DEFAULT (unixepoch()),
    CHECK (file_id <> media_file_id AND file_id <> manifest_file_id AND media_file_id <> manifest_file_id)
);
CREATE INDEX IF NOT EXISTS ix_stream_media ON media_streams(media_file_id);
CREATE INDEX IF NOT EXISTS ix_stream_manifest ON media_streams(manifest_file_id);
CREATE TRIGGER IF NOT EXISTS stream_files_insert AFTER INSERT ON media_streams BEGIN
    UPDATE files SET ref_count = ref_count + 1, last_ref_at = unixepoch(), orphaned_at = NULL
    WHERE id IN (NEW.media_file_id, NEW.manifest_file_id);
END;
CREATE TRIGGER IF NOT EXISTS stream_files_delete AFTER DELETE ON media_streams BEGIN
    UPDATE files SET ref_count = MAX(ref_count - 1, 0),
        orphaned_at = CASE WHEN ref_count <= 1 THEN unixepoch() ELSE orphaned_at END
    WHERE id IN (OLD.media_file_id, OLD.manifest_file_id);
END;
