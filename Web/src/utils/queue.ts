import type { EntryKind, PlayQueueItem } from '../api/types';

/** 能构造成播放队列项的最小结构（资料库摘要与历史条目共用）。 */
export interface QueueSource {
  id: string;
  title: string;
  artist: string | null;
  kind: EntryKind;
  cover_url: string | null;
  duration_ms: number | null;
}

export function toPlayQueue(items: QueueSource[]): PlayQueueItem[] {
  return items.map((item) => ({
    id: item.id,
    title: item.title,
    artist: item.artist,
    kind: item.kind,
    cover_url: item.cover_url,
    duration_ms: item.duration_ms,
  }));
}
