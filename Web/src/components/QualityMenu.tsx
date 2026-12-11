import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Icon } from './Icon';

export interface QualityOption {
  value: string | null;
  label: string;
}

interface QualityMenuProps {
  options: QualityOption[];
  value: string | null;
  onSelect: (value: string | null) => void;
  /** 触发按钮的文案前缀，例如「音质」 */
  hint?: string;
  /** 紧凑样式（小播放器里用） */
  compact?: boolean;
  /** 弹出方向：向上（默认，靠近底部时更安全）或向下 */
  direction?: 'up' | 'down';
}

/**
 * 码率/清晰度下拉：触发按钮只显示当前档位，点开后才列表所有可选档位，
 * 省空间；当前正在播放的档位在列表里高亮。
 */
export function QualityMenu({
  options,
  value,
  onSelect,
  hint,
  compact = false,
  direction = 'up',
}: QualityMenuProps) {
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  /** 弹出层的 fixed 坐标（渲染到 body，避免被视频覆盖层/overflow 裁掉） */
  const [pos, setPos] = useState<{ top: number; left: number; minWidth: number } | null>(null);
  const menuRef = useRef<HTMLUListElement | null>(null);

  const measure = useCallback(() => {
    const rect = triggerRef.current?.getBoundingClientRect();
    if (!rect) return;
    setPos({
      left: Math.max(8, Math.min(rect.right - 140, window.innerWidth - 8 - 140)),
      top: direction === 'down' ? rect.bottom + 8 : rect.top - 8,
      minWidth: 140,
    });
  }, [direction]);

  const current = options.find((option) => option.value === value);
  const currentLabel = current?.label ?? hint ?? '音质';

  useLayoutEffect(() => {
    if (open) measure();
  }, [open, measure]);

  useEffect(() => {
    if (!open) return;
    const close = () => setOpen(false);
    window.addEventListener('scroll', close, true);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('scroll', close, true);
      window.removeEventListener('resize', close);
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onDocClick = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!wrapRef.current?.contains(target) && !menuRef.current?.contains(target)) setOpen(false);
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

  if (options.length <= 1) {
    // 只有一个档位时没必要做成菜单
    return options.length === 1 ? (
      <span className={`quality-trigger is-static${compact ? ' is-compact' : ''}`}>
        {options[0].label}
      </span>
    ) : null;
  }

  return (
    <div className="quality-menu" ref={wrapRef}>
      <button
        ref={triggerRef}
        type="button"
        className={`quality-trigger${compact ? ' is-compact' : ''}${open ? ' is-open' : ''}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((prev) => !prev)}
      >
        <span className="quality-trigger__label">{currentLabel}</span>
      </button>

      {open &&
        createPortal(
          <ul
            ref={menuRef}
            className={`quality-menu__list is-portal${direction === 'down' ? ' is-down' : ''}`}
            role="listbox"
            style={{
              top: pos ? (direction === 'down' ? pos.top : undefined) : -9999,
              bottom: pos && direction !== 'down' ? window.innerHeight - pos.top : undefined,
              left: pos?.left ?? -9999,
              minWidth: pos?.minWidth,
            }}
          >
          {options.map((option) => {
            const active = option.value === value;
            return (
              <li key={String(option.value)}>
                <button
                  type="button"
                  role="option"
                  aria-selected={active}
                  className={`quality-menu__item${active ? ' is-active' : ''}`}
                  onClick={() => {
                    onSelect(option.value);
                    setOpen(false);
                  }}
                >
                  <span>{option.label}</span>
                  {active && <Icon name="check" size={14} />}
                </button>
              </li>
            );
          })}
          </ul>,
          document.body,
        )}
    </div>
  );
}
