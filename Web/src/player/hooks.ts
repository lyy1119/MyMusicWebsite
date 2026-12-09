import { useSyncExternalStore } from 'react';
import { useLocation } from 'react-router-dom';
import { getSnapshot, subscribe, type PlayerSnapshot } from './player';

/** 订阅全局播放器状态（播放页 / MiniPlayer 共用）。 */
export function usePlayer(): PlayerSnapshot {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/** MiniPlayer 出现条件：有当前曲目且不在播放页（播放页有完整播放器）。 */
export function useMiniPlayerVisible(): boolean {
  const { current } = usePlayer();
  const { pathname } = useLocation();
  return current != null && !pathname.startsWith('/play/');
}
