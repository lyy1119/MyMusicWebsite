import { useEffect, useState, type FormEvent } from 'react';
import { addPlaylistItem, createPlaylist, listPlaylists } from '../api/playlists';
import type { MediaEntrySummary, Playlist } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { getErrorMessage } from '../utils/problem';
import { Loading } from './Feedback';
import { Icon } from './Icon';
import { Modal } from './Modal';

interface AddToPlaylistDialogProps {
  entry: MediaEntrySummary;
  onClose: () => void;
  onAdded?: (playlist: Playlist) => void;
}

const PAGE_SIZE = 50;

/**
 * 「加入歌单」弹层：选择已有歌单，或顺手新建一个。
 * 只看得到自己的歌单（后端只回当前用户拥有的）；audience 不能新建（后端 403）。
 */
export function AddToPlaylistDialog({ entry, onClose, onAdded }: AddToPlaylistDialogProps) {
  const { canUpload } = useAuth();
  const [playlists, setPlaylists] = useState<Playlist[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string>('');
  const [newName, setNewName] = useState('');
  const [showCreate, setShowCreate] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    listPlaylists(1, PAGE_SIZE)
      .then((data) => {
        if (cancelled) return;
        setPlaylists(data.items);
        setSelectedId(data.items[0]?.id ?? '');
        // 一个歌单都没有时直接把“新建”区域摊开
        if (data.items.length === 0) setShowCreate(true);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLoadError(getErrorMessage(err, '歌单加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function handleAdd() {
    if (!selectedId || busy) return;
    setError(null);
    setBusy(true);
    try {
      await addPlaylistItem(selectedId, entry.id);
      const target = playlists.find((playlist) => playlist.id === selectedId);
      setDone(`已加入《${target?.name ?? '歌单'}》`);
      if (target) onAdded?.(target);
      // 让用户看清提示再关
      window.setTimeout(() => onClose(), 700);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '加入失败'));
    } finally {
      setBusy(false);
    }
  }

  async function handleCreateAndAdd(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const name = newName.trim();
    if (!name) {
      setError('歌单名称不能为空');
      return;
    }
    setError(null);
    setBusy(true);
    try {
      const created = await createPlaylist({ name });
      await addPlaylistItem(created.id, entry.id);
      setDone(`已新建《${created.name}》并加入`);
      onAdded?.(created);
      window.setTimeout(() => onClose(), 700);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '新建歌单失败'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal title="加入歌单" onClose={onClose} busy={busy}>
      {done ? (
        <p className="form__notice">{done}</p>
      ) : (
        <>
          <p className="modal__text">
            把 <strong>{entry.title}</strong> 加入哪个歌单？
          </p>

          {loading && <Loading label="正在加载歌单…" />}
          {loadError && <p className="form__error">{loadError}</p>}

          {!loading && !loadError && playlists.length > 0 && (
            <ul className="pick-list">
              {playlists.map((playlist) => (
                <li key={playlist.id}>
                  <label className={`pick-row${selectedId === playlist.id ? ' is-active' : ''}`}>
                    <input
                      type="radio"
                      name="playlist"
                      value={playlist.id}
                      checked={selectedId === playlist.id}
                      onChange={() => setSelectedId(playlist.id)}
                    />
                    <span className="pick-row__main">
                      <span className="pick-row__title">{playlist.name}</span>
                      <span className="pick-row__sub">
                        {playlist.item_count} 个条目
                        {playlist.description ? ` · ${playlist.description}` : ''}
                      </span>
                    </span>
                  </label>
                </li>
              ))}
            </ul>
          )}

          {!loading && !loadError && playlists.length === 0 && !showCreate && (
            <p className="modal__text">你还没有歌单。</p>
          )}

          {canUpload && (
            <div className="modal__section">
              {showCreate ? (
                <form className="form" onSubmit={handleCreateAndAdd}>
                  <label className="field">
                    <span className="field__label">新建歌单</span>
                    <input
                      className="input"
                      value={newName}
                      maxLength={100}
                      placeholder="歌单名称"
                      onChange={(event) => setNewName(event.target.value)}
                      disabled={busy}
                    />
                  </label>
                  <div className="panel__actions">
                    <button type="submit" className="btn btn--ghost btn--sm" disabled={busy}>
                      新建并加入
                    </button>
                    {playlists.length > 0 && (
                      <button
                        type="button"
                        className="link-btn"
                        onClick={() => setShowCreate(false)}
                        disabled={busy}
                      >
                        取消新建
                      </button>
                    )}
                  </div>
                </form>
              ) : (
                <button type="button" className="link-btn" onClick={() => setShowCreate(true)}>
                  <Icon name="plus" size={15} /> 新建歌单
                </button>
              )}
            </div>
          )}

          {error && <p className="form__error">{error}</p>}

          <div className="modal__foot modal__foot--inline">
            <button type="button" className="btn btn--ghost" onClick={onClose} disabled={busy}>
              关闭
            </button>
            <button
              type="button"
              className="btn btn--primary"
              onClick={() => void handleAdd()}
              disabled={busy || !selectedId}
            >
              {busy ? '加入中…' : '加入'}
            </button>
          </div>
        </>
      )}
    </Modal>
  );
}
