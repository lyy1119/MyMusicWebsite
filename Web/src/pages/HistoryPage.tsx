import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { clearHistory, deleteHistoryItem, fetchHistory } from '../api/history';
import type { HistoryFilter, HistoryItem } from '../api/types';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { requestPlayIntent } from '../player';
import { Icon } from '../components/Icon';
import { formatDuration, formatRelative, formatSeconds, sourceLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

const PAGE_SIZE = 20;

const FILTERS: { value: HistoryFilter; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'in_progress', label: '未听完' },
  { value: 'completed', label: '已听完' },
];

/** 收听历史：续播入口 + 筛选 + 单条删除 / 清空。 */
export function HistoryPage() {
  const [filter, setFilter] = useState<HistoryFilter>('all');
  const [items, setItems] = useState<HistoryItem[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [clearing, setClearing] = useState(false);

  useEffect(() => {
    document.title = '收听历史 · 个人音乐站';
  }, []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    setPage(1);
    fetchHistory(filter, 1, PAGE_SIZE)
      .then((data) => {
        if (cancelled) return;
        setItems(data.items);
        setTotal(data.total);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setItems([]);
        setTotal(0);
        setError(getErrorMessage(err, '历史加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [filter]);

  const queue = useMemo(
    () =>
      toPlayQueue(
        items.map((item) => ({
          id: item.entry.id,
          title: item.entry.title,
          artist: item.entry.artist,
          kind: item.entry.kind,
          cover_url: item.entry.cover_url,
          duration_ms: item.entry.duration_ms ?? item.duration_ms ?? null,
        })),
      ),
    [items],
  );

  async function loadMore() {
    if (loadingMore) return;
    setLoadingMore(true);
    try {
      const next = page + 1;
      const data = await fetchHistory(filter, next, PAGE_SIZE);
      setItems((current) => [...current, ...data.items]);
      setTotal(data.total);
      setPage(next);
    } catch (err) {
      setError(getErrorMessage(err, '加载更多失败'));
    } finally {
      setLoadingMore(false);
    }
  }

  async function handleDelete(entryId: string) {
    setBusyId(entryId);
    try {
      await deleteHistoryItem(entryId);
      setItems((current) => current.filter((item) => item.entry_id !== entryId));
      setTotal((value) => Math.max(0, value - 1));
    } catch (err) {
      setError(getErrorMessage(err, '删除失败'));
    } finally {
      setBusyId(null);
    }
  }

  async function handleClear() {
    if (!window.confirm('确定清空全部收听历史？此操作不可撤销。')) return;
    setClearing(true);
    try {
      await clearHistory();
      setItems([]);
      setTotal(0);
    } catch (err) {
      setError(getErrorMessage(err, '清空失败'));
    } finally {
      setClearing(false);
    }
  }

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">最近收听</h1>
          <p className="page__sub">{loading ? '正在加载…' : total > 0 ? `共 ${total} 条记录` : '暂无记录'}</p>
        </div>
        {items.length > 0 && (
          <button type="button" className="btn btn--ghost btn--sm" onClick={handleClear} disabled={clearing}>
            {clearing ? '清空中…' : '清空'}
          </button>
        )}
      </header>

      <div className="segmented" role="group" aria-label="历史筛选">
        {FILTERS.map((option) => (
          <button
            key={option.value}
            type="button"
            className={`segmented__item${filter === option.value ? ' is-active' : ''}`}
            aria-pressed={filter === option.value}
            onClick={() => setFilter(option.value)}
          >
            {option.label}
          </button>
        ))}
      </div>

      {error && <ErrorBanner message={error} />}

      {loading ? (
        <Loading label="正在加载历史…" />
      ) : items.length === 0 ? (
        <EmptyState
          title={filter === 'completed' ? '还没有听完的作品' : '还没有收听记录'}
          description="在媒体库点开一首歌，听完或中途退出后，这里都会记录下来。"
          action={
            <Link to="/songs" className="btn btn--primary">
              去媒体库
            </Link>
          }
        />
      ) : (
        <>
          <ul className="history-list">
            {items.map((item, index) => {
              const positionSeconds = Math.max(0, Math.floor(item.position_ms / 1000));
              const progress = Math.max(0, Math.min(1, item.progress || 0));
              const durationMs = item.entry.duration_ms ?? item.duration_ms ?? null;
              const continueTo = item.completed
                ? `/play/${item.entry_id}`
                : `/play/${item.entry_id}?t=${positionSeconds}`;

              return (
                <li className="history-row" key={item.entry_id}>
                  <Cover
                    entryId={item.entry.id}
                    title={item.entry.title}
                    size="small"
                    className="history-row__cover"
                  />
                  <div className="history-row__body">
                    <p className="history-row__title">{item.entry.title}</p>
                    <p className="history-row__sub">
                      {item.entry.artist || '未知艺术家'}
                      <span className="muted"> · {sourceLabel(item.source)}</span>
                    </p>
                    <div className="progress" aria-hidden="true">
                      <span className="progress__bar" style={{ width: `${progress * 100}%` }} />
                    </div>
                    <p className="history-row__meta">
                      {item.completed ? (
                        <span className="tag tag--ok">已听完</span>
                      ) : (
                        <span className="muted">
                          {formatSeconds(positionSeconds)} / {formatDuration(durationMs)} · {formatRelative(item.last_played_at)}
                        </span>
                      )}
                      <span className="muted">播放 {item.play_count} 次</span>
                    </p>
                  </div>
                  <div className="history-row__actions">
                    <Link
                      to={continueTo}
                      state={{ queue, index, source: item.source }}
                      onClick={() => requestPlayIntent(item.entry_id)}
                      className="btn btn--primary btn--sm"
                    >
                      {item.completed ? '重新播放' : '继续播放'}
                    </Link>
                    <button
                      type="button"
                      className="icon-btn"
                      aria-label={`删除 ${item.entry.title} 的记录`}
                      onClick={() => void handleDelete(item.entry_id)}
                      disabled={busyId === item.entry_id}
                    >
                      <Icon name="close" size={16} />
                    </button>
                  </div>
                </li>
              );
            })}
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
    </section>
  );
}
