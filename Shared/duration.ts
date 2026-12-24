/** 按毫秒向下取整至秒，输出 m:ss 或 h:mm:ss。 */
export function formatDuration(ms: number | null | undefined, placeholder = '--:--'): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return placeholder;
  const totalSeconds = Math.floor(ms / 1000);
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  if (hours > 0) {
    return `${hours}:${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`;
  }
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}
