import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react';
import { useLocation } from 'react-router-dom';
import { claimVideoSlot, releaseVideoSlot } from './video';
import { getSnapshot, subscribe } from './state';
import type { PlayerSnapshot } from './types';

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
 * 认领全局 <video> 的挂载容器（播放页大画面 / MiniPlayer 小窗）。
 *
 * 这里用「回调 ref」而不是「useEffect + ref.current」：后者在容器尚未挂载时就会执行，
 * 一旦那一刻 ref 还是 null 就再也不会重试（例如播放页还在 loading 分支、舞台还没渲染），
 * 表现为视频元素既没被认领也没定位，舞台只剩黑底。
 * 回调 ref 在节点真正挂载/卸载时各触发一次，天然覆盖 loading、条件渲染、重新挂载等情况。
 */
export function useVideoSlot(active: boolean): (node: HTMLDivElement | null) => void {
  const nodeRef = useRef<HTMLDivElement | null>(null);
  const ownerRef = useRef<object | null>(null);
  const activeRef = useRef(active);
  activeRef.current = active;

  const claim = useCallback((node: HTMLDivElement) => {
    if (!ownerRef.current) ownerRef.current = {};
    claimVideoSlot(ownerRef.current, node);
  }, []);

  const release = useCallback(() => {
    if (ownerRef.current) {
      releaseVideoSlot(ownerRef.current);
      ownerRef.current = null;
    }
  }, []);

  const refCallback = useCallback(
    (node: HTMLDivElement | null) => {
      nodeRef.current = node;
      if (!node) {
        release();
        return;
      }
      if (activeRef.current) claim(node);
    },
    [claim, release],
  );

  // active 变化（例如同一页面从 MV 切到音频）时也要同步认领/归还
  useEffect(() => {
    const node = nodeRef.current;
    if (active && node) claim(node);
    else if (!active) release();
  }, [active, claim, release]);

  // 卸载时兜底释放
  useEffect(() => release, [release]);

  return refCallback;
}
