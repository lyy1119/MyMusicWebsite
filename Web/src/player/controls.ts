import { snapshot, update } from './state';
import { activeEl, pending, applyVolume } from './media';
import { VOLUME_STORAGE_KEY, persistRepeatMode } from './preferences';
import { REPEAT_MODES, type RepeatMode } from './types';
import { loadDelivery } from './delivery';

/** 设置输出音量（0..1）：作用于音频与视频，并写入本地缓存。 */
export function setVolume(next: number): void {
  const volume = Math.min(1, Math.max(0, Number.isFinite(next) ? next : 1));
  applyVolume(volume);
  try {
    localStorage.setItem(VOLUME_STORAGE_KEY, String(volume));
  } catch {
    // 忽略
  }
  update({ volume });
}

/**
 * 切换码率/清晰度：保持当前位置重新起播。
 * 已取消「自动」档；传 null/undefined 直接忽略。
 */
export function setQuality(quality: string | null): void {
  const track = snapshot.current;
  if (!track || !quality || (snapshot.mode === 'audio' && quality === 'original')) return;
  if (snapshot.quality === quality) return;

  const media = activeEl();
  const position = media.currentTime;
  const wasPlaying = !media.paused;

  update({ quality, error: null });
  pending.autoPlay = wasPlaying;
  pending.seekSec = position > 0.5 ? position : null;
  loadDelivery(media, track, snapshot.mode, quality, pending);
  if (wasPlaying) {
    void media.play().catch((err: unknown) => {
      if (snapshot.current?.id !== track.id || snapshot.quality !== quality) return;
      console.warn('[player] 切档后 play() 失败', {
        track: track.id,
        mode: snapshot.mode,
        quality,
        error: err,
      });
      update({ playing: false });
    });
  }
}

/** 设置循环方式并持久化。 */
export function setRepeatMode(mode: RepeatMode): void {
  if (snapshot.repeatMode === mode) return;
  persistRepeatMode(mode);
  update({ repeatMode: mode });
}

/** 按 单曲播放 → 列表播放 → 列表循环 → 随机 → 单曲循环 的顺序循环切换。 */
export function cycleRepeatMode(): RepeatMode {
  const current = snapshot.repeatMode;
  const nextMode = REPEAT_MODES[(REPEAT_MODES.indexOf(current) + 1) % REPEAT_MODES.length];
  setRepeatMode(nextMode);
  return nextMode;
}
