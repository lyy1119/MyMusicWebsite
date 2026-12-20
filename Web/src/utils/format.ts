import type { EntryKind, HistorySource, Quality, Role } from '../api/types';

/** 毫秒/秒统一按毫秒入参，输出 m:ss 或 h:mm:ss。 */
export function formatDuration(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return '--:--';
  const totalSeconds = Math.floor(ms / 1000);
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  if (hours > 0) {
    return `${hours}:${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`;
  }
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

/** 播放器时间轴用（秒 -> m:ss）。 */
export function formatSeconds(seconds: number): string {
  return formatDuration(Math.max(0, seconds) * 1000);
}

export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes < 0) return '--';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(value >= 10 ? 1 : 2)} ${units[unit]}`;
}

/** 兼容 RFC3339 字符串与 Unix 秒/毫秒整数，返回毫秒时间戳（无效返回 null）。 */
export function toMillis(value: string | number | null | undefined): number | null {
  if (value == null || value === '') return null;
  if (typeof value === 'number') {
    if (!Number.isFinite(value)) return null;
    // 1e11 毫秒 ≈ 1973 年；小于它视为秒
    return value < 1e11 ? value * 1000 : value;
  }
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? null : parsed;
}

export function formatDateTime(value: string | number | null | undefined): string {
  const ms = toMillis(value);
  if (ms == null) return '--';
  const date = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(
    date.getMinutes(),
  )}`;
}

export function formatRelative(value: string | number | null | undefined): string {
  const ms = toMillis(value);
  if (ms == null) return '--';
  const diff = Date.now() - ms;
  if (diff < 60 * 1000) return '刚刚';
  if (diff < 60 * 60 * 1000) return `${Math.floor(diff / 60000)} 分钟前`;
  if (diff < 24 * 60 * 60 * 1000) return `${Math.floor(diff / 3600000)} 小时前`;
  if (diff < 7 * 24 * 60 * 60 * 1000) return `${Math.floor(diff / 86400000)} 天前`;
  const date = new Date(ms);
  return `${date.getMonth() + 1} 月 ${date.getDate()} 日`;
}

export const QUALITY_LABELS: Record<Quality, string> = {
  fluent: '流畅',
  standard: '标准',
  hq: '高品质',
  lossless: '无损',
  hires: 'Hi-Res',
  lossless_ogg: '无损 Ogg',
  original: '原声',
};

export const QUALITY_ORDER: Quality[] = [
  'hires',
  'lossless',
  'lossless_ogg',
  'hq',
  'standard',
  'fluent',
  'original',
];

export function qualityLabel(quality: string | null | undefined): string {
  if (!quality) return '';
  return QUALITY_LABELS[quality as Quality] ?? quality;
}

/** 从可用音质里挑一个最高档；后端按档位返回流。 */
export function pickQuality(qualities: Quality[] | undefined): Quality | undefined {
  if (!qualities || qualities.length === 0) return undefined;
  return QUALITY_ORDER.find((quality) => qualities.includes(quality));
}

export const ROLE_LABELS: Record<Role, string> = {
  admin: '管理员',
  user: '使用者',
  audience: '听众',
};

export function roleLabel(role: string | undefined): string {
  if (!role) return '';
  return ROLE_LABELS[role as Role] ?? role;
}

export const SOURCE_LABELS: Record<HistorySource, string> = {
  playlist: '歌单',
  share: '分享',
  global: '全站',
  direct: '直接播放',
};

export function sourceLabel(source: string | null | undefined): string {
  if (!source) return '';
  return SOURCE_LABELS[source as HistorySource] ?? source;
}

export function kindLabel(kind: EntryKind | undefined): string {
  return kind === 'mv' ? 'MV' : '歌曲';
}

export function formatPercent(value: number): string {
  return `${Math.round(Math.max(0, Math.min(1, value)) * 100)}%`;
}
