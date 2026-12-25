import type { Quality } from '../../../Shared/quality';
/** 后端契约类型：与 /api 的请求/响应一一对应。 */

export type Role = 'admin' | 'user' | 'audience';
export type ColorScheme = 'light' | 'dark' | 'auto';
export type { Quality };
export type EntryKind = 'song' | 'mv';
export type Visibility = 'private' | 'shared' | 'global';
export type EntryStatus = 'processing' | 'ready' | 'failed' | 'deleted';
export type RelationRole =
  | 'audio'
  | 'video'
  /** 后端转码出的浏览器通用版本（H.264/AAC MP4）：1080p / 720p / 480p */
  | 'video_web'
  | 'video_web_720'
  | 'video_web_low'
  | 'lyrics'
  | 'cover_large'
  /** 媒体库卡片用的 128×128 封面 */
  | 'cover_medium'
  | 'cover_small';
export type RelationSource = 'upload' | 'transcoded' | 'extracted' | 'replaced';
export type FileKind = 'audio' | 'video' | 'lyrics' | 'image' | 'other';
export type HistorySource = 'playlist' | 'share' | 'global' | 'direct';
export type HistoryFilter = 'all' | 'in_progress' | 'completed';
export type SortOption = '-created_at' | 'created_at' | '-play_count' | 'title' | 'artist' | 'album';
export type UploadState = 'uploading' | 'finalizing' | 'completed' | 'failed' | 'expired';

/* ------------------------------- 认证 ------------------------------- */

export interface LoginPayload {
  type: 'email_code' | 'password';
  identity: string;
  credential: string;
}

export interface RequestCodePayload {
  email: string;
  /** 与后端 codePurposes 对齐 */
  purpose: 'login' | 'password_change' | 'email_change' | 'account_init';
}

export interface LoginResponse {
  access_token: string;
  token_type: string;
  expires_in: number;
  refresh_token: string;
  refresh_expires_in: number;
  user: User;
}

/* ------------------------------- 用户 ------------------------------- */

export interface User {
  id: string;
  handle: string;
  email: string;
  display_name: string;
  role: Role;
  status: string;
  upload_limit_bytes: number;
  upload_used_bytes: number;
  has_password: boolean;
  /** 管理员禁止该账号修改密码 */
  password_change_locked?: boolean;
  totp_enabled: boolean;
  /** 时间戳可能是 RFC3339 字符串或 Unix 秒/毫秒整数，展示层统一格式化 */
  last_login_at: string | number | null;
  created_at: string | number;
  updated_at: string | number;
}

/** 导航与播放器两种界面样式 */
export type UIStyle = 'dock' | 'classic';

export interface Preferences {
  color_scheme: ColorScheme;
  locale: string;
  /** 页面导航：dock=底部泊靠，classic=顶栏右侧 */
  nav_style: UIStyle;
  /** 播放小组件：dock=悬浮胶囊，classic=贴底整条 */
  player_style: UIStyle;
  /** 控件主题色 #rrggbb；空串表示用内置默认色 */
  accent: string;
  /** 播放页是否用封面做毛玻璃背景 */
  cover_background: boolean;
  /** 分别控制歌曲页 / MV 页是否生效 */
  cover_background_songs: boolean;
  cover_background_mv: boolean;
  /** 背景模糊强度（px） */
  cover_background_blur: number;
  /** 默认音质（hires/lossless/hq/standard/fluent） */
  default_audio_quality: string;
  /** 默认画质（high/medium/fluent/original） */
  default_video_quality: string;
}

export interface Quota {
  limit_bytes: number;
  used_bytes: number;
}

/** GET/PATCH /api/me：user + preferences + quota */
export interface Me extends User {
  preferences: Preferences;
  quota: Quota;
}

export interface UpdateMePayload {
  display_name?: string;
  handle?: string;
  /** 修改自己的邮箱（登录验证码收件地址） */
  email?: string;
  color_scheme?: ColorScheme;
  locale?: string;
  nav_style?: UIStyle;
  player_style?: UIStyle;
  accent?: string;
  cover_background?: boolean;
  cover_background_songs?: boolean;
  cover_background_mv?: boolean;
  cover_background_blur?: number;
  default_audio_quality?: string;
  default_video_quality?: string;
}

/* ------------------------------- 媒体 ------------------------------- */

export interface QualitySet {
  qualities: Quality[];
}

/** 封面尺寸：large=512、medium=128（媒体库卡片）、small=64（列表小图） */
export type CoverSize = 'large' | 'medium' | 'small';

/** 可下载的码率档位（GET /api/media/entries/{id}/download?kind=…&quality=） */
export interface DownloadOption {
  quality: string;
  label: string;
  kind: 'audio' | 'video';
  mime_type: string;
  size_bytes: number;
  ext: string;
}

/** 画质白名单：audio 与 video 各自一组客户端画质键 */
export interface AllowedQualities {
  audio?: string[];
  video?: string[];
}

export interface MediaEntrySummary {
  hls_enabled?: boolean;
  hls?: Record<string, string>;
  id: string;
  kind: EntryKind;
  title: string;
  artist: string | null;
  album: string | null;
  duration_ms: number | null;
  status: EntryStatus;
  visibility: Visibility;
  /** 上传者是否开放下载（详情页展示下载入口） */
  downloadable?: boolean;
  /** 挂载的 MV 列表（单歌曲多 MV） */
  linked_mvs?: LinkedMVSummary[];
  linked_mv_ids?: string[];
  /**
   * 允许播放的画质白名单（按类型分组）。null/undefined 表示不限制。
   * 存在时前端只能在这些档位里切换，后端也会严格拦截其它档位。
   */
  allowed_qualities?: AllowedQualities | null;
  owner_id: string;
  play_count: number;
  /** 声音平衡增益（线性振幅，1 = 不调整）；响度目标默认 -16 LUFS */
  gain?: number;
  qualities: Quality[];
  has_mv: boolean;
  /** 是否已经生成浏览器通用视频（video_web 关联）；false 时 MV 仍可能无法在浏览器里播放 */
  has_web_video: boolean;
  has_web_video_720?: boolean;
  has_cover?: boolean;
  /** 画质标记：1080p / 720p / 480p 之类，按现存最高视频档位计算 */
  video_label?: string | null;
  video_max_height?: number;
  /** 原始视频文件能否在浏览器直接播放（决定是否提供「原画」档） */
  has_original_video?: boolean;
  /** 原始视频自身的分辨率标记，例如 1080p */
  original_video_label?: string | null;
  has_web_video_low?: boolean;
  /** 是否已经转出网页兜底音频（transcoded AAC）；false 时无损/Hi-Res 只能直接播原始文件 */
  has_web_audio: boolean;
  cover_url: string | null;
  created_at: string | number;
  /** 歌曲 → 它的 MV 条目 id；没有关联时为 null */
  linked_mv_id: string | null;
  /** MV → 它的歌曲条目 id；没有关联时为 null */
  linked_audio_id: string | null;
  /** 已挂的歌词文件 id（files.id，不是歌词库记录 id） */
  lyrics_file_id: string | null;
}

export interface FileRef {
  id: string;
  sha256: string;
  size_bytes: number;
  mime_type: string;
  kind: FileKind;
  original_name?: string | null;
  duration_ms?: number | null;
  bitrate_kbps?: number | null;
  codec?: string | null;
}

export interface MediaRelation {
  id: string;
  role: RelationRole;
  quality: Quality | null;
  is_primary: boolean;
  source: RelationSource;
  file: FileRef;
  created_at?: number;
}

/** 挂载在歌曲上的 MV 摘要（单歌曲多 MV） */
export interface LinkedMVSummary {
  id: string;
  title: string;
  artist: string | null;
  duration_ms: number | null;
  has_cover: boolean;
  video_label: string | null;
  cover_url: string;
}

export interface MediaEntry extends MediaEntrySummary {
  description: string | null;
  admin_note: string | null;
  track_no: number | null;
  release_year: number | null;
  genre: string | null;
  relations: MediaRelation[];
  /** 可下载的码率档位（仅在开启下载时有意义） */
  download_options?: DownloadOption[];
  updated_at: string | number;
  /** 详情接口额外返回：当前挂着的歌词库记录（没挂时后端直接省略该字段） */
  lyrics?: Lyric | null;
}

export interface Page<T> {
  items: T[];
  total: number;
  page: number;
  page_size: number;
}

export type MediaEntryPage = Page<MediaEntrySummary>;

export interface ListEntriesQuery {
  page?: number;
  page_size?: number;
  q?: string;
  kind?: EntryKind | '';
  sort?: SortOption;
  /** 只看某个用户创建的条目（「我的条目」用当前用户 id） */
  owner_id?: string;
}

/** 条目编辑（owner 或管理员）：只提交要改的字段。 */
export interface UpdateEntryPayload {
  title?: string;
  artist?: string;
  album?: string;
  genre?: string;
  description?: string;
  visibility?: Visibility;
  /** 是否允许他人下载（由上传者或管理员设置） */
  downloadable?: boolean;
  /** 画质白名单；传 {} 表示清除限制 */
  allowed_qualities?: AllowedQualities;
  track_no?: number;
  release_year?: number;
  /** 歌词库记录 id；传空串表示解除已挂歌词 */
  lyrics_id?: string;
  /** 歌曲传 MV 的 id / MV 传歌曲的 id；传空串表示解除关联 */
  linked_entry_id?: string;
  /** 封面：传图片文件 id 表示替换；传空串表示移除封面 */
  cover_file_id?: string;
  /** 封面：取用某个可见条目的封面（服务端直接复用同一份文件，不复制） */
  cover_from_entry_id?: string;
}

/**
 * 创建条目（POST /media/entries）的响应。
 * 视频上传会额外抽出一条独立的歌曲条目，通过 audio_entry 返回。
 */
export interface MediaEntryCreated extends MediaEntry {
  audio_entry?: MediaEntry;
}

/* ------------------------------- 上传 ------------------------------- */

export interface UploadResponse {
  file: FileRef;
  deduplicated: boolean;
}

export interface UploadResult {
  upload_id: string;
  state: UploadState;
  file?: FileRef;
  deduplicated?: boolean;
  received_bytes?: number;
  error?: string | null;
}

/* ------------------------------- 历史 ------------------------------- */

/** 历史里的精简条目（后端只回必要字段） */
export interface HistoryEntryRef {
  id: string;
  title: string;
  artist: string | null;
  kind: EntryKind;
  duration_ms: number | null;
  cover_url: string | null;
}

export interface HistoryItem {
  entry_id: string;
  entry: HistoryEntryRef;
  last_played_at: string | number;
  position_ms: number;
  duration_ms?: number | null;
  play_count: number;
  completed: boolean;
  /** 0..1 的进度比例 */
  progress: number;
  source: HistorySource;
}

export type HistoryPage = Page<HistoryItem>;

export interface RecordHistoryPayload {
  entry_id: string;
  position_ms: number;
  duration_ms: number;
  source: HistorySource;
  playlist_id?: string;
  /** 显式标记已完成（切歌时清空续播点用） */
  completed?: boolean;
}

/* ------------------------------- 播放队列 ------------------------------- */

/** 播放页队列项：从媒体库摘要或历史条目归一化而来。 */
export interface PlayQueueItem extends HistoryEntryRef {
  /** 历史摘要、旧版会话可能没有完整播放数据。 */
  track?: import('../player/types').PlayerTrack;
}

/** 播放页通过 location.state 接收的上下文（刷新后丢失，回退为单曲循环）。 */
export interface PlayLocationState {
  queue?: PlayQueueItem[];
  index?: number;
  source?: HistorySource;
  playlist_id?: string;
}

/* ------------------------------- 歌单 ------------------------------- */

export type PlaylistKind = 'normal' | 'received';

export interface Playlist {
  id: string;
  owner_id: string;
  name: string;
  description: string | null;
  cover_entry_id: string | null;
  kind: PlaylistKind;
  item_count: number;
  created_at: number;
  updated_at: number;
}

export interface PlaylistItem {
  id: string;
  /** 浮点排序位：越小越靠前 */
  position: number;
  added_at: number;
  entry: MediaEntry;
}

export interface PlaylistDetail extends Omit<Playlist, 'item_count'> {
  item_count: number;
  items: PlaylistItem[];
}

export type PlaylistPage = Page<Playlist>;

export interface CreatePlaylistPayload {
  name: string;
  description?: string;
  cover_entry_id?: string;
}

export interface UpdatePlaylistPayload {
  name?: string;
  description?: string;
  cover_entry_id?: string;
}

/* ------------------------------- 歌词库 ------------------------------- */

export type LyricVisibility = 'private' | 'public';

/** 歌词库记录：内容本体在 files 表（按 sha256 去重），这里只是登记信息。 */
export interface Lyric {
  id: string;
  owner_id: string;
  file_id: string;
  name: string;
  visibility: LyricVisibility;
  created_at: number;
  updated_at: number;
  size_bytes: number;
  original_name: string | null;
  /** 被多少个条目引用（media_relations 里 role='lyrics' 的数量） */
  used_by: number;
  /** 文件编码：auto 表示读取时自动判断（GB2312/GBK 按 GB18030 解码） */
  encoding: LyricEncoding;
}

export type LyricEncoding = 'auto' | 'utf-8' | 'gb18030' | 'big5' | 'utf-16le' | 'utf-16be';

export type LyricPage = Page<Lyric>;

export interface ListLyricsQuery {
  q?: string;
  /** 只看自己登记的歌词 */
  mine?: boolean;
  page?: number;
  page_size?: number;
}

export interface CreateLyricPayload {
  /** 不传/auto 时由后端探测并记录 */
  encoding?: LyricEncoding;
  /** 先 POST /media/upload 拿到的文件 id（.lrc / .txt） */
  file_id: string;
  name?: string;
  visibility?: LyricVisibility;
}

export interface UpdateLyricPayload {
  encoding?: LyricEncoding;
  name?: string;
  visibility?: LyricVisibility;
}

/* ------------------------------- 错误 ------------------------------- */

export interface ProblemFieldError {
  field?: string;
  message?: string;
}

export interface Problem {
  title?: string;
  detail?: string;
  status?: number;
  errors?: ProblemFieldError[];
}
