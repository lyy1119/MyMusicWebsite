import { useEffect, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  batchDeleteEntries,
  batchUpdateEntries,
  deleteEntry,
  listEntries,
  updateEntry,
} from '../api/entries';
import type { MediaEntrySummary, SortOption, Visibility } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { ConfirmDialog } from '../components/Modal';
import { formatDuration, formatRelative, kindLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

const PAGE_SIZE = 20;

const SORT_OPTIONS: { value: SortOption; label: string }[] = [
  { value: '-created_at', label: '最近添加' },
  { value: 'created_at', label: '最早添加' },
  { value: '-play_count', label: '最多播放' },
  { value: 'title', label: '标题排序' },
];

const VISIBILITY_LABELS: Record<string, string> = {
  private: '私人',
  shared: '仅用户',
  global: '公开共享',
};

const STATUS_LABELS: Record<string, string> = {
  processing: '处理中',
  ready: '就绪',
  failed: '失败',
  deleted: '已删除',
};

/** 我的条目：当前用户创建的内容，可编辑元数据、可见性，或删除（进回收站）。 */
export function MinePage() {
  const navigate = useNavigate();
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

  const [deleting, setDeleting] = useState<MediaEntrySummary | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);
  // 多选
  const [selectMode, setSelectMode] = useState(false);
  const [selected, setSelected] = useState<string[]>([]);
  const [batchOpen, setBatchOpen] = useState(false);
  const [batchBusy, setBatchBusy] = useState(false);
  const [reloadToken, setReloadToken] = useState(0);
  // 正在切换「允许下载」的条目 id
  const [togglingDownload, setTogglingDownload] = useState<string | null>(null);
  // 批量设置：共享状态 / 允许下载
  const [bulkVisibility, setBulkVisibility] = useState<Visibility>('global');
  const [bulkBusy, setBulkBusy] = useState(false);
  const reloadPage = () => setReloadToken((value) => value + 1);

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
  }, [ownerId, debouncedQ, sort, reloadToken]);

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

  function toggleSelect(id: string) {
    setSelected((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  }

  function exitSelectMode() {
    setSelectMode(false);
    setSelected([]);
  }

  /** 切换「允许下载」：仅上传者/管理员可用，后端会再校验一次 */
  async function toggleDownloadable(item: MediaEntrySummary) {
    if (togglingDownload) return;
    setTogglingDownload(item.id);
    setError(null);
    const next = !item.downloadable;
    try {
      await updateEntry(item.id, { downloadable: next });
      setItems((current) =>
        current.map((row) => (row.id === item.id ? { ...row, downloadable: next } : row)),
      );
    } catch (err) {
      setError(getErrorMessage(err, '设置失败'));
    } finally {
      setTogglingDownload(null);
    }
  }

  /** 批量设置共享状态 / 允许下载（单次请求，后端逐条校验归属） */
  async function handleBatchUpdate(patch: { visibility?: Visibility; downloadable?: boolean }) {
    if (selected.length === 0 || bulkBusy) return;
    setBulkBusy(true);
    setError(null);
    try {
      const result = await batchUpdateEntries(selected, patch);
      if (result.skipped.length > 0) {
        setError(
          `已更新 ${result.updated} 条，${result.skipped.length} 条未更新（无权限或已不存在）`,
        );
      }
      await reloadPage();
    } catch (err) {
      setError(getErrorMessage(err, '批量设置失败'));
    } finally {
      setBulkBusy(false);
    }
  }

  async function handleBatchDelete() {
    if (selected.length === 0) return;
    setBatchBusy(true);
    try {
      const result = await batchDeleteEntries(selected);
      // 不在 skipped 里的就是删掉的；本地先移除，再让列表重新拉一次兜底
      const skippedIds = new Set(result.skipped.map((item) => item.id));
      setItems((current) =>
        current.filter((item) => !selected.includes(item.id) || skippedIds.has(item.id)),
      );
      setTotal((value) => Math.max(0, value - result.deleted));
      if (result.skipped.length > 0) {
        setError(`已删除 ${result.deleted} 条，${result.skipped.length} 条未删除（无权限或已不存在）`);
      }
      setBatchOpen(false);
      exitSelectMode();
      void reloadPage();
    } catch (err) {
      setError(getErrorMessage(err, '批量删除失败'));
    } finally {
      setBatchBusy(false);
    }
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
        <div className="page__head-actions">
          {items.length > 0 && (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => (selectMode ? exitSelectMode() : setSelectMode(true))}
            >
              {selectMode ? '完成' : '多选'}
            </button>
          )}
          <Link to="/upload" className="btn btn--ghost btn--sm">
            <Icon name="upload" size={16} /> 上传
          </Link>
        </div>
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
          <ul className="mine-list">
            {items.map((item) => (
              <li
                className={`mine-row${selected.includes(item.id) ? ' is-selected' : ''}`}
                key={item.id}
              >
                {selectMode && (
                  <label className="mine-row__check">
                    <input
                      type="checkbox"
                      checked={selected.includes(item.id)}
                      onChange={() => toggleSelect(item.id)}
                      aria-label={`选择 ${item.title}`}
                    />
                  </label>
                )}

                <Link
                  to={`/entry/${item.id}`}
                  className="mine-row__main"
                  aria-label={`查看 ${item.title} 详情`}
                  onClick={(event) => {
                    if (selectMode) {
                      event.preventDefault();
                      toggleSelect(item.id);
                    }
                  }}
                >
                  <Cover
                    entryId={item.id}
                    title={item.title}
                    size="medium"
                    className="mine-row__cover"
                  />

                  {/* 一行展示：曲名 · 歌手 · 专辑 · 时间，全部左对齐 */}
                  <span className="mine-row__title">{item.title}</span>
                  <span className="mine-row__sep" aria-hidden="true">|</span>
                  <span className="mine-row__field">{item.artist || '未知艺术家'}</span>
                  <span className="mine-row__sep" aria-hidden="true">|</span>
                  <span className="mine-row__field">{item.album || '—'}</span>
                  <span className="mine-row__sep" aria-hidden="true">|</span>
                  <span className="mine-row__field mine-row__field--time">
                    {formatRelative(item.created_at)}
                  </span>

                  <span className="mine-row__tags">
                    <span className={`tag${item.kind === 'mv' ? ' tag--accent' : ''}`}>
                      {kindLabel(item.kind)}
                    </span>
                    <span className="tag">
                      {VISIBILITY_LABELS[item.visibility] ?? item.visibility}
                    </span>
                    {item.status !== 'ready' && (
                      <span className="tag tag--warn">
                        {STATUS_LABELS[item.status] ?? item.status}
                      </span>
                    )}
                    <span className="muted">{formatDuration(item.duration_ms)}</span>
                  </span>
                </Link>

                {!selectMode && (
                  <div className="mine-row__actions">
                    <button
                      type="button"
                      className={`icon-btn${item.downloadable ? ' is-active' : ''}`}
                      aria-label={item.downloadable ? `关闭《${item.title}》的下载` : `允许下载《${item.title}》`}
                      aria-pressed={item.downloadable}
                      title={item.downloadable ? '已允许下载（点击关闭）' : '允许下载'}
                      disabled={togglingDownload === item.id}
                      onClick={() => void toggleDownloadable(item)}
                    >
                      <Icon name="download" size={16} />
                    </button>
                    <button
                      type="button"
                      className="icon-btn"
                      aria-label={`编辑 ${item.title}`}
                      onClick={() => navigate(`/entry/${item.id}/edit`)}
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
                )}
              </li>
            ))}
          </ul>

          {selectMode && (
            <div className="bulk-bar">
              <span className="bulk-bar__count">已选 {selected.length} 项</span>
              <button
                type="button"
                className="link-btn"
                onClick={() =>
                  setSelected(
                    selected.length === items.length ? [] : items.map((item) => item.id),
                  )
                }
              >
                {selected.length === items.length ? '取消全选' : '全选本页'}
              </button>

              <label className="bulk-bar__field">
                <span className="sr-only">共享状态</span>
                <select
                  className="select"
                  value={bulkVisibility}
                  onChange={(event) => setBulkVisibility(event.target.value as Visibility)}
                  disabled={bulkBusy}
                >
                  <option value="global">公开共享</option>
                  <option value="shared">仅用户</option>
                  <option value="private">私人</option>
                </select>
              </label>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={selected.length === 0 || bulkBusy}
                onClick={() => void handleBatchUpdate({ visibility: bulkVisibility })}
              >
                应用共享状态
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={selected.length === 0 || bulkBusy}
                onClick={() => void handleBatchUpdate({ downloadable: true })}
              >
                允许下载
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={selected.length === 0 || bulkBusy}
                onClick={() => void handleBatchUpdate({ downloadable: false })}
              >
                禁止下载
              </button>
              <button
                type="button"
                className="btn btn--danger btn--sm"
                disabled={selected.length === 0}
                onClick={() => setBatchOpen(true)}
              >
                删除所选
              </button>
            </div>
          )}

          {items.length < total && (
            <div className="load-more">
              <button type="button" className="btn btn--ghost" onClick={loadMore} disabled={loadingMore}>
                {loadingMore ? '加载中…' : '加载更多'}
              </button>
            </div>
          )}
        </>
      )}

      {batchOpen && (
        <ConfirmDialog
          title="批量删除条目"
          message={`确定删除选中的 ${selected.length} 个条目吗？删除后条目进入回收站，保留期结束后自动清理文件，期间不会再出现在媒体库和歌单里。`}
          confirmLabel={`删除 ${selected.length} 项`}
          danger
          busy={batchBusy}
          onConfirm={() => void handleBatchDelete()}
          onCancel={() => setBatchOpen(false)}
        />
      )}

      {deleting && (
        <ConfirmDialog
          title="删除条目"
          message={`确定删除《${deleting.title}》吗？删除后条目会进入回收站，站点会在保留期结束后自动清理文件，期间不会再出现在媒体库和歌单里。`}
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
