import type { PlayerTrack, PlayMode } from './types';
import type { PlayQueueItem } from '../api/types';
import { activeEl, pending } from './media';
import { snapshot } from './state';

/* ------------------------------ 播放会话（刷新续播） ------------------------------ */

/**
 * 播放会话存在 sessionStorage（仅本标签页，刷新保留、关标签页清除）：
 * 记录「是否正在播放 + 当前曲目 + 进度 + 队列 + 模式/码率」。
 * 刷新后据此恢复：只有保存时正在播放，恢复后才自动继续播；暂停中的会话恢复为暂停。
 */
const SESSION_STORAGE_KEY = 'pmusic_playback_session_v1';

interface SavedPlaybackSession {
  current: PlayerTrack | null;
  mode: PlayMode;
  quality: string | null;
  playing: boolean;
  position: number;
  queue: PlayQueueItem[];
  index: number;
}

export function readSavedSession(): SavedPlaybackSession | null {
  try {
    const raw = sessionStorage.getItem(SESSION_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<SavedPlaybackSession>;
    if (!parsed || typeof parsed !== 'object') return null;
    if (!parsed.current || typeof parsed.current.id !== 'string') return null;
    return {
      current: parsed.current as PlayerTrack,
      mode: parsed.mode === 'video' ? 'video' : 'audio',
      quality: typeof parsed.quality === 'string' ? parsed.quality : null,
      playing: parsed.playing === true,
      position: typeof parsed.position === 'number' && Number.isFinite(parsed.position) ? parsed.position : 0,
      queue: Array.isArray(parsed.queue) ? (parsed.queue as PlayQueueItem[]) : [],
      index: typeof parsed.index === 'number' ? parsed.index : -1,
    };
  } catch {
    return null;
  }
}

/** 把当前播放状态写进 sessionStorage（供刷新后恢复）。 */
export function persistPlaybackSession(): void {
  try {
    const media = activeEl();
    const position = snapshot.current ? pending.seekSec ?? (Number.isFinite(media.currentTime) ? media.currentTime : 0) : 0;
    const payload: SavedPlaybackSession = {
      current: snapshot.current,
      mode: snapshot.mode,
      quality: snapshot.quality,
      playing: snapshot.playing,
      position,
      queue: snapshot.queue,
      index: snapshot.index,
    };
    sessionStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    // 隐私模式 / 配额不足：忽略，刷新后就不会自动续播
  }
}
