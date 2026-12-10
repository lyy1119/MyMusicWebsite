import { useEffect, useRef, useState } from 'react';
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

  const current = options.find((option) => option.value === value);
  const currentLabel = current?.label ?? hint ?? '音质';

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
        type="button"
        className={`quality-trigger${compact ? ' is-compact' : ''}${open ? ' is-open' : ''}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((prev) => !prev)}
      >
        <span className="quality-trigger__label">{currentLabel}</span>
        <Icon name="down" size={13} />
      </button>

      {open && (
        <ul
          className={`quality-menu__list${direction === 'down' ? ' is-down' : ''}`}
          role="listbox"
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
        </ul>
      )}
    </div>
  );
}
