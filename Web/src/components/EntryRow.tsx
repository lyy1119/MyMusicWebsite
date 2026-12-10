import { useState } from 'react';
import { Link } from 'react-router-dom';
import type { HistorySource, MediaEntrySummary, PlayQueueItem } from '../api/types';
import { formatDateTime, formatDuration, pickQuality, qualityLabel } from '../utils/format';
import { AddToPlaylistDialog } from './AddToPlaylistDialog';
import { Cover } from './Cover';
import { Icon } from './Icon';

interface EntryRowProps {
  entry: MediaEntrySummary;
  queue: PlayQueueItem[];
  index: number;
  source?: HistorySource;
}

/**
 * 媒体库的「详细信息」布局：一行一个条目，展示封面、标题、艺术家、专辑、
 * 类型、音质/画质、时长、播放次数与创建时间；点行进入详情，右侧可直接播放/加入歌单。
 */
export function EntryRow({ entry, queue, index, source = 'global' }: EntryRowProps) {
  const [adding, setAdding] = useState(false);
  const quality = pickQuality(entry.qualities);
  const badge = entry.kind === 'mv' ? (entry.video_label ?? null) : quality ? qualityLabel(quality) : null;

  return (
    <li className="entry-row">
      <Link
        to={`/entry/${entry.id}`}
        className="entry-row__main"
        aria-label={`查看 ${entry.title} 的详情`}
      >
        <Cover entryId={entry.id} title={entry.title} size="small" className="entry-row__cover" />
        <span className="entry-row__titles">
          <span className="entry-row__title">{entry.title}</span>
          <span className="entry-row__sub">
            {entry.artist || '未知艺术家'}
            {entry.album ? ` · ${entry.album}` : ''}
          </span>
          {/* 窄屏下其它列会隐藏，这里补一行精简信息 */}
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
        </span>

        <span className="entry-row__cell">{badge ?? '—'}</span>
        <span className="entry-row__cell entry-row__cell--num">{formatDuration(entry.duration_ms)}</span>
        <span className="entry-row__cell entry-row__cell--num">{entry.play_count > 0 ? entry.play_count : '—'}</span>
        <span className="entry-row__cell entry-row__cell--date">{formatDateTime(entry.created_at)}</span>
      </Link>

      <div className="entry-row__actions">
        <Link
          to={`/play/${entry.id}`}
          state={{ queue, index, source }}
          className="icon-btn"
          aria-label={`播放 ${entry.title}`}
          title="播放"
        >
          <Icon name="play" size={16} filled />
        </Link>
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
