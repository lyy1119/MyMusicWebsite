import { useEffect, useRef, useSyncExternalStore, type RefObject } from 'react';
import { useLocation } from 'react-router-dom';
import {
  claimVideoSlot,
  getSnapshot,
  releaseVideoSlot,
  subscribe,
  type PlayerSnapshot,
} from './player';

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

/**
 * 认领全局 <video> 的挂载容器。
 * active 为真时把这个 div 交给播放器，全局视频元素会被搬进来显示；
 * active 变假或组件卸载时归还（若已被别的容器认领则不动）。
 */
export function useVideoSlot(active: boolean): RefObject<HTMLDivElement | null> {
  const ref = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const host = ref.current;
    if (!active || !host) return;
    const owner = {};
    claimVideoSlot(owner, host);
    return () => releaseVideoSlot(owner);
  }, [active]);

  return ref;
}
