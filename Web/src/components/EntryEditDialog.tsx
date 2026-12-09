import { useEffect, useState, type FormEvent } from 'react';
import { getEntry, updateEntry } from '../api/entries';
import type { MediaEntry, MediaEntrySummary, UpdateEntryPayload, Visibility } from '../api/types';
import { getErrorMessage } from '../utils/problem';
import { Loading } from './Feedback';
import { Modal } from './Modal';

const VISIBILITY_OPTIONS: { value: Visibility; label: string; hint: string }[] = [
  { value: 'private', label: '仅自己', hint: '只有你自己能看到' },
  { value: 'shared', label: '共享', hint: '管理员和你分享的对象可见' },
  { value: 'global', label: '全站', hint: '所有登录用户都可见' },
];

interface EntryEditDialogProps {
  entry: MediaEntrySummary;
  onClose: () => void;
  onSaved: (entry: MediaEntry) => void;
}

/** 「我的条目」编辑弹层：文本元数据 + 可见性；只提交后端支持的字段。 */
export function EntryEditDialog({ entry, onClose, onSaved }: EntryEditDialogProps) {
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [title, setTitle] = useState('');
  const [artist, setArtist] = useState('');
  const [album, setAlbum] = useState('');
  const [genre, setGenre] = useState('');
  const [year, setYear] = useState('');
  const [trackNo, setTrackNo] = useState('');
  const [description, setDescription] = useState('');
  const [visibility, setVisibility] = useState<Visibility>('private');

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    getEntry(entry.id)
      .then((detail) => {
        if (cancelled) return;
        setTitle(detail.title);
        setArtist(detail.artist ?? '');
        setAlbum(detail.album ?? '');
        setGenre(detail.genre ?? '');
        setYear(detail.release_year ? String(detail.release_year) : '');
        setTrackNo(detail.track_no ? String(detail.track_no) : '');
        setDescription(detail.description ?? '');
        setVisibility(detail.visibility);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLoadError(getErrorMessage(err, '条目加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [entry.id]);

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (saving) return;
    const nextTitle = title.trim();
    if (!nextTitle) {
      setError('标题不能为空');
      return;
    }
    const payload: UpdateEntryPayload = {
      title: nextTitle,
      artist: artist.trim(),
      album: album.trim(),
      genre: genre.trim(),
      description: description.trim(),
      visibility,
    };
    const yearValue = Number.parseInt(year, 10);
    if (Number.isFinite(yearValue) && yearValue > 0) payload.release_year = yearValue;
    else if (year.trim() === '') payload.release_year = 0;
    const trackValue = Number.parseInt(trackNo, 10);
    if (Number.isFinite(trackValue) && trackValue > 0) payload.track_no = trackValue;
    else if (trackNo.trim() === '') payload.track_no = 0;

    setSaving(true);
    setError(null);
    try {
      const updated = await updateEntry(entry.id, payload);
      onSaved(updated);
      onClose();
    } catch (err) {
      setError(getErrorMessage(err, '保存失败'));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal
      title="编辑条目"
      onClose={onClose}
      busy={saving}
      footer={
        <>
          <button type="button" className="btn btn--ghost" onClick={onClose} disabled={saving}>
            取消
          </button>
          <button
            type="submit"
            form="entry-edit-form"
            className="btn btn--primary"
            disabled={saving || loading || loadError != null}
          >
            {saving ? '保存中…' : '保存'}
          </button>
        </>
      }
    >
      {loading ? (
        <Loading label="正在读取条目…" />
      ) : loadError ? (
        <p className="form__error">{loadError}</p>
      ) : (
        <form className="form" id="entry-edit-form" onSubmit={handleSubmit}>
          <label className="field">
            <span className="field__label">标题</span>
            <input
              className="input"
              value={title}
              maxLength={200}
              onChange={(event) => setTitle(event.target.value)}
              disabled={saving}
              required
            />
          </label>

          <div className="field__grid">
            <label className="field">
              <span className="field__label">艺术家</span>
              <input
                className="input"
                value={artist}
                maxLength={120}
                onChange={(event) => setArtist(event.target.value)}
                disabled={saving}
              />
            </label>
            <label className="field">
              <span className="field__label">专辑</span>
              <input
                className="input"
                value={album}
                maxLength={120}
                onChange={(event) => setAlbum(event.target.value)}
                disabled={saving}
              />
            </label>
          </div>

          <div className="field__grid">
            <label className="field">
              <span className="field__label">流派</span>
              <input
                className="input"
                value={genre}
                maxLength={60}
                onChange={(event) => setGenre(event.target.value)}
                disabled={saving}
              />
            </label>
            <div className="field__grid field__grid--pair">
              <label className="field">
                <span className="field__label">年份</span>
                <input
                  className="input"
                  type="number"
                  inputMode="numeric"
                  min={0}
                  max={3000}
                  value={year}
                  onChange={(event) => setYear(event.target.value)}
                  disabled={saving}
                />
              </label>
              <label className="field">
                <span className="field__label">曲目号</span>
                <input
                  className="input"
                  type="number"
                  inputMode="numeric"
                  min={0}
                  max={999}
                  value={trackNo}
                  onChange={(event) => setTrackNo(event.target.value)}
                  disabled={saving}
                />
              </label>
            </div>
          </div>

          <label className="field">
            <span className="field__label">简介</span>
            <textarea
              className="input input--area"
              rows={3}
              value={description}
              maxLength={2000}
              onChange={(event) => setDescription(event.target.value)}
              disabled={saving}
            />
          </label>

          <label className="field">
            <span className="field__label">可见性</span>
            <select
              className="select select--block"
              value={visibility}
              onChange={(event) => setVisibility(event.target.value as Visibility)}
              disabled={saving}
            >
              {VISIBILITY_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label} · {option.hint}
                </option>
              ))}
            </select>
          </label>

          {error && <p className="form__error">{error}</p>}
        </form>
      )}
    </Modal>
  );
}
