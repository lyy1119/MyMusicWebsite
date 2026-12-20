import { useState } from 'react';
import { Link } from 'react-router-dom';
import type { HistorySource, MediaEntrySummary, PlayQueueItem } from '../api/types';
import { formatDuration, pickQuality, qualityLabel } from '../utils/format';
import { AddToPlaylistDialog } from './AddToPlaylistDialog';
import { Cover } from './Cover';
import { Icon } from './Icon';
import { ShareButton } from './ShareButton';
import { usePlayEntry } from '../player/usePlayEntry';

interface EntryCardProps {
  entry: MediaEntrySummary;
  queue: PlayQueueItem[];
  index: number;
  source?: HistorySource;
}

/**
 * 媒体库卡片：封面 + 标题 + 艺术家。
 * 整卡点进详情页（/entry/:id）；右侧的「▶」是明确的播放按钮（直接进播放页，带上当前列表）。
 */
export function EntryCard({ entry, queue, index, source = 'global' }: EntryCardProps) {
  const quality = pickQuality(entry.qualities);
  const [adding, setAdding] = useState(false);
  const playEntry = usePlayEntry(source);

  return (
    <div className="entry-card">
      <Link
        className="entry-card__main"
        to={`/entry/${entry.id}`}
        aria-label={`查看 ${entry.title} 详情`}
      >
        <Cover entryId={entry.id} title={entry.title} className="entry-card__cover" size="medium" />
        <div className="entry-card__body">
          <p className="entry-card__title">{entry.title}</p>
          <p className="entry-card__sub">{entry.artist || '未知艺术家'}</p>
          <p className="entry-card__meta">
            {entry.kind === 'mv' && <span className="tag tag--accent">MV</span>}
            {entry.visibility === 'shared' && <span className="tag">仅用户</span>}
            {entry.kind === 'mv' && entry.video_label && (
              <span className="tag">{entry.video_label}</span>
            )}
            {quality && <span className="tag">{qualityLabel(quality)}</span>}
            <span className="muted">{formatDuration(entry.duration_ms)}</span>
            {entry.play_count > 0 && <span className="muted">· {entry.play_count} 次</span>}
          </p>
        </div>
      </Link>

      <div className="entry-card__actions">
        <button
          type="button"
          className="icon-btn entry-card__play-btn"
          aria-label={`播放 ${entry.title}`}
          title="播放"
          onClick={(event) => {
            event.preventDefault();
            event.stopPropagation();
            playEntry(entry, queue, index);
          }}
        >
          <Icon name="play" size={16} filled />
        </button>
        <ShareButton entryId={entry.id} visibility={entry.visibility} compact />
        <button
          type="button"
          className="icon-btn"
          aria-label={`把《${entry.title}》加入歌单`}
          onClick={() => setAdding(true)}
        >
          <Icon name="plus" size={17} />
        </button>
      </div>

      {adding && <AddToPlaylistDialog entry={entry} onClose={() => setAdding(false)} />}
    </div>
  );
}
