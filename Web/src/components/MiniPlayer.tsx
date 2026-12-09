import type { CSSProperties } from 'react';
import { Link } from 'react-router-dom';
import { pause, resume, useMiniPlayerVisible, usePlayer } from '../player';
import { formatSeconds } from '../utils/format';
import { Cover } from './Cover';
import { Icon } from './Icon';

/**
 * 全局播放器迷你条：非播放页且有当前曲目时贴在底部 Tab 栏上方。
 * 叠在导航之上但不遮挡它（层级低于 .tabbar）。
 */
export function MiniPlayer() {
  const visible = useMiniPlayerVisible();
  const { current, playing, currentSec, duration, queue, index } = usePlayer();
  if (!visible || !current) return null;

  const total = duration > 0 ? duration : (current.durationMs ?? 0) / 1000;
  const percent = total > 0 ? Math.min(100, Math.max(0, (currentSec / total) * 100)) : 0;
  const barStyle = { '--progress': `${percent}%` } as CSSProperties;

  return (
    <div className="mini-player" role="region" aria-label="正在播放">
      <span className="mini-player__progress" style={barStyle} aria-hidden="true" />
      <Link
        to={`/play/${current.id}`}
        state={{ queue, index }}
        className="mini-player__link"
        aria-label={`打开播放页：${current.title}`}
      >
        <Cover
          entryId={current.id}
          title={current.title}
          size="small"
          className="mini-player__cover"
        />
        <span className="mini-player__text">
          <span className="mini-player__title">{current.title}</span>
          <span className="mini-player__sub">
            {current.artist || '未知艺术家'} · {formatSeconds(currentSec)}
          </span>
        </span>
      </Link>
      <button
        type="button"
        className="mini-player__btn"
        aria-label={playing ? '暂停' : '继续播放'}
        aria-pressed={playing}
        onClick={() => (playing ? pause() : resume())}
      >
        <Icon name={playing ? 'pause' : 'play'} size={18} filled />
      </button>
    </div>
  );
}
