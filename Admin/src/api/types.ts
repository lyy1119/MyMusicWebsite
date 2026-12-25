import type { Quality, AudioTier } from '../../../Shared/quality';
// 与后端 openapi.yaml（v2.1.0）保持一致的响应/请求类型。
// 约定：所有时间字段均为 Unix 秒；容量字段均为字节，-1 表示无限制。

export type Role = 'admin' | 'user' | 'audience';
export type UserStatus = 'pending' | 'active' | 'suspended';
export type JobType =
  | 'probe'
  | 'transcode'
  | 'extract_audio'
  | 'extract_cover'
  | 'extract_lyrics'
  | 'gc_file'
  | 'rehash';
export type JobStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled';
export type StorageKind = 'audio' | 'video' | 'image' | 'lyrics' | 'other';

/** 已落盘文件（/api/media/files 与上传结果共用）。 */
export interface FileRef {
  id: string;
  sha256: string;
  size_bytes: number;
  mime_type: string;
  kind: StorageKind;
  duration_ms: number | null;
  bitrate_kbps: number | null;
  codec: string | null;
  sample_rate: number | null;
  bits_per_sample: number | null;
  channels: number | null;
  width: number | null;
  height: number | null;
  original_name: string | null;
  uploaded_by: string | null;
  ref_count: number;
  created_at: number;
}

export type FilePage = Page<FileRef>;

/** POST /api/media/upload 的响应。 */
export interface UploadResponse {
  file: FileRef;
  deduplicated: boolean;
}

export type UploadState = 'uploading' | 'finalizing' | 'completed' | 'failed' | 'expired';

/** GET /api/media/uploads/{uploadId}/result 的响应。 */
export interface UploadResult {
  upload_id: string;
  state: UploadState;
  file?: FileRef;
  deduplicated?: boolean;
  received_bytes?: number;
  error?: string;
}

export interface User {
  id: string;
  handle: string;
  email: string;
  display_name: string | null;
  role: Role;
  status: UserStatus;
  upload_limit_bytes: number;
  upload_used_bytes: number;
  has_password: boolean;
  /** 管理员是否禁止该账号修改密码 */
  password_change_locked?: boolean;
  totp_enabled: boolean;
  last_login_at: number | null;
  created_at: number;
  updated_at: number;
}

export interface MePreferences {
  color_scheme?: 'light' | 'dark' | 'auto';
  locale?: string;
}

export interface MeQuota {
  limit_bytes: number;
  used_bytes: number;
}

export interface Me extends User {
  preferences?: MePreferences;
  quota?: MeQuota;
}

export interface LoginRequest {
  type: 'email_code' | 'password';
  identity: string;
  credential: string;
  remember?: boolean;
}

export interface LoginResponse {
  access_token: string;
  token_type: 'Bearer';
  expires_in: number;
  refresh_token: string;
  refresh_expires_in: number;
  user: User;
}

export interface RequestCodeRequest {
  email: string;
  purpose: 'login';
}

export interface UpdateMeRequest {
  display_name?: string;
  handle?: string;
  color_scheme?: 'light' | 'dark' | 'auto';
  locale?: string;
}

export interface Page<T> {
  items: T[];
  total: number;
  page: number;
  page_size: number;
}

export type UserPage = Page<User>;

export interface CreateUserRequest {
  handle: string;
  email: string;
  role: Role;
  display_name?: string;
  upload_limit_bytes?: number;
  /** 可选：直接设置初始登录密码；留空则只能用邮箱验证码登录 */
  password?: string;
}

export interface UpdateUserRequest {
  /** 禁止该用户自助修改密码 */
  password_change_locked?: boolean;
  display_name?: string;
  role?: Role;
  status?: 'active' | 'suspended';
  upload_limit_bytes?: number;
  /** 修改用户邮箱 */
  email?: string;
}

/** 注册申请（访客提交，管理员审核） */
export interface RegistrationRequest {
  id: string;
  handle: string;
  email: string;
  note: string | null;
  status: 'pending' | 'approved' | 'rejected';
  reject_reason: string | null;
  reviewed_by: string | null;
  reviewed_at: string | null;
  created_at: string;
}

export interface RegistrationPage {
  items: RegistrationRequest[];
  total: number;
  page: number;
  page_size: number;
  pending: number;
}

export interface ListUsersParams {
  page: number;
  page_size: number;
  q?: string;
  role?: Role;
  status?: UserStatus;
}

/** 站点设置为扁平键值对，除已知键外可能有其它键，需原样回传。 */
export interface SiteSettings {
  hls_enabled?: boolean;
  stream_limit_enabled?: boolean;
  stream_audio_burst_seconds?: number;
  stream_video_burst_seconds?: number;
  stream_audio_rate?: number;
  stream_video_rate?: number;
  site_name?: string;
  registration_open?: boolean;
  auto_transcode?: boolean;
  default_upload_limit_bytes?: number;
  gc_retention_hours?: number;
  loudness_target_lufs?: number;
  [key: string]: unknown;
}

export interface AuditLog {
  id: number;
  actor_id: string | null;
  action: string;
  target_type: string | null;
  target_id: string | null;
  detail_json: unknown;
  client_ip: string | null;
  user_agent: string | null;
  created_at: number;
}

export type AuditLogPage = Page<AuditLog>;

export interface ListAuditLogsParams {
  page: number;
  page_size: number;
  action?: string;
  target_type?: string;
}

export interface Stats {
  users: {
    total: number;
    by_role: Partial<Record<Role, number>>;
    pending: number;
  };
  media: {
    entries: number;
    songs: number;
    mvs: number;
  };
  storage: {
    total_bytes: number;
    orphaned_bytes: number;
    by_kind: Partial<Record<StorageKind, number>>;
  };
  jobs: {
    queued: number;
    running: number;
    failed_24h: number;
  };
}

export interface Job {
  id: string;
  job_type: JobType;
  status: JobStatus;
  entry_id: string | null;
  file_id: string | null;
  target_quality: string | null;
  attempts: number;
  max_attempts: number;
  last_error: string | null;
  payload?: string | null;
  progress: number;
  created_at: number;
  started_at: number | null;
  finished_at: number | null;
  /** 以下为列表接口补充的展示信息（目标条目 / 源文件 / 变体） */
  entry_title?: string | null;
  entry_kind?: 'song' | 'mv' | null;
  file_name?: string | null;
  file_codec?: string | null;
  file_bitrate_kbps?: number | null;
  file_size_bytes?: number | null;
  variant?: string | null;
  variant_label?: string | null;
  force?: boolean;
}

export type JobPage = Page<Job>;

export interface ListJobsParams {
  page: number;
  page_size: number;
  status?: JobStatus;
  job_type?: JobType;
}

export interface GcResponse {
  queued: number;
}

/* ---------- 媒资条目（/api/media/entries） ---------- */

/** 音质档位：流畅 / 高品质 / 无损 / Hi-Res。 */
export type { Quality };
export type MediaKind = 'song' | 'mv';
export type MediaVisibility = 'private' | 'shared' | 'global';
export type MediaEntryStatus = 'processing' | 'ready' | 'failed' | 'deleted';
export type MediaRelationRole = 'audio' | 'video' | 'video_web' | 'video_web_720' | 'video_web_low' | 'lyrics' | 'cover_large' | 'cover_medium' | 'cover_small';
export type MediaRelationSource = 'upload' | 'transcoded' | 'extracted' | 'replaced';
/** 元数据识别来源：内嵌标签、文件名、或识别不到。 */
export type MediaDetectSource = 'tag' | 'filename' | 'none';

/** 条目关联文件（仅含条目展示需要的字段）。 */
export interface MediaFileRef {
  id: string;
  sha256: string;
  size_bytes: number;
  mime_type: string;
  kind: StorageKind;
  duration_ms: number | null;
  bitrate_kbps: number | null;
  codec: string | null;
}

export interface MediaRelation {
  id: string;
  role: MediaRelationRole;
  quality: Quality | null;
  is_primary: boolean;
  source: MediaRelationSource;
  file: MediaFileRef;
}

export interface MediaEntrySummary {
  id: string;
  kind: MediaKind;
  title: string;
  artist: string | null;
  album: string | null;
  duration_ms: number | null;
  status: MediaEntryStatus;
  visibility: MediaVisibility;
  owner_id: string;
  play_count: number;
  /** 声音平衡增益（线性振幅，1 = 不调整） */
  gain?: number;
  hls?: Record<string, string>;
  has_web_video?: boolean;
  has_web_video_720?: boolean;
  has_web_video_low?: boolean;
  qualities: Quality[];
  has_mv: boolean;
  cover_url: string | null;
  relations?: MediaRelation[];
  created_at: number;
}

export interface MediaEntry extends MediaEntrySummary {
  description: string | null;
  admin_note: string | null;
  track_no: number | null;
  release_year: number | null;
  genre: string | null;
  relations: MediaRelation[];
  updated_at: number;
}

export type MediaEntryPage = Page<MediaEntrySummary>;

export interface ListMediaEntriesParams {
  page: number;
  page_size: number;
  q?: string;
  kind?: MediaKind;
  visibility?: MediaVisibility;
  /** 排序字段，前缀 - 表示倒序，默认 -created_at。 */
  sort?: string;
}

/** POST /api/media/entries/preview 的请求。 */
export interface PreviewMediaEntryRequest {
  file_id: string;
}

export interface MediaPreviewDetected {
  kind: MediaKind;
  title: string | null;
  artist: string | null;
  album: string | null;
  release_year: number | null;
  track_no: number | null;
  genre: string | null;
  quality: Quality | null;
  duration_ms: number | null;
  bitrate_kbps: number | null;
  codec: string | null;
  has_cover: boolean;
  source: MediaDetectSource;
}

/** POST /api/media/entries/preview 的响应：文件本身 + 识别出的元数据。 */
export interface MediaEntryPreview {
  file: FileRef;
  detected: MediaPreviewDetected;
}

export interface CreateMediaEntryRequest {
  file_id: string;
  kind?: MediaKind;
  title?: string;
  artist?: string;
  album?: string;
  genre?: string;
  description?: string;
  track_no?: number;
  release_year?: number;
  visibility?: MediaVisibility;
  quality?: AudioTier;
  cover_file_id?: string;
  lyrics_file_id?: string;
  extract_audio?: boolean;
}

export interface UpdateMediaEntryRequest {
  /** 仅管理员可改：把条目转移给指定用户 */
  owner_id?: string;
  title?: string;
  artist?: string;
  album?: string;
  track_no?: number;
  release_year?: number;
  genre?: string;
  description?: string;
  visibility?: MediaVisibility;
  admin_note?: string;
}

export interface ProblemFieldError {
  field?: string;
  code?: string;
  message?: string;
}

/** RFC 9457 Problem Details（application/problem+json）。 */
export interface Problem {
  type?: string;
  title: string;
  status?: number;
  detail?: string;
  instance?: string;
  errors?: ProblemFieldError[];
}
