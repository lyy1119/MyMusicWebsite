import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import {
  deletePlaylist,
  getPlaylist,
  movePlaylistItem,
  removePlaylistItem,
} from '../api/playlists';
import type { PlaylistDetail } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { requestPlayIntent, toPlayQueue } from '../player';
import { Icon } from '../components/Icon';
import { ConfirmDialog } from '../components/Modal';
import { PlaylistFormDialog } from '../components/PlaylistFormDialog';
import { formatDuration, formatRelative, kindLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { useGoBack } from '../utils/navigation';

/** 歌单详情：条目顺序调整、移除、播放全部、重命名 / 删除歌单。 */
export function PlaylistDetailPage() {
  const goBack = useGoBack('/playlists');
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const { me } = useAuth();

  const [detail, setDetail] = useState<PlaylistDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busyItemId, setBusyItemId] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleteBusy, setDeleteBusy] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await getPlaylist(id);
      setDetail(data);
      document.title = `${data.name} · 歌单 · 个人音乐站`;
    } catch (err) {
      setDetail(null);
      setError(getErrorMessage(err, '歌单加载失败'));
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    void load();
  }, [load]);

  // 歌单只有所有者或管理员可重命名 / 删除（与后端权限一致）
  const canManage = me != null && detail != null && (me.role === 'admin' || me.id === detail.owner_id);
  const entries = useMemo(() => detail?.items.map((item) => item.entry) ?? [], [detail]);
  const queue = useMemo(() => toPlayQueue(entries), [entries]);
  const playState = useMemo(
    () => ({ queue, index: 0, source: 'playlist' as const, playlist_id: id }),
    [queue, id],
  );

  async function move(index: number, direction: -1 | 1) {
    if (!detail || busyItemId) return;
    const items = detail.items;
    const target = index + direction;
    if (target < 0 || target >= items.length) return;
    const moving = items[index];
    const neighbor = items[target];
    // 浮点排序位：插到「邻居的外侧」中间，避免和已有 position 撞在一起
    const newPosition =
      direction === -1
        ? items[index - 2]
          ? (items[index - 2].position + neighbor.position) / 2
          : neighbor.position - 1
        : items[index + 2]
          ? (neighbor.position + items[index + 2].position) / 2
          : neighbor.position + 1;
    setBusyItemId(moving.id);
    try {
      await movePlaylistItem(detail.id, moving.id, newPosition);
      await load();
    } catch (err) {
      setError(getErrorMessage(err, '调整顺序失败'));
    } finally {
      setBusyItemId(null);
    }
  }

  async function remove(itemId: string) {
    if (!detail || busyItemId) return;
    setBusyItemId(itemId);
    try {
      await removePlaylistItem(detail.id, itemId);
      setDetail((current) =>
        current
          ? {
              ...current,
              items: current.items.filter((item) => item.id !== itemId),
              item_count: Math.max(0, current.item_count - 1),
            }
          : current,
      );
    } catch (err) {
      setError(getErrorMessage(err, '移除失败'));
    } finally {
      setBusyItemId(null);
    }
  }

  async function handleDeletePlaylist() {
    if (!detail) return;
    setDeleteBusy(true);
    try {
      await deletePlaylist(detail.id);
      navigate('/playlists', { replace: true });
    } catch (err) {
      setError(getErrorMessage(err, '删除失败'));
      setDeleteBusy(false);
    }
  }

  if (loading && !detail) {
    return (
      <section className="page">
        <div className="player__topbar">
          <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
            <Icon name="chevron-left" size={20} />
          </button>
        </div>
        <Loading label="正在加载歌单…" />
      </section>
    );
  }

  if (!detail) {
    return (
      <section className="page">
        <div className="player__topbar">
          <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
            <Icon name="chevron-left" size={20} />
          </button>
        </div>
        <ErrorBanner message={error ?? '歌单不存在'} />
        <EmptyState
          title="无法打开歌单"
          description="歌单可能已被删除，或你没有访问权限。"
          action={
            <Link to="/playlists" className="btn btn--primary">
              返回歌单
            </Link>
          }
        />
      </section>
    );
  }

  return (
    <section className="page">
      <div className="player__topbar">
        <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
          <Icon name="chevron-left" size={20} />
        </button>
        {canManage ? (
          <div className="topbar__actions">
            <button type="button" className="icon-btn" aria-label="重命名歌单" onClick={() => setRenaming(true)}>
              <Icon name="edit" size={16} />
            </button>
            <button
              type="button"
              className="icon-btn icon-btn--danger"
              aria-label="删除歌单"
              onClick={() => setConfirmDelete(true)}
            >
              <Icon name="trash" size={16} />
            </button>
          </div>
        ) : (
          <span />
        )}
      </div>

      <header className="page__head">
        <div className="playlist-head">
          {detail.cover_entry_id && (
            <Cover
              entryId={detail.cover_entry_id}
              title={detail.name}
              size="medium"
              className="playlist-head__cover"
            />
          )}
          <div>
          <h1 className="page__title">{detail.name}</h1>
          <p className="page__sub">
            {detail.item_count} 个条目 · 更新于 {formatRelative(detail.updated_at)}
          </p>
          {detail.description && <p className="page__sub">{detail.description}</p>}
          </div>
        </div>
        {detail.items.length > 0 && (
          <Link
            to={`/play/${detail.items[0].entry.id}`}
            state={playState}
            className="btn btn--primary btn--sm"
            onClick={() => requestPlayIntent(detail.items[0].entry.id)}
          >
            <Icon name="play" size={15} filled /> 播放全部
          </Link>
        )}
      </header>

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}

      {detail.items.length === 0 ? (
        <EmptyState
          title="歌单还是空的"
          description="去媒体库点条目卡片上的「＋」，就能把歌曲或 MV 加进来。"
          action={
            <>
              <Link to="/songs" className="btn btn--primary">
                去歌曲库
              </Link>
              <Link to="/mv" className="btn btn--ghost">
                去 MV
              </Link>
            </>
          }
        />
      ) : (
        <ul className="row-list">
          {detail.items.map((item, index) => {
            const entry = item.entry;
            return (
              <li className="song-row" key={item.id}>
                <span className="song-row__index" aria-hidden="true">
                  {index + 1}
                </span>
                <Link
                  to={`/entry/${entry.id}`}
                  className="song-row__main"
                  aria-label={`查看 ${entry.title} 详情`}
                >
                  <Cover
                    entryId={entry.id}
                    title={entry.title}
                    size="small"
                    className="song-row__cover"
                  />
                  <span className="song-row__body">
                    <span className="song-row__title">{entry.title}</span>
                    <span className="song-row__sub">{entry.artist || '未知艺术家'}</span>
                    <span className="song-row__meta">
                      <span className={`tag${entry.kind === 'mv' ? ' tag--accent' : ''}`}>
                        {kindLabel(entry.kind)}
                      </span>
                      <span className="muted">{formatDuration(entry.duration_ms)}</span>
                      {entry.status !== 'ready' && <span className="tag tag--warn">处理中</span>}
                    </span>
                  </span>
                </Link>
                <div className="song-row__actions">
                  <button
                    type="button"
                    className="icon-btn icon-btn--tiny"
                    aria-label={`上移 ${entry.title}`}
                    disabled={index === 0 || busyItemId != null}
                    onClick={() => void move(index, -1)}
                  >
                    <Icon name="up" size={15} />
                  </button>
                  <button
                    type="button"
                    className="icon-btn icon-btn--tiny"
                    aria-label={`下移 ${entry.title}`}
                    disabled={index === detail.items.length - 1 || busyItemId != null}
                    onClick={() => void move(index, 1)}
                  >
                    <Icon name="down" size={15} />
                  </button>
                  <button
                    type="button"
                    className="icon-btn icon-btn--tiny icon-btn--danger"
                    aria-label={`从歌单移除 ${entry.title}`}
                    disabled={busyItemId != null}
                    onClick={() => void remove(item.id)}
                  >
                    <Icon name="close" size={15} />
                  </button>
                </div>
              </li>
            );
          })}
        </ul>
      )}

      {renaming && (
        <PlaylistFormDialog
          playlist={detail}
          onClose={() => setRenaming(false)}
          onSaved={(updated) =>
            setDetail((current) =>
              current
                ? {
                    ...current,
                    name: updated.name,
                    description: updated.description,
                    updated_at: updated.updated_at,
                  }
                : current,
            )
          }
        />
      )}

      {confirmDelete && (
        <ConfirmDialog
          title="删除歌单"
          message={`确定删除歌单《${detail.name}》吗？只会删掉歌单本身，里面的歌曲和 MV 不会被删除。`}
          confirmLabel="删除"
          danger
          busy={deleteBusy}
          onConfirm={() => void handleDeletePlaylist()}
          onCancel={() => setConfirmDelete(false)}
        />
      )}
    </section>
  );
}
