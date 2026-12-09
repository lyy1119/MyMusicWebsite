import { useState, type FormEvent } from 'react';
import { createPlaylist, updatePlaylist } from '../api/playlists';
import type { Playlist } from '../api/types';
import { getErrorMessage } from '../utils/problem';
import { Modal } from './Modal';

interface PlaylistFormDialogProps {
  /** 传了就是重命名/改描述，不传就是新建 */
  playlist?: Playlist | null;
  onClose: () => void;
  onSaved: (playlist: Playlist) => void;
}

/** 歌单新建 / 重命名共用的弹层。 */
export function PlaylistFormDialog({ playlist, onClose, onSaved }: PlaylistFormDialogProps) {
  const editing = playlist != null;
  const [name, setName] = useState(playlist?.name ?? '');
  const [description, setDescription] = useState(playlist?.description ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const nextName = name.trim();
    if (!nextName) {
      setError('歌单名称不能为空');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const trimmedDescription = description.trim();
      const saved = editing
        ? await updatePlaylist(playlist.id, {
            name: nextName,
            description: trimmedDescription,
          })
        : await createPlaylist({
            name: nextName,
            ...(trimmedDescription ? { description: trimmedDescription } : {}),
          });
      onSaved(saved);
      onClose();
    } catch (err) {
      setError(getErrorMessage(err, editing ? '保存失败' : '创建失败'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      title={editing ? '编辑歌单' : '新建歌单'}
      onClose={onClose}
      busy={busy}
      footer={
        <>
          <button type="button" className="btn btn--ghost" onClick={onClose} disabled={busy}>
            取消
          </button>
          <button type="submit" form="playlist-form" className="btn btn--primary" disabled={busy}>
            {busy ? '保存中…' : editing ? '保存' : '创建'}
          </button>
        </>
      }
    >
      <form className="form" id="playlist-form" onSubmit={handleSubmit}>
        <label className="field">
          <span className="field__label">名称</span>
          <input
            className="input"
            value={name}
            maxLength={100}
            placeholder="例如：深夜循环"
            onChange={(event) => setName(event.target.value)}
            disabled={busy}
            required
          />
        </label>
        <label className="field">
          <span className="field__label">描述（可选）</span>
          <textarea
            className="input input--area"
            rows={3}
            value={description}
            maxLength={500}
            placeholder="这个歌单是什么心情？"
            onChange={(event) => setDescription(event.target.value)}
            disabled={busy}
          />
        </label>
        {error && <p className="form__error">{error}</p>}
      </form>
    </Modal>
  );
}
