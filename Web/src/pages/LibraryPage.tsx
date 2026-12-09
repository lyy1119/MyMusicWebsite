import { useEffect, useMemo, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { listEntries } from '../api/entries';
import type { EntryKind, MediaEntrySummary, SortOption } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { EntryCard } from '../components/EntryCard';
import { Icon } from '../components/Icon';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

const PAGE_SIZE = 24;

const SORT_OPTIONS: { value: SortOption; label: string }[] = [
  { value: '-created_at', label: '最近添加' },
  { value: 'created_at', label: '最早添加' },
  { value: '-play_count', label: '最多播放' },
  { value: 'title', label: '标题排序' },
];

const TABS: { value: EntryKind; label: string; to: string }[] = [
  { value: 'song', label: '歌曲', to: '/songs' },
  { value: 'mv', label: 'MV', to: '/mv' },
];

/**
 * 资料库：歌曲 / MV 两个分类（路由 /songs 与 /mv 用同一个组件），
 * 各自带搜索、排序、分页与卡片列表。
 */
export function LibraryPage({ kind }: { kind: EntryKind }) {
  const { canUpload } = useAuth();
  const navigate = useNavigate();
  const [q, setQ] = useState('');
  const [debouncedQ, setDebouncedQ] = useState('');
  const [sort, setSort] = useState<SortOption>('-created_at');

  const [items, setItems] = useState<MediaEntrySummary[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const isVideo = kind === 'mv';

  useEffect(() => {
    document.title = `${isVideo ? 'MV' : '歌曲'} · 资料库 · 个人音乐站`;
  }, [isVideo]);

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
  const hasQuery = debouncedQ !== '';

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">资料库</h1>
          <p className="page__sub">
            {loading
              ? '正在加载…'
              : total > 0
                ? `共 ${total} ${isVideo ? '个 MV' : '首歌曲'}`
                : isVideo
                  ? '还没有 MV'
                  : '还没有歌曲'}
          </p>
        </div>
        {canUpload && (
          <Link to="/upload" className="btn btn--ghost btn--sm">
            <Icon name="upload" size={16} /> 上传
          </Link>
        )}
      </header>

      <div className="segmented segmented--wide" role="tablist" aria-label="资料库分类">
        {TABS.map((tab) => (
          <button
            key={tab.value}
            type="button"
            role="tab"
            aria-selected={kind === tab.value}
            className={`segmented__item${kind === tab.value ? ' is-active' : ''}`}
            onClick={() => navigate(tab.to)}
          >
            {tab.label}
          </button>
        ))}
      </div>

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
            description="换个关键词试试，或切到另一个分类。"
            action={
              <button type="button" className="btn btn--ghost" onClick={() => setQ('')}>
                清除搜索
              </button>
            }
          />
        ) : (
          <EmptyState
            title={isVideo ? '还没有 MV' : '还没有歌曲'}
            description={
              isVideo
                ? canUpload
                  ? '上传一个视频文件，会自动转出浏览器通用格式，并额外拆出一条音频条目。'
                  : '等管理员或使用者分享 MV 后，这里会出现可观看的作品。'
                : canUpload
                  ? '上传第一首歌，之后就能在这里收听，也可以加入歌单。'
                  : '等管理员或使用者分享内容后，这里会出现可收听的歌曲。'
            }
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
