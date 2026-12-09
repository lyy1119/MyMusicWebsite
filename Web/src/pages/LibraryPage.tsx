import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { listEntries } from '../api/entries';
import type { EntryKind, MediaEntrySummary, SortOption } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { EntryCard } from '../components/EntryCard';
import { Icon } from '../components/Icon';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

const PAGE_SIZE = 24;

const KIND_FILTERS: { value: '' | EntryKind; label: string }[] = [
  { value: '', label: '全部' },
  { value: 'song', label: '歌曲' },
  { value: 'mv', label: 'MV' },
];

const SORT_OPTIONS: { value: SortOption; label: string }[] = [
  { value: '-created_at', label: '最近添加' },
  { value: 'created_at', label: '最早添加' },
  { value: '-play_count', label: '最多播放' },
  { value: 'title', label: '标题排序' },
];

/** 资料库：搜索 + 类型筛选 + 排序 + 卡片列表。 */
export function LibraryPage() {
  const { canUpload } = useAuth();
  const [q, setQ] = useState('');
  const [debouncedQ, setDebouncedQ] = useState('');
  const [kind, setKind] = useState<'' | EntryKind>('');
  const [sort, setSort] = useState<SortOption>('-created_at');

  const [items, setItems] = useState<MediaEntrySummary[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    document.title = '资料库 · 个人音乐站';
  }, []);

  // 输入防抖，避免每次按键都打接口
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQ(q.trim()), 350);
    return () => window.clearTimeout(timer);
  }, [q]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    setPage(1);
    listEntries({ page: 1, page_size: PAGE_SIZE, q: debouncedQ, kind, sort })
      .then((data) => {
        if (cancelled) return;
        setItems(data.items);
        setTotal(data.total);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setItems([]);
        setTotal(0);
        setError(getErrorMessage(err, '资料库加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [debouncedQ, kind, sort]);

  const queue = useMemo(() => toPlayQueue(items), [items]);

  async function loadMore() {
    if (loadingMore) return;
    setLoadingMore(true);
    try {
      const next = page + 1;
      const data = await listEntries({ page: next, page_size: PAGE_SIZE, q: debouncedQ, kind, sort });
      setItems((current) => [...current, ...data.items]);
      setTotal(data.total);
      setPage(next);
    } catch (err) {
      setError(getErrorMessage(err, '加载更多失败'));
    } finally {
      setLoadingMore(false);
    }
  }

  const isEmpty = !loading && !error && items.length === 0;
  const hasQuery = debouncedQ !== '' || kind !== '';

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">资料库</h1>
          <p className="page__sub">
            {loading ? '正在加载…' : total > 0 ? `共 ${total} 条` : '还没有内容'}
          </p>
        </div>
        {canUpload && (
          <Link to="/upload" className="btn btn--ghost btn--sm">
            <Icon name="upload" size={16} /> 上传
          </Link>
        )}
      </header>

      <div className="library-tools">
        <div className="search">
          <Icon name="search" size={18} className="search__icon" />
          <input
            className="search__input"
            type="search"
            inputMode="search"
            placeholder="搜索标题 / 艺术家 / 专辑"
            value={q}
            onChange={(event) => setQ(event.target.value)}
            aria-label="搜索资料库"
          />
        </div>

        <div className="library-tools__row">
          <div className="chips" role="group" aria-label="类型筛选">
            {KIND_FILTERS.map((filter) => (
              <button
                key={filter.value || 'all'}
                type="button"
                className={`chip${kind === filter.value ? ' is-active' : ''}`}
                aria-pressed={kind === filter.value}
                onClick={() => setKind(filter.value)}
              >
                {filter.label}
              </button>
            ))}
          </div>

          <label className="select-field">
            <span className="sr-only">排序方式</span>
            <select
              className="select"
              value={sort}
              onChange={(event) => setSort(event.target.value as SortOption)}
            >
              {SORT_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
        </div>
      </div>

      {error && <ErrorBanner message={error} />}

      {loading ? (
        <Loading label="正在加载资料库…" />
      ) : isEmpty ? (
        hasQuery ? (
          <EmptyState
            title="没有找到匹配的内容"
            description="换个关键词，或切换筛选条件试试。"
            action={
              <button
                type="button"
                className="btn btn--ghost"
                onClick={() => {
                  setQ('');
                  setKind('');
                }}
              >
                清除筛选
              </button>
            }
          />
        ) : (
          <EmptyState
            title="资料库还是空的"
            description={canUpload ? '上传第一首歌或 MV，之后就能在这里收听了。' : '等管理员或使用者分享内容后，这里会出现可收听的作品。'}
            action={
              canUpload ? (
                <Link to="/upload" className="btn btn--primary">
                  去上传
                </Link>
              ) : undefined
            }
          />
        )
      ) : (
        <>
          <div className="card-grid">
            {items.map((entry, index) => (
              <EntryCard key={entry.id} entry={entry} queue={queue} index={index} />
            ))}
          </div>

          {items.length < total && (
            <div className="load-more">
              <button type="button" className="btn btn--ghost" onClick={loadMore} disabled={loadingMore}>
                {loadingMore ? '加载中…' : '加载更多'}
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}
