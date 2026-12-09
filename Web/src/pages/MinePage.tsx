import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { deleteEntry, listEntries } from '../api/entries';
import type { MediaEntry, MediaEntrySummary, SortOption } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { Cover } from '../components/Cover';
import { EntryEditDialog } from '../components/EntryEditDialog';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { ConfirmDialog } from '../components/Modal';
import { formatDuration, formatRelative, kindLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

const PAGE_SIZE = 20;

const SORT_OPTIONS: { value: SortOption; label: string }[] = [
  { value: '-created_at', label: '最近添加' },
  { value: 'created_at', label: '最早添加' },
  { value: '-play_count', label: '最多播放' },
  { value: 'title', label: '标题排序' },
];

const VISIBILITY_LABELS: Record<string, string> = {
  private: '仅自己',
  shared: '共享',
  global: '全站',
};

const STATUS_LABELS: Record<string, string> = {
  processing: '处理中',
  ready: '就绪',
  failed: '失败',
  deleted: '已删除',
};

/** 我的条目：当前用户创建的内容，可编辑元数据、可见性，或删除（进回收站）。 */
export function MinePage() {
  const { me } = useAuth();
  const ownerId = me?.id ?? '';

  const [items, setItems] = useState<MediaEntrySummary[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [q, setQ] = useState('');
  const [debouncedQ, setDebouncedQ] = useState('');
  const [sort, setSort] = useState<SortOption>('-created_at');
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<MediaEntrySummary | null>(null);
  const [deleting, setDeleting] = useState<MediaEntrySummary | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);

  useEffect(() => {
    document.title = '我的条目 · 个人音乐站';
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQ(q.trim()), 350);
    return () => window.clearTimeout(timer);
  }, [q]);

  useEffect(() => {
    if (!ownerId) return;
    let cancelled = false;
    setLoading(true);
    setError(null);
    setPage(1);
    listEntries({ page: 1, page_size: PAGE_SIZE, owner_id: ownerId, q: debouncedQ, sort })
      .then((data) => {
        if (cancelled) return;
        setItems(data.items);
        setTotal(data.total);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setItems([]);
        setTotal(0);
        setError(getErrorMessage(err, '我的条目加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [ownerId, debouncedQ, sort]);

  const queue = useMemo(() => toPlayQueue(items), [items]);

  async function loadMore() {
    if (loadingMore || !ownerId) return;
    setLoadingMore(true);
    try {
      const next = page + 1;
      const data = await listEntries({
        page: next,
        page_size: PAGE_SIZE,
        owner_id: ownerId,
        q: debouncedQ,
        sort,
      });
      setItems((current) => [...current, ...data.items]);
      setTotal(data.total);
      setPage(next);
    } catch (err) {
      setError(getErrorMessage(err, '加载更多失败'));
    } finally {
      setLoadingMore(false);
    }
  }

  function handleSaved(updated: MediaEntry) {
    setItems((current) =>
      current.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)),
    );
  }

  async function handleDelete() {
    if (!deleting) return;
    setDeleteBusy(true);
    try {
      await deleteEntry(deleting.id);
      setItems((current) => current.filter((item) => item.id !== deleting.id));
      setTotal((value) => Math.max(0, value - 1));
      setDeleting(null);
    } catch (err) {
      setError(getErrorMessage(err, '删除失败'));
    } finally {
      setDeleteBusy(false);
    }
  }

  const isEmpty = !loading && !error && items.length === 0;

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">我的条目</h1>
          <p className="page__sub">
            {loading ? '正在加载…' : total > 0 ? `共 ${total} 条` : '你还没有创建条目'}
          </p>
        </div>
        <Link to="/upload" className="btn btn--ghost btn--sm">
          <Icon name="upload" size={16} /> 上传
        </Link>
      </header>

      <div className="library-tools">
        <div className="search">
          <Icon name="search" size={18} className="search__icon" />
          <input
            className="search__input"
            type="search"
            inputMode="search"
            placeholder="搜索我的条目"
            value={q}
            onChange={(event) => setQ(event.target.value)}
            aria-label="搜索我的条目"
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
        <Loading label="正在加载我的条目…" />
      ) : isEmpty ? (
        debouncedQ ? (
          <EmptyState
            title="没有匹配的条目"
            description="换个关键词试试。"
            action={
              <button type="button" className="btn btn--ghost" onClick={() => setQ('')}>
                清除搜索
              </button>
            }
          />
        ) : (
          <EmptyState
            title="还没有上传过内容"
            description="上传歌曲或 MV 后，可以在这里修改标题、艺术家、可见性，或删除并送进回收站。"
            action={
              <Link to="/upload" className="btn btn--primary">
                去上传
              </Link>
            }
          />
        )
      ) : (
        <>
          <ul className="row-list">
            {items.map((item, index) => (
              <li className="entry-row" key={item.id}>
                <Link
                  to={`/play/${item.id}`}
                  state={{ queue, index, source: 'global' }}
                  className="entry-row__main"
                  aria-label={`播放 ${item.title}`}
                >
                  <Cover
                    entryId={item.id}
                    title={item.title}
                    size="small"
                    className="entry-row__cover"
                  />
                  <div className="entry-row__body">
                    <p className="entry-row__title">{item.title}</p>
                    <p className="entry-row__sub">{item.artist || '未知艺术家'}</p>
                    <p className="entry-row__meta">
                      <span className={`tag${item.kind === 'mv' ? ' tag--accent' : ''}`}>
                        {kindLabel(item.kind)}
                      </span>
                      <span className="tag">{VISIBILITY_LABELS[item.visibility] ?? item.visibility}</span>
                      {item.status !== 'ready' && (
                        <span className="tag tag--warn">{STATUS_LABELS[item.status] ?? item.status}</span>
                      )}
                      <span className="muted">{formatDuration(item.duration_ms)}</span>
                      <span className="muted">· {formatRelative(item.created_at)}</span>
                    </p>
                  </div>
                </Link>
                <div className="entry-row__actions">
                  <button
                    type="button"
                    className="icon-btn"
                    aria-label={`编辑 ${item.title}`}
                    onClick={() => setEditing(item)}
                  >
                    <Icon name="edit" size={16} />
                  </button>
                  <button
                    type="button"
                    className="icon-btn icon-btn--danger"
                    aria-label={`删除 ${item.title}`}
                    onClick={() => setDeleting(item)}
                  >
                    <Icon name="trash" size={16} />
                  </button>
                </div>
              </li>
            ))}
          </ul>

          {items.length < total && (
            <div className="load-more">
              <button type="button" className="btn btn--ghost" onClick={loadMore} disabled={loadingMore}>
                {loadingMore ? '加载中…' : '加载更多'}
              </button>
            </div>
          )}
        </>
      )}

      {editing && (
        <EntryEditDialog
          entry={editing}
          onClose={() => setEditing(null)}
          onSaved={handleSaved}
        />
      )}

      {deleting && (
        <ConfirmDialog
          title="删除条目"
          message={`确定删除《${deleting.title}》吗？删除后条目会进入回收站，站点会在保留期结束后自动清理文件，期间不会再出现在资料库和歌单里。`}
          confirmLabel="删除"
          danger
          busy={deleteBusy}
          onConfirm={() => void handleDelete()}
          onCancel={() => setDeleting(null)}
        />
      )}
    </section>
  );
}
