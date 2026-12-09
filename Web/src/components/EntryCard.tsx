import { Link } from 'react-router-dom';
import type { MediaEntrySummary, PlayQueueItem } from '../api/types';
import { formatDuration, kindLabel, pickQuality, qualityLabel } from '../utils/format';
import { Cover } from './Cover';
import { Icon } from './Icon';

interface EntryCardProps {
  entry: MediaEntrySummary;
  queue: PlayQueueItem[];
  index: number;
}

/** 资料库卡片：封面 + 标题 + 艺术家，整卡可点进播放页。 */
export function EntryCard({ entry, queue, index }: EntryCardProps) {
  const quality = pickQuality(entry.qualities);

  return (
    <Link
      className="entry-card"
      to={`/play/${entry.id}`}
      state={{ queue, index, source: 'global' }}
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
      <span className="sr-only">{kindLabel(entry.kind)}</span>
    </Link>
  );
}
