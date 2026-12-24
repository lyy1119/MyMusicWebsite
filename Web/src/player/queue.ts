/**
 * 播放队列的纯逻辑（不碰 DOM / 音频元素），可独立测试。
 *
 * 队列是「临时歌单」：只存在于播放器内存里，不入库。
 */
import type { HistoryEntryRef, MediaEntrySummary, PlayQueueItem } from '../api/types';
import { playerTrackFromEntry } from './metadata';

export type QueueTrackInput = MediaEntrySummary | HistoryEntryRef | PlayQueueItem;

/** 只缓存播放器需要的数据，避免把详情中的文件关联等写入路由与会话。 */
export function toQueueItem(item: QueueTrackInput): PlayQueueItem {
  if (!('qualities' in item)) return item;
  const { id, title, artist, kind, cover_url, duration_ms } = item;
  return {
    id, title, artist, kind, cover_url, duration_ms,
    track: playerTrackFromEntry(item),
  };
}

/** 追加到队尾；已在队列中返回 null（调用方负责提示「已经在队列里」）。 */
export function appendQueueItem(
  queue: PlayQueueItem[],
  track: QueueTrackInput,
): PlayQueueItem[] | null {
  if (queue.some((item) => item.id === track.id)) return null;
  return [...queue, toQueueItem(track)];
}

/**
 * 移除一条之后的处理方案：
 * - none   下标非法，什么都不做
 * - empty  队列被清空 → 整体停止
 * - halt   删掉的是正在播放的最后一首 → 停播但保留剩余队列
 * - play   删掉的是正在播放的一首 → 同一下标上就是下一条，接着播
 * - shift  删的是非当前项 → 只调整队列与下标，播放不中断
 */
export type QueueRemovalPlan =
  | { kind: 'none' }
  | { kind: 'empty' }
  | { kind: 'halt'; queue: PlayQueueItem[]; index: number }
  | { kind: 'play'; queue: PlayQueueItem[]; index: number }
  | { kind: 'shift'; queue: PlayQueueItem[]; index: number };

export function planQueueRemoval(
  queue: PlayQueueItem[],
  currentIndex: number,
  removeIndex: number,
): QueueRemovalPlan {
  if (!Number.isInteger(removeIndex) || removeIndex < 0 || removeIndex >= queue.length) {
    return { kind: 'none' };
  }
  const nextQueue = queue.filter((_, itemIndex) => itemIndex !== removeIndex);

  if (removeIndex !== currentIndex) {
    return {
      kind: 'shift',
      queue: nextQueue,
      // 移除的位置在当前之前，当前下标整体前移一位
      index: removeIndex > currentIndex ? currentIndex : currentIndex - 1,
    };
  }

  if (nextQueue.length === 0) return { kind: 'empty' };
  // 删掉之后同一个下标上就是「下一条」；没有下一条（删的是最后一首）就停播
  if (removeIndex < nextQueue.length) {
    return { kind: 'play', queue: nextQueue, index: removeIndex };
  }
  return { kind: 'halt', queue: nextQueue, index: -1 };
}

/** 随机挑一个与当前不同的下标；队列只有一首时返回 0。 */
export function pickShuffleIndex(currentIndex: number, length: number): number {
  if (length <= 1) return 0;
  let candidate = currentIndex;
  while (candidate === currentIndex) {
    candidate = Math.floor(Math.random() * length);
  }
  return candidate;
}

export function toPlayQueue(items: QueueTrackInput[]) {
  return items.map(toQueueItem);
}
