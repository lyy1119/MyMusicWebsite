import { REPEAT_MODES, type RepeatMode } from './types';

const REPEAT_STORAGE_KEY = 'pmusic_repeat_mode';

export function loadRepeatMode(): RepeatMode {
  try {
    const saved = localStorage.getItem(REPEAT_STORAGE_KEY);
    if (saved && (REPEAT_MODES as string[]).includes(saved)) return saved as RepeatMode;
  } catch {
    // 隐私模式下 localStorage 不可用，用默认值
  }
  return 'all';
}

export function persistRepeatMode(mode: RepeatMode): void {
  try {
    localStorage.setItem(REPEAT_STORAGE_KEY, mode);
  } catch {
    // 忽略
  }
}
/** 音量本地缓存 key；服务端偏好为准，这里只是让首屏立刻生效 */
export const VOLUME_STORAGE_KEY = 'pmusic_volume';

export function loadVolume(): number {
  try {
    const raw = localStorage.getItem(VOLUME_STORAGE_KEY);
    const value = raw === null ? Number.NaN : Number(raw);
    if (Number.isFinite(value) && value >= 0 && value <= 1) return value;
  } catch {
    // 隐私模式忽略
  }
  return 1;
}
