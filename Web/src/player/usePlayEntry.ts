import { useNavigate } from 'react-router-dom';
import type { HistorySource, MediaEntrySummary, PlayQueueItem } from '../api/types';
import {
  playTrack,
  playerTrackFromQueueItem,
  requestPlayIntent,
  setContext,
  setQueue,
} from '../player';

/**
 * 媒体库里的「播放」行为：
 * - MV 需要大画面，跳转到播放页；
 * - 歌曲直接在全局播放器里播放，不离开当前页面（底部出现迷你播放器）。
 */
export function usePlayEntry(source: HistorySource = 'global') {
  const navigate = useNavigate();
  return (entry: MediaEntrySummary, queue: PlayQueueItem[], index: number) => {
    if (entry.kind === 'mv') {
      requestPlayIntent(entry.id);
      navigate(`/play/${entry.id}`, { state: { queue, index, source } });
      return;
    }
    const item = queue[index] ?? {
      id: entry.id,
      title: entry.title,
      artist: entry.artist,
      kind: entry.kind,
      duration_ms: entry.duration_ms,
    };
    setQueue(queue.length > 0 ? queue : [item], queue.length > 0 ? index : 0);
    setContext({ source });
    playTrack(playerTrackFromQueueItem(item));
  };
}
