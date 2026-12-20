import { useEffect, useMemo, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { listEntries } from '../api/entries';
import type { EntryKind, MediaEntrySummary, SortOption } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { EntryCard } from '../components/EntryCard';
import { EntryRow } from '../components/EntryRow';
import { Icon } from '../components/Icon';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

const PAGE_SIZE = 24;

/** 视图排布的本地存储键与取值 */
const LIBRARY_VIEW_KEY = 'pmusic_library_view';
type LibraryView = 'grid' | 'detail';

/** 分组方式的本地存储键与取值（类似资源管理器按日期分组：这里按歌手 / 专辑） */
const LIBRARY_GROUP_KEY = 'pmusic_library_group';
type GroupMode = 'none' | 'artist' | 'album';

const GROUP_OPTIONS: { value: GroupMode; label: string }[] = [
  { value: 'none', label: '不分组' },
  { value: 'artist', label: '按歌手分组' },
  { value: 'album', label: '按专辑分组' },
];

interface EntryGroup {
  key: string;
  label: string;
  items: MediaEntrySummary[];
}

/**
 * 按歌手 / 专辑把当前已加载的条目分组：
 * 组按名称字典序排序（空值归「未知歌手 / 未知专辑」排在最后），组内条目同样按标题字典序排序。
 */
function groupEntries(items: MediaEntrySummary[], mode: Exclude<GroupMode, 'none'>): EntryGroup[] {
  const map = new Map<string, EntryGroup>();
  for (const item of items) {
    const raw = (mode === 'artist' ? item.artist : item.album) ?? '';
    const label = raw.trim();
    const key = label || '__unknown__';
    let group = map.get(key);
    if (!group) {
      group = {
        key,
        label: label || (mode === 'artist' ? '未知歌手' : '未知专辑'),
        items: [],
      };
      map.set(key, group);
    }
    group.items.push(item);
  }
  const groups = Array.from(map.values());
  for (const group of groups) {
    // 同歌手 / 同专辑的条目按标题字典顺序排序
    group.items.sort((a, b) => a.title.localeCompare(b.title, 'zh-Hans-CN'));
  }
  return groups.sort((a, b) => {
    if (a.key === '__unknown__') return 1;
    if (b.key === '__unknown__') return -1;
    return a.label.localeCompare(b.label, 'zh-Hans-CN');
  });
}

const SORT_OPTIONS: { value: SortOption; label: string }[] = [
  { value: '-created_at', label: '最近添加' },
  { value: 'created_at', label: '最早添加' },
  { value: '-play_count', label: '最多播放' },
  { value: 'title', label: '标题排序' },
  { value: 'artist', label: '按歌手排序' },
  { value: 'album', label: '按专辑排序' },
];

const TABS: { value: EntryKind; label: string; to: string }[] = [
  { value: 'song', label: '歌曲', to: '/songs' },
  { value: 'mv', label: 'MV', to: '/mv' },
];

/**
 * 媒体库：歌曲 / MV 两个分类（路由 /songs 与 /mv 用同一个组件），
 * 各自带搜索、排序、分页与卡片列表。
 */
export function LibraryPage({ kind }: { kind: EntryKind }) {
  const { canUpload } = useAuth();
  const navigate = useNavigate();
  const [q, setQ] = useState('');
  const [debouncedQ, setDebouncedQ] = useState('');
  const [sort, setSort] = useState<SortOption>('-created_at');
  // 视图排布：卡片 或 详细信息；记在本地，下次进来保持
  const [view, setView] = useState<LibraryView>(() => {
    try {
      const saved = localStorage.getItem(LIBRARY_VIEW_KEY);
      return saved === 'detail' ? 'detail' : 'grid';
    } catch {
      return 'grid';
    }
  });

  // 分组方式：不分组 / 按歌手 / 按专辑
  const [groupMode, setGroupMode] = useState<GroupMode>(() => {
    try {
      const saved = localStorage.getItem(LIBRARY_GROUP_KEY);
      return saved === 'artist' || saved === 'album' ? saved : 'none';
    } catch {
      return 'none';
    }
  });
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());

  const [items, setItems] = useState<MediaEntrySummary[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const isVideo = kind === 'mv';

  useEffect(() => {
    try {
      localStorage.setItem(LIBRARY_VIEW_KEY, view);
    } catch {
      // 隐私模式忽略
    }
  }, [view]);

  useEffect(() => {
    try {
      localStorage.setItem(LIBRARY_GROUP_KEY, groupMode);
    } catch {
      // 隐私模式忽略
    }
  }, [groupMode]);

  useEffect(() => {
    document.title = `${isVideo ? 'MV' : '歌曲'} · 媒体库 · 个人音乐站`;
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
        setError(getErrorMessage(err, '媒体库加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [debouncedQ, kind, sort]);

  const queue = useMemo(() => toPlayQueue(items), [items]);
  const groups = useMemo(
    () => (groupMode === 'none' ? null : groupEntries(items, groupMode)),
    [items, groupMode],
  );
  const indexById = useMemo(() => {
    const map = new Map<string, number>();
    items.forEach((item, index) => map.set(item.id, index));
    return map;
  }, [items]);

  function toggleGroup(key: string) {
    setCollapsed((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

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
          <h1 className="page__title">媒体库</h1>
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

      <div className="segmented segmented--wide" role="tablist" aria-label="媒体库分类">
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
            aria-label="搜索媒体库"
          />
        </div>

        <div className="library-tools__row">
          <div className="view-switch" role="group" aria-label="排列方式">
            <button
              type="button"
              className={`icon-btn${view === 'grid' ? ' is-active' : ''}`}
              aria-label="卡片视图"
              aria-pressed={view === 'grid'}
              title="卡片视图"
              onClick={() => setView('grid')}
            >
              <Icon name="grid" size={17} />
            </button>
            <button
              type="button"
              className={`icon-btn${view === 'detail' ? ' is-active' : ''}`}
              aria-label="详细信息视图"
              aria-pressed={view === 'detail'}
              title="详细信息"
              onClick={() => setView('detail')}
            >
              <Icon name="rows" size={17} />
            </button>
          </div>

          <label className="select-field">
            <span className="sr-only">分组方式</span>
            <select
              className="select"
              value={groupMode}
              onChange={(event) => {
                setGroupMode(event.target.value as GroupMode);
                setCollapsed(new Set());
              }}
            >
              {GROUP_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>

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
        <Loading label="正在加载媒体库…" />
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
          {groups ? (
            groups.map((group) => {
              const isCollapsed = collapsed.has(group.key);
              return (
                <section key={group.key} className="lib-group">
                  <button
                    type="button"
                    className="lib-group__head"
                    aria-expanded={!isCollapsed}
                    onClick={() => toggleGroup(group.key)}
                  >
                    <Icon
                      name="chevron-left"
                      size={16}
                      className={`lib-group__chevron${isCollapsed ? ' is-collapsed' : ''}`}
                    />
                    <span className="lib-group__title">{group.label}</span>
                    <span className="lib-group__count">{group.items.length}</span>
                  </button>
                  {!isCollapsed &&
                    (view === 'grid' ? (
                      <div className="card-grid">
                        {group.items.map((entry) => (
                          <EntryCard
                            key={entry.id}
                            entry={entry}
                            queue={queue}
                            index={indexById.get(entry.id) ?? 0}
                          />
                        ))}
                      </div>
                    ) : (
                      <div className="entry-table">
                        <div className="entry-table__head" aria-hidden="true">
                          <span>标题</span>
                          <span>类型</span>
                          <span>音质 / 画质</span>
                          <span>时长</span>
                          <span>播放</span>
                        </div>
                        <ul className="entry-table__body">
                          {group.items.map((entry) => (
                            <EntryRow
                              key={entry.id}
                              entry={entry}
                              queue={queue}
                              index={indexById.get(entry.id) ?? 0}
                            />
                          ))}
                        </ul>
                      </div>
                    ))}
                </section>
              );
            })
          ) : view === 'grid' ? (
            <>
              <div className="card-grid">
                {items.map((entry, index) => (
                  <EntryCard key={entry.id} entry={entry} queue={queue} index={index} />
                ))}
              </div>
            </>
          ) : (
            <>
              <div className="entry-table">
                <div className="entry-table__head" aria-hidden="true">
                  <span>标题</span>
                  <span>类型</span>
                  <span>音质 / 画质</span>
                  <span>时长</span>
                  <span>播放</span>
                </div>
                <ul className="entry-table__body">
                  {items.map((entry, index) => (
                    <EntryRow key={entry.id} entry={entry} queue={queue} index={index} />
                  ))}
                </ul>
              </div>
            </>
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
    </section>
  );
}
