import type { PlayerTrack } from './types';
import { coverUrl } from '../utils/media';
import { snapshot, onQueueUpdate } from './state';

import { activeEl } from './media';

/* ------------------------------ Media Session ------------------------------ */

function absoluteUrl(path: string): string {
  try {
    return new URL(path, window.location.origin).href;
  } catch {
    return path;
  }
}

/** 设置系统媒体面板的播放状态（部分平台需要显式设置才会同步按钮图标）。 */
export function setMediaPlaybackState(state: MediaSessionPlaybackState): void {
  if (!('mediaSession' in navigator)) return;
  try {
    navigator.mediaSession.playbackState = state;
  } catch {
    // 旧环境可能没有该属性
  }
}

export function updateMediaSession(track: PlayerTrack): void {
  if (!('mediaSession' in navigator)) return;
  try {
    // artwork 给多档，系统面板会按需挑尺寸；不写 type，交给浏览器按实际响应嗅探
    navigator.mediaSession.metadata = new MediaMetadata({
      title: track.title,
      artist: track.artist || '未知艺术家',
      album: track.album || '',
      artwork: [
        { src: absoluteUrl(coverUrl(track.id, 'large')), sizes: '512x512' },
        { src: absoluteUrl(coverUrl(track.id, 'medium')), sizes: '128x128' },
        { src: absoluteUrl(coverUrl(track.id, 'small')), sizes: '64x64' },
      ],
    });
  } catch {
    // 环境不支持 MediaMetadata 时忽略
  }
  setMediaPlaybackState(snapshot.playing ? 'playing' : 'paused');
}

export function syncPositionState(): void {
  if (!('mediaSession' in navigator)) return;
  const media = activeEl();
  const duration = Number.isFinite(media.duration) ? media.duration : 0;
  if (duration <= 0) return;
  try {
    navigator.mediaSession.setPositionState({
      duration,
      playbackRate: Number.isFinite(media.playbackRate) && media.playbackRate > 0 ? media.playbackRate : 1,
      position: Math.min(Math.max(0, media.currentTime), duration),
    });
  } catch {
    // 位置越界等情况下浏览器会抛错，忽略即可
  }
}

function safeAction(action: MediaSessionAction, handler: MediaSessionActionHandler | null): void {
  if (!('mediaSession' in navigator)) return;
  try {
    navigator.mediaSession.setActionHandler(action, handler);
  } catch {
    // 不支持的动作
  }
}

interface Controls {
  resume(): void;
  pause(): void;
  haltPlaybackKeepQueue(): void;
  seek(seconds: number): void;
  next(): void;
  previous(): void;
}

export function initMediaSession(controls: Controls): void {
  const { next, previous, resume, pause, haltPlaybackKeepQueue, seek } = controls;
  onQueueUpdate(syncMediaSessionQueueActions);

  /**
   * 队列只有一首时把「上一首 / 下一首」按钮关掉（传 null 取消注册），
   * 避免系统媒体面板显示无效按钮。
   */
  function syncMediaSessionQueueActions(): void {
    const hasPrevNext = snapshot.queue.length > 1 && snapshot.index >= 0;
    safeAction('nexttrack', hasPrevNext ? () => next() : null);
    safeAction('previoustrack', hasPrevNext ? () => previous() : null);
  }

  safeAction('play', () => resume());
  safeAction('pause', () => pause());
  // 停止：停播并回到开头，但保留队列（与 App 内的 stop() 清空队列区分开）
  safeAction('stop', () => {
    haltPlaybackKeepQueue();
  });
  safeAction('seekbackward', (details) => {
    seek(activeEl().currentTime - (details.seekOffset ?? 10));
  });
  safeAction('seekforward', (details) => {
    seek(activeEl().currentTime + (details.seekOffset ?? 10));
  });
  safeAction('seekto', (details) => {
    if (typeof details.seekTime === 'number') seek(details.seekTime);
  });
  syncMediaSessionQueueActions();
}
