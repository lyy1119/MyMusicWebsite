import type { PlayerSnapshot, PlayerTrack } from './types';
import { loadVolume, loadRepeatMode } from './preferences';

export let snapshot: PlayerSnapshot = {
  current: null,
  mode: 'audio',
  playing: false,
  currentSec: 0,
  ended: false,
  duration: 0,
  error: null,
  queue: [],
  index: -1,
  miniVideoOpen: true,
  quality: null,
  repeatMode: loadRepeatMode(),
  volume: loadVolume(),
};

let onQueueChange: (() => void) | undefined;
export function onQueueUpdate(callback: () => void): void {
  onQueueChange = callback;
}

const listeners = new Set<() => void>();
const trackListeners = new Set<(track: PlayerTrack) => void>();

function emit(): void {
  for (const listener of listeners) listener();
}

export function update(patch: Partial<PlayerSnapshot>): void {
  snapshot = { ...snapshot, ...patch };
  // 队列长度/位置变化时，系统媒体面板的「上一首/下一首」按钮要跟着出现或隐藏
  if ('queue' in patch || 'index' in patch) onQueueChange?.();
  emit();
}

export function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getSnapshot(): PlayerSnapshot {
  return snapshot;
}

/** 订阅“换曲”事件：播放页用它把路由同步到当前曲目。 */
export function subscribeTrackChange(listener: (track: PlayerTrack) => void): () => void {
  trackListeners.add(listener);
  return () => {
    trackListeners.delete(listener);
  };
}

export function emitTrackChange(track: PlayerTrack): void {
  for (const listener of trackListeners) listener(track);
}
