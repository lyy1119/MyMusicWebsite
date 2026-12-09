import { useEffect, useState } from 'react';
import { listEntries } from '../api/entries';
import type { MediaEntrySummary } from '../api/types';
import { getErrorMessage } from '../utils/problem';
import { Loading } from './Feedback';
import { Modal } from './Modal';

interface CoverPickerDialogProps {
  /** 当前条目 id，用于排除自己 */
  excludeId: string;
  onClose: () => void;
  onPick: (entry: MediaEntrySummary) => void;
}

/**
 * 「从其他作品的封面」选择器：只列出当前用户看得见、且已有封面的条目。
 * 选定后由后端把那份封面直接复用给自己的条目（不复制文件）。
 */
export function CoverPickerDialog({ excludeId, onClose, onPick }: CoverPickerDialogProps) {
  const [items, setItems] = useState<MediaEntrySummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState('');
  const [query, setQuery] = useState('');

  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(q.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [q]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    listEntries({ page: 1, page_size: 60, q: query || undefined, sort: '-created_at' })
      .then((data) => {
        if (cancelled) return;
        setItems(data.items.filter((item) => item.has_cover && item.id !== excludeId));
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(getErrorMessage(err, '作品加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [query, excludeId]);

  return (
    <Modal title="选择封面" onClose={onClose}>
      <p className="modal__text">从你看得到的作品里挑一张封面，它会直接复用给自己（不占额外空间）。</p>
      <label className="field">
        <input
          className="input"
          value={q}
          placeholder="搜索作品"
          onChange={(event) => setQ(event.target.value)}
        />
      </label>
      {loading && <Loading label="正在加载封面…" />}
      {error && <p className="form__error">{error}</p>}
      {!loading && !error && items.length === 0 && (
        <p className="modal__text">没有可用的封面。可以先去给某个作品设置封面，或从视频首帧生成。</p>
      )}
      {!loading && !error && items.length > 0 && (
        <ul className="cover-picker">
          {items.map((item) => (
            <li key={item.id}>
              <button type="button" className="cover-picker__item" onClick={() => onPick(item)}>
                <img
                  src={`/api/media/entries/${encodeURIComponent(item.id)}/cover?size=small`}
                  alt=""
                  loading="lazy"
                />
                <span className="cover-picker__title">{item.title}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}
