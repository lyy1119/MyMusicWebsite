import { useState } from 'react';
import { Link } from 'react-router-dom';
import type { HistorySource, MediaEntrySummary, PlayQueueItem } from '../api/types';
import { formatDuration, pickQuality, qualityLabel } from '../utils/format';
import { AddToPlaylistDialog } from './AddToPlaylistDialog';
import { Icon } from './Icon';
import { ShareButton } from './ShareButton';
import { usePlayEntry } from '../player/usePlayEntry';

interface EntryRowProps {
  entry: MediaEntrySummary;
  queue: PlayQueueItem[];
  index: number;
  source?: HistorySource;
}

/**
 * 媒体库的「详细信息」布局：一行一个条目。
 * 列：标题（含艺术家/专辑）· 类型 · 音质或画质 · 时长 · 播放次数 · 操作。
 * 点整行进入详情，右侧可直接播放/加入歌单。
 */
export function EntryRow({ entry, queue, index, source = 'global' }: EntryRowProps) {
  const [adding, setAdding] = useState(false);
  const playEntry = usePlayEntry(source);
  const quality = pickQuality(entry.qualities);
  const badge =
    entry.kind === 'mv' ? (entry.video_label ?? null) : quality ? qualityLabel(quality) : null;

  return (
    <li className="entry-row">
      <Link
        to={`/entry/${entry.id}`}
        className="entry-row__main"
        aria-label={`查看 ${entry.title} 的详情`}
      >
        <span className="entry-row__titles">
          <span className="entry-row__title">{entry.title}</span>
          <span className="entry-row__sub">
            {entry.artist || '未知艺术家'}
            {entry.album ? ` · ${entry.album}` : ''}
          </span>
          {/* 窄屏下其它列隐藏，这里补一行精简信息 */}
          <span className="entry-row__meta">
            {entry.kind === 'mv' ? 'MV' : '歌曲'}
            {badge ? ` · ${badge}` : ''}
            {entry.duration_ms ? ` · ${formatDuration(entry.duration_ms)}` : ''}
          </span>
        </span>

        <span className="entry-row__cell entry-row__cell--kind">
          <span className={`tag${entry.kind === 'mv' ? ' tag--accent' : ''}`}>
            {entry.kind === 'mv' ? 'MV' : '歌曲'}
          </span>
          {entry.visibility === 'shared' && <span className="tag">仅用户</span>}
        </span>

        <span className="entry-row__cell">{badge ?? '—'}</span>
        <span className="entry-row__cell entry-row__cell--num">
          {formatDuration(entry.duration_ms)}
        </span>
        <span className="entry-row__cell entry-row__cell--num">
          {entry.play_count > 0 ? entry.play_count : '—'}
        </span>
      </Link>

      <div className="entry-row__actions">
        <button
          type="button"
          className="icon-btn"
          aria-label={`播放 ${entry.title}`}
          title="播放"
          onClick={() => playEntry(entry, queue, index)}
        >
          <Icon name="play" size={16} filled />
        </button>
        <ShareButton entryId={entry.id} visibility={entry.visibility} compact />
        <button
          type="button"
          className="icon-btn"
          aria-label={`把《${entry.title}》加入歌单`}
          title="加入歌单"
          onClick={() => setAdding(true)}
        >
          <Icon name="plus" size={16} />
        </button>
      </div>

      {adding && <AddToPlaylistDialog entry={entry} onClose={() => setAdding(false)} />}
    </li>
  );
}
