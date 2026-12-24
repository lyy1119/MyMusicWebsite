import { formatDuration as displayDuration } from '../../../Shared/duration';

/** Unix 秒 → 本地时区 YYYY-MM-DD HH:mm。 */
export function formatDateTime(value: number | null | undefined): string {
  if (value === null || value === undefined || value <= 0) return '—';

  const date = new Date(value * 1000);
  if (Number.isNaN(date.getTime())) return '—';

  const pad = (input: number) => String(input).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours(),
  )}:${pad(date.getMinutes())}`;
}

/** 字节数 → B/KB/MB/GB/TB 可读文本；负数视为无限制。 */
export function formatBytes(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—';
  if (value < 0) return '无限制';
  if (value === 0) return '0 B';

  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let size = value;
  let index = 0;

  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }

  const digits = index === 0 ? 0 : size >= 100 ? 1 : 2;
  return `${size.toFixed(digits)} ${units[index]}`;
}

/** 上传配额：-1 显示“无限制”。 */
export function formatQuota(value: number | null | undefined): string {
  if (value === null || value === undefined) return '—';
  return value < 0 ? '无限制' : formatBytes(value);
}

export function formatDuration(ms: number | null | undefined): string {
  return displayDuration(ms, '—');
}
