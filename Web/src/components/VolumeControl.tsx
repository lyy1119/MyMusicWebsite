import { useCallback, useEffect, useRef, useState } from 'react';
import { usePlayer, setVolume } from '../player';
import { Icon } from './Icon';

interface VolumeControlProps {
  /** 服务端保存的音量偏好（0-100），登录后用于覆盖本地缓存 */
  preference?: number;
  /** 拖动结束时回调（用于把音量写入用户偏好，避免拖动过程中频繁请求） */
  onCommit?: (volume: number) => void;
}

/**
 * 顶栏音量按钮：点开后是一个竖直滑条。
 *
 * - 点击按钮弹出/收起，点外部或按 Esc 关闭
 * - 竖直滑条：移动端高度取 80vh，方便精细拖动
 * - 音量本身是播放器的输出音量，同时作为用户偏好持久化
 */
export function VolumeControl({ preference, onCommit }: VolumeControlProps) {
  const player = usePlayer();
  const volume = player.volume;
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement | null>(null);

  // 服务端偏好优先（登录后同步过来时覆盖本地值）
  useEffect(() => {
    if (typeof preference !== 'number') return;
    const target = Math.min(1, Math.max(0, preference / 100));
    if (Math.abs(target - volume) > 0.005) setVolume(target);
    // 只在偏好变化时应用，避免与用户拖动互相打架
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [preference]);

  const commit = useCallback(
    (next: number) => {
      setVolume(next);
      onCommit?.(next);
    },
    [onCommit],
  );

  useEffect(() => {
    if (!open) return;
    const onDocClick = (event: MouseEvent) => {
      if (!wrapRef.current?.contains(event.target as Node)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const percent = Math.round(volume * 100);
  const muted = percent === 0;

  return (
    <div className="volume" ref={wrapRef}>
      <button
        type="button"
        className={`icon-btn volume__trigger${open ? ' is-open' : ''}`}
        aria-label={muted ? '已静音，调整音量' : `音量 ${percent}%`}
        aria-haspopup="dialog"
        aria-expanded={open}
        title={`音量 ${percent}%`}
        onClick={() => setOpen((prev) => !prev)}
      >
        <Icon name={muted ? 'volume-mute' : 'volume'} size={18} />
      </button>

      {open && (
        <div className="volume__panel" role="dialog" aria-label="音量">
          <span className="volume__value">{percent}</span>
          <input
            className="volume__slider"
            type="range"
            min={0}
            max={100}
            step={1}
            value={percent}
            aria-label="音量"
            onChange={(event) => setVolume(Number(event.target.value) / 100)}
            onPointerUp={(event) => commit(Number((event.target as HTMLInputElement).value) / 100)}
            onKeyUp={(event) => commit(Number((event.target as HTMLInputElement).value) / 100)}
            onBlur={() => commit(volume)}
          />
          <button
            type="button"
            className="link-btn volume__mute"
            onClick={() => commit(muted ? 0.6 : 0)}
          >
            {muted ? '取消静音' : '静音'}
          </button>
        </div>
      )}
    </div>
  );
}
