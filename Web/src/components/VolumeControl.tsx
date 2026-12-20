import { useCallback, useEffect, useRef, useState } from 'react';
import { setVolume, usePlayer } from '../player';
import { Icon } from './Icon';

/**
 * 顶栏音量按钮：点开后是一个竖直滑条。
 *
 * - 点击按钮弹出/收起，点外部或按 Esc 关闭
 * - 竖直滑条：移动端高度取 80vh，方便精细拖动
 * - 音量**只保存在本地**（localStorage，键 pmusic_volume），不写服务端偏好
 */
export function VolumeControl() {
  const player = usePlayer();
  const volume = player.volume;
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement | null>(null);

  const commit = useCallback((next: number) => {
    setVolume(next);
  }, []);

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
