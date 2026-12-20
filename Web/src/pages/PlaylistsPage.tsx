import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { deletePlaylist, listPlaylists } from '../api/playlists';
import type { Playlist } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Cover } from '../components/Cover';
import { Icon } from '../components/Icon';
import { ConfirmDialog } from '../components/Modal';
import { PlaylistFormDialog } from '../components/PlaylistFormDialog';
import { formatRelative } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

const PAGE_SIZE = 20;

/** 歌单列表：卡片 + 新建 / 重命名 / 删除。audience 不能自建歌单（后端 403）。 */
export function PlaylistsPage() {
  const { canUpload } = useAuth();
  const [items, setItems] = useState<Playlist[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<Playlist | null>(null);
  const [deleting, setDeleting] = useState<Playlist | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);

  useEffect(() => {
    document.title = '歌单 · 个人音乐站';
  }, []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    setPage(1);
    listPlaylists(1, PAGE_SIZE)
      .then((data) => {
        if (cancelled) return;
        setItems(data.items);
        setTotal(data.total);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setItems([]);
        setTotal(0);
        setError(getErrorMessage(err, '歌单加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function loadMore() {
    if (loadingMore) return;
    setLoadingMore(true);
    try {
      const next = page + 1;
      const data = await listPlaylists(next, PAGE_SIZE);
      setItems((current) => [...current, ...data.items]);
      setTotal(data.total);
      setPage(next);
    } catch (err) {
      setError(getErrorMessage(err, '加载更多失败'));
    } finally {
      setLoadingMore(false);
    }
  }

  function handleCreated(created: Playlist) {
    setItems((current) => [created, ...current]);
    setTotal((value) => value + 1);
  }

  function handleUpdated(updated: Playlist) {
    setItems((current) => current.map((item) => (item.id === updated.id ? updated : item)));
  }

  async function handleDelete() {
    if (!deleting) return;
    setDeleteBusy(true);
    try {
      await deletePlaylist(deleting.id);
      setItems((current) => current.filter((item) => item.id !== deleting.id));
      setTotal((value) => Math.max(0, value - 1));
      setDeleting(null);
    } catch (err) {
      setError(getErrorMessage(err, '删除失败'));
    } finally {
      setDeleteBusy(false);
    }
  }

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">歌单</h1>
          <p className="page__sub">
            {loading ? '正在加载…' : total > 0 ? `共 ${total} 个歌单` : '还没有歌单'}
          </p>
        </div>
        {canUpload && (
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => setCreating(true)}>
            <Icon name="plus" size={16} /> 新建
          </button>
        )}
      </header>

      {!canUpload && (
        <p className="notice">
          听众账号不能自建歌单，只能播放已分享的内容；被分享的歌单会出现在这里。
        </p>
      )}

      {error && <ErrorBanner message={error} />}

      {loading ? (
        <Loading label="正在加载歌单…" />
      ) : items.length === 0 ? (
        <EmptyState
          title="还没有歌单"
          description={
            canUpload
              ? '新建一个歌单，把喜欢的歌曲和 MV 混在一起，按顺序播放。'
              : '等别人把歌单分享给你后，这里就会出现可播放的内容。'
          }
          action={
            canUpload ? (
              <button type="button" className="btn btn--primary" onClick={() => setCreating(true)}>
                新建歌单
              </button>
            ) : undefined
          }
        />
      ) : (
        <>
          <div className="card-grid card-grid--wide">
            {items.map((playlist) => (
              <article className="playlist-card" key={playlist.id}>
                <Link to={`/playlists/${playlist.id}`} className="playlist-card__main">
                  {/* 自动封面：用歌单最上面那首歌的封面（后端给出 cover_entry_id） */}
                  {playlist.cover_entry_id ? (
                    <Cover
                      entryId={playlist.cover_entry_id}
                      title={playlist.name}
                      size="medium"
                      className="playlist-card__cover"
                    />
                  ) : (
                    <span className="playlist-card__mark" aria-hidden="true">
                      <Icon name="playlist" size={22} />
                    </span>
                  )}
                  <span className="playlist-card__body">
                    <span className="playlist-card__title">{playlist.name}</span>
                    <span className="playlist-card__sub">
                      {playlist.item_count} 个条目
                      {playlist.kind === 'received' ? ' · 收到的分享' : ''}
                    </span>
                    {playlist.description && (
                      <span className="playlist-card__desc">{playlist.description}</span>
                    )}
                    <span className="playlist-card__meta">
                      更新于 {formatRelative(playlist.updated_at)}
                    </span>
                  </span>
                </Link>
                {canUpload && (
                  <div className="playlist-card__actions">
                    <button
                      type="button"
                      className="icon-btn"
                      aria-label={`重命名 ${playlist.name}`}
                      onClick={() => setEditing(playlist)}
                    >
                      <Icon name="edit" size={16} />
                    </button>
                    <button
                      type="button"
                      className="icon-btn icon-btn--danger"
                      aria-label={`删除 ${playlist.name}`}
                      onClick={() => setDeleting(playlist)}
                    >
                      <Icon name="trash" size={16} />
                    </button>
                  </div>
                )}
              </article>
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

      {creating && (
        <PlaylistFormDialog onClose={() => setCreating(false)} onSaved={handleCreated} />
      )}

      {editing && (
        <PlaylistFormDialog
          playlist={editing}
          onClose={() => setEditing(null)}
          onSaved={handleUpdated}
        />
      )}

      {deleting && (
        <ConfirmDialog
          title="删除歌单"
          message={`确定删除歌单《${deleting.name}》吗？只会删掉歌单本身，里面的歌曲和 MV 不会被删除。`}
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
