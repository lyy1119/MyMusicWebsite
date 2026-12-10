import { useEffect, useState } from 'react';
import type { CoverSize } from '../api/types';
import { coverUrl } from '../utils/media';
import { Icon } from './Icon';

interface CoverProps {
  entryId: string;
  title: string;
  size?: CoverSize;
  className?: string;
  /** 是否立即加载（播放页大封面需要，列表用 lazy） */
  eager?: boolean;
}

/** 封面 hash -> 占位色，保证同一首歌占位色稳定。 */
function toneOf(text: string): number {
  let hash = 0;
  for (let i = 0; i < text.length; i++) hash = (hash * 31 + text.charCodeAt(i)) >>> 0;
  return hash % 6;
}

/** 封面图 + 失败/缺失时的占位色块（同一首歌颜色稳定）。 */
export function Cover({ entryId, title, size = 'large', className, eager }: CoverProps) {
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFailed(false);
  }, [entryId]);

  const classes = ['cover', className].filter(Boolean).join(' ');

  if (failed) {
    return (
      <div className={`${classes} cover--placeholder`} data-tone={toneOf(title)} aria-hidden="true">
        <Icon name="library" size={size === 'large' ? 28 : 18} />
      </div>
    );
  }

  return (
    <img
      className={classes}
      src={coverUrl(entryId, size)}
      alt={`${title} 封面`}
      loading={eager ? 'eager' : 'lazy'}
      decoding="async"
      onError={() => setFailed(true)}
    />
  );
}
