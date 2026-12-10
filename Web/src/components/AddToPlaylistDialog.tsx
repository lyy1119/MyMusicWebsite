import { useEffect, useState, type FormEvent } from 'react';
import { addPlaylistItem, createPlaylist, listPlaylists } from '../api/playlists';
import type { MediaEntrySummary, Playlist } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { addToQueue, getSnapshot as getPlayerSnapshot } from '../player';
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

/** 「当前播放列表」不是真歌单，用一个哨兵值占住单选组。 */
const QUEUE_TARGET = '__queue__';

/**
 * 「加入歌单」弹层：选择已有歌单，或顺手新建一个。
 * 最上方还能加进「当前播放列表」（仅本地的临时队列，不入库）。
 * 只看得到自己的歌单（后端只回当前用户拥有的）；audience 不能新建（后端 403）。
 */
export function AddToPlaylistDialog({ entry, onClose, onAdded }: AddToPlaylistDialogProps) {
  const { canUpload } = useAuth();
  // 只在打开瞬间读一次队列长度：播放进度每 250ms 都会推快照，订阅会让弹层跟着重渲染
  const [queueCount] = useState(() => getPlayerSnapshot().queue.length);
  const [playlists, setPlaylists] = useState<Playlist[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  // 多选：可以一次性加入多个歌单（含「当前播放列表」）
  const [selected, setSelected] = useState<string[]>([]);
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
        // 没有自建歌单时默认勾选「当前播放列表」，否则默认勾选第一个歌单
        setSelected([data.items[0]?.id ?? QUEUE_TARGET]);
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

  function toggle(id: string) {
    setSelected((prev) => (prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id]));
  }

  async function handleAdd() {
    if (selected.length === 0 || busy) return;
    setError(null);

    const queuePicked = selected.includes(QUEUE_TARGET);
    const playlistIds = selected.filter((id) => id !== QUEUE_TARGET);

    // 1) 当前播放列表：只改本地队列，不请求后端
    let queueMessage = '';
    if (queuePicked) {
      const ok = addToQueue(entry);
      queueMessage = ok ? `已加入当前歌单，共 ${queueCount + 1} 首` : '这首歌已经在当前歌单里了';
      if (playlistIds.length === 0) {
        setDone(queueMessage);
        window.setTimeout(() => onClose(), 900);
        return;
      }
    }

    // 2) 服务端歌单：逐个加入，分别记录成功/失败
    setBusy(true);
    const added: string[] = [];
    const failed: string[] = [];
    for (const playlistId of playlistIds) {
      try {
        await addPlaylistItem(playlistId, entry.id);
        const target = playlists.find((playlist) => playlist.id === playlistId);
        if (target) {
          added.push(target.name);
          onAdded?.(target);
        }
      } catch (err: unknown) {
        const target = playlists.find((playlist) => playlist.id === playlistId);
        failed.push(target?.name ?? '未知歌单');
        // 409（已在歌单中）不算错误，单独记录
        const message = getErrorMessage(err, '');
        if (!message.includes('已在歌单')) {
          setError(message || '部分歌单加入失败');
        }
      }
    }
    setBusy(false);

    const parts: string[] = [];
    if (queueMessage) parts.push(queueMessage);
    if (added.length > 0) parts.push(`已加入《${added.join('》《')}》`);
    if (failed.length > 0) parts.push(`${failed.join('、')} 已在其中或加入失败`);
    setDone(parts.join('；') || '没有做任何改动');
    window.setTimeout(() => onClose(), 1100);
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
      setSelected([created.id]);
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
            把 <strong>{entry.title}</strong> 加入哪些歌单？可多选。
          </p>

          {loading && <Loading label="正在加载歌单…" />}
          {loadError && <p className="form__error">{loadError}</p>}

          {!loading && !loadError && (
            <ul className="pick-list">
              <li>
                <label
                  className={`pick-row pick-row--queue${selected.includes(QUEUE_TARGET) ? ' is-active' : ''}`}
                >
                  <input
                    type="checkbox"
                    value={QUEUE_TARGET}
                    checked={selected.includes(QUEUE_TARGET)}
                    onChange={() => toggle(QUEUE_TARGET)}
                  />
                  <Icon name="playlist" size={18} className="pick-row__icon" />
                  <span className="pick-row__main">
                    <span className="pick-row__title">当前播放列表（临时）</span>
                    <span className="pick-row__sub">
                      仅本次会话有效 · 队列中已有 {queueCount} 首
                    </span>
                  </span>
                </label>
              </li>
              {playlists.map((playlist) => (
                <li key={playlist.id}>
                  <label className={`pick-row${selected.includes(playlist.id) ? ' is-active' : ''}`}>
                    <input
                      type="checkbox"
                      value={playlist.id}
                      checked={selected.includes(playlist.id)}
                      onChange={() => toggle(playlist.id)}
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
              disabled={busy || selected.length === 0}
            >
              {busy ? '加入中…' : `加入${selected.length > 1 ? ` ${selected.length} 个` : ''}`}
            </button>
          </div>
        </>
      )}
    </Modal>
  );
}
