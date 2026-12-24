import { toQueueItem } from './queue';
import { useNavigate } from 'react-router-dom';
import type { HistorySource, MediaEntrySummary, PlayQueueItem } from '../api/types';
import { playTrack, setQueue } from './player';
import { requestPlayIntent } from './intent';
import { setContext } from './history';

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
    const found = queue[index]?.id === entry.id ? index : queue.findIndex(item => item.id === entry.id);
    setQueue(found >= 0 ? queue : [toQueueItem(entry)], Math.max(0, found));
    setContext({ source });
    playTrack(entry);
  };
}
