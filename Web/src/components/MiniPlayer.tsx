import type { CSSProperties } from 'react';
import { Link } from 'react-router-dom';
import {
  REPEAT_LABELS,
  closeMiniVideo,
  cycleRepeatMode,
  pause,
  qualityOptions,
  resume,
  setQuality,
  useMiniPlayerVisible,
  usePlayer,
  useVideoSlot,
} from '../player';
import { formatSeconds } from '../utils/format';
import { Cover } from './Cover';
import { Icon } from './Icon';

/**
 * 全局播放器迷你条：非播放页且有当前曲目时贴在底部 Tab 栏上方。
 * - 音频模式：封面 + 标题 + 播放/暂停（保持原样）；
 * - MV 模式：内嵌一个可播放的小视频（全局 <video> 会被搬进这个槽位），
 *   点小窗回播放页，右上角可关掉小窗继续保留控制条。
 * 固定在视口底部（导航已移到顶栏），层级低于顶栏浮层。
 */
const REPEAT_ICONS = {
  single: 'single-play',
  all: 'repeat',
  shuffle: 'shuffle',
  one: 'repeat-one',
} as const;

export function MiniPlayer() {
  const visible = useMiniPlayerVisible();
  const {
    current,
    mode,
    playing,
    currentSec,
    duration,
    queue,
    index,
    miniVideoOpen,
    quality,
    repeatMode,
  } = usePlayer();
  const videoMode = mode === 'video';
  const showVideo = visible && videoMode && miniVideoOpen;
  const videoSlotRef = useVideoSlot(showVideo);

  if (!visible || !current) return null;

  const total = duration > 0 ? duration : (current.durationMs ?? 0) / 1000;
  const percent = total > 0 ? Math.min(100, Math.max(0, (currentSec / total) * 100)) : 0;
  const barStyle = { '--progress': `${percent}%` } as CSSProperties;
  const playState = playing ? 'pause' : 'play';

  // 小播放器里的码率/清晰度切换：点击循环切到下一档
  const videoQualityOptions = qualityOptions(current, mode);
  const currentQualityIndex = videoQualityOptions.findIndex((option) => option.value === quality);
  const currentQualityLabel =
    currentQualityIndex >= 0 ? videoQualityOptions[currentQualityIndex].label : '高清';
  const cycleQuality = () => {
    if (videoQualityOptions.length === 0) return;
    const nextIndex = (currentQualityIndex + 1) % videoQualityOptions.length;
    setQuality(videoQualityOptions[nextIndex].value);
  };

  if (showVideo) {
    return (
      <div className="mini-player mini-player--video" role="region" aria-label="正在播放 MV">
        <span className="mini-player__progress" style={barStyle} aria-hidden="true" />
        <Link
          to={`/play/${current.id}`}
          state={{ queue, index }}
          className="mini-player__video-link"
          aria-label={`回到播放页：${current.title}`}
        >
          <div className="mini-player__video-slot" ref={videoSlotRef} />
        </Link>
        <div className="mini-player__video-text">
          <Link to={`/play/${current.id}`} state={{ queue, index }} className="mini-player__title-link">
            <span className="mini-player__title">{current.title}</span>
          </Link>
          <span className="mini-player__sub">
            {current.artist || '未知艺术家'} · {formatSeconds(currentSec)}
          </span>
        </div>
        <button
          type="button"
          className="mini-player__repeat"
          aria-label={`循环方式：${REPEAT_LABELS[repeatMode]}，点击切换`}
          title={REPEAT_LABELS[repeatMode]}
          onClick={() => cycleRepeatMode()}
        >
          <Icon name={REPEAT_ICONS[repeatMode]} size={16} />
        </button>
        {videoQualityOptions.length > 1 && (
          <button
            type="button"
            className="mini-player__quality"
            aria-label="切换清晰度"
            onClick={cycleQuality}
          >
            {currentQualityLabel}
          </button>
        )}
        <button
          type="button"
          className="mini-player__btn"
          aria-label={playing ? '暂停' : '继续播放'}
          aria-pressed={playing}
          onClick={() => (playing ? pause() : resume())}
        >
          <Icon name={playState} size={18} filled />
        </button>
        <button
          type="button"
          className="mini-player__close"
          aria-label="关闭视频小窗"
          onClick={() => closeMiniVideo()}
        >
          <Icon name="close" size={15} />
        </button>
      </div>
    );
  }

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
        className="mini-player__repeat"
        aria-label={`循环方式：${REPEAT_LABELS[repeatMode]}，点击切换`}
        title={REPEAT_LABELS[repeatMode]}
        onClick={() => cycleRepeatMode()}
      >
        <Icon name={REPEAT_ICONS[repeatMode]} size={16} />
      </button>
      {videoQualityOptions.length > 1 && (
        <button
          type="button"
          className="mini-player__quality"
          aria-label="切换码率"
          onClick={cycleQuality}
        >
          {currentQualityLabel}
        </button>
      )}
      <button
        type="button"
        className="mini-player__btn"
        aria-label={playing ? '暂停' : '继续播放'}
        aria-pressed={playing}
        onClick={() => (playing ? pause() : resume())}
      >
        <Icon name={playState} size={18} filled />
      </button>
    </div>
  );
}
