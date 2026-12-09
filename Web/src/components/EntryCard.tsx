import { useState } from 'react';
import { Link } from 'react-router-dom';
import type { HistorySource, MediaEntrySummary, PlayQueueItem } from '../api/types';
import { formatDuration, pickQuality, qualityLabel } from '../utils/format';
import { AddToPlaylistDialog } from './AddToPlaylistDialog';
import { Cover } from './Cover';
import { Icon } from './Icon';

interface EntryCardProps {
  entry: MediaEntrySummary;
  queue: PlayQueueItem[];
  index: number;
  source?: HistorySource;
}

/** 资料库卡片：封面 + 标题 + 艺术家，整卡可点进播放页，右侧可加入歌单。 */
export function EntryCard({ entry, queue, index, source = 'global' }: EntryCardProps) {
  const quality = pickQuality(entry.qualities);
  const [adding, setAdding] = useState(false);

  return (
    <div className="entry-card">
      <Link
        className="entry-card__main"
        to={`/play/${entry.id}`}
        state={{ queue, index, source }}
        aria-label={`播放 ${entry.title}`}
      >
        <Cover entryId={entry.id} title={entry.title} className="entry-card__cover" />
        <div className="entry-card__body">
          <p className="entry-card__title">{entry.title}</p>
          <p className="entry-card__sub">{entry.artist || '未知艺术家'}</p>
          <p className="entry-card__meta">
            {entry.kind === 'mv' && <span className="tag tag--accent">MV</span>}
            {quality && <span className="tag">{qualityLabel(quality)}</span>}
            <span className="muted">{formatDuration(entry.duration_ms)}</span>
            {entry.play_count > 0 && <span className="muted">· {entry.play_count} 次</span>}
          </p>
        </div>
        <span className="entry-card__play" aria-hidden="true">
          <Icon name="play" size={18} filled />
        </span>
      </Link>

      <div className="entry-card__actions">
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
