import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Icon } from './Icon';

export interface SearchSelectOption {
  value: string;
  label: string;
  hint?: string;
}

interface SearchSelectProps {
  value: string;
  options: SearchSelectOption[];
  placeholder?: string;
  /** value 为空时输入框展示的文案，例如「不挂歌词」 */
  emptyLabel: string;
  disabled?: boolean;
  onChange: (value: string) => void;
  /** 可选的搜索回调（服务端搜索时用），输入即触发 */
  onQueryChange?: (query: string) => void;
}

/**
 * 带搜索的下拉选择：条目多时比原生 select 好用。
 * 支持键盘上下选择、回车确认、Esc 关闭。
 */
export function SearchSelect({
  value,
  options,
  placeholder,
  emptyLabel,
  disabled,
  onChange,
  onQueryChange,
}: SearchSelectProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const wrapRef = useRef<HTMLDivElement | null>(null);

  const selected = options.find((option) => option.value === value);
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const pool = q
      ? options.filter(
          (option) =>
            option.label.toLowerCase().includes(q) || (option.hint ?? '').toLowerCase().includes(q),
        )
      : options;
    return [{ value: '', label: emptyLabel }, ...pool];
  }, [options, query, emptyLabel]);

  useEffect(() => {
    if (!open) return;
    const onDocClick = (event: MouseEvent) => {
      if (!wrapRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onDocClick);
    return () => document.removeEventListener('mousedown', onDocClick);
  }, [open]);

  useEffect(() => {
    if (!open) {
      setQuery('');
      return;
    }
    setActiveIndex(Math.max(0, filtered.findIndex((option) => option.value === value)));
  }, [open, value, filtered.length]);

  function pick(next: string) {
    onChange(next);
    setOpen(false);
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      setOpen(true);
      setActiveIndex((index) => Math.min(filtered.length - 1, index + 1));
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      setActiveIndex((index) => Math.max(0, index - 1));
      return;
    }
    if (event.key === 'Enter') {
      if (!open) return;
      event.preventDefault();
      const option = filtered[activeIndex];
      if (option) pick(option.value);
      return;
    }
    if (event.key === 'Escape') {
      setOpen(false);
    }
  }

  return (
    <div className="search-select" ref={wrapRef}>
      <div className={`search-select__control${open ? ' is-open' : ''}`}>
        <Icon name="search" size={15} className="search-select__icon" />
        <input
          className="search-select__input"
          value={open ? query : (selected?.label ?? emptyLabel)}
          placeholder={placeholder ?? emptyLabel}
          disabled={disabled}
          onFocus={() => setOpen(true)}
          onClick={() => setOpen(true)}
          onChange={(event) => {
            setQuery(event.target.value);
            onQueryChange?.(event.target.value);
            setOpen(true);
          }}
          onKeyDown={handleKeyDown}
          aria-expanded={open}
          role="combobox"
          aria-autocomplete="list"
        />
        <button
          type="button"
          className="search-select__toggle"
          aria-label={open ? '收起选项' : '展开选项'}
          onClick={() => setOpen((prev) => !prev)}
          disabled={disabled}
          tabIndex={-1}
        >
          <Icon name="down" size={14} />
        </button>
      </div>

      {open && (
        <ul className="search-select__list" role="listbox">
          {filtered.length === 0 && <li className="search-select__empty">没有匹配项</li>}
          {filtered.map((option, index) => (
            <li key={option.value || '__empty__'}>
              <button
                type="button"
                role="option"
                aria-selected={option.value === value}
                className={`search-select__option${index === activeIndex ? ' is-active' : ''}${
                  option.value === value ? ' is-selected' : ''
                }`}
                onMouseEnter={() => setActiveIndex(index)}
                onClick={() => pick(option.value)}
              >
                <span className="search-select__label">{option.label}</span>
                {option.hint && <span className="search-select__hint">{option.hint}</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
