import { useEffect, useMemo, useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { getEntry, listEntries, regenerateCover, updateEntry } from '../api/entries';
import { listLyrics } from '../api/lyrics';
import { CoverPickerDialog } from './CoverPickerDialog';
import { uploadDirect } from '../api/upload';
import type {
  EntryKind,
  Lyric,
  MediaEntry,
  MediaEntrySummary,
  UpdateEntryPayload,
  Visibility,
} from '../api/types';
import { useAuth } from '../auth/useAuth';
import { coverUrl } from '../utils/media';
import { getErrorMessage } from '../utils/problem';
import { Loading } from './Feedback';
import { Modal } from './Modal';

/** 占位值：条目挂着歌词文件，但歌词库里的记录已被删除 */
const ORPHAN_LYRIC = '__orphan__';

const LYRIC_VISIBILITY_LABELS: Record<string, string> = {
  private: '仅自己',
  public: '公开',
};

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

/**
 * 条目编辑弹层：文本元数据 + 可见性 + 歌词库挂载 + 歌曲/MV 关联。
 * 只提交后端支持的字段；歌词/关联只在改动时提交（空串表示解除）。
 */
export function EntryEditDialog({ entry, onClose, onSaved }: EntryEditDialogProps) {
  const { me } = useAuth();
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

  // 歌词库 / 关联条目：下拉选项
  const [lyricOptions, setLyricOptions] = useState<Lyric[]>([]);
  const [linkOptions, setLinkOptions] = useState<MediaEntrySummary[]>([]);
  const [optionsLoading, setOptionsLoading] = useState(true);
  const [optionsError, setOptionsError] = useState<string | null>(null);
  // 当前已挂的歌词 / 关联条目
  const [currentLyric, setCurrentLyric] = useState<Lyric | null>(null);
  const [lyricsId, setLyricsId] = useState('');
  const [linkedId, setLinkedId] = useState('');
  // 封面：新上传的图片文件 id / 是否已要求移除 / 预览地址（本地 blob 或现有封面）
  const [coverFileId, setCoverFileId] = useState<string | null>(null);
  const [coverRemoved, setCoverRemoved] = useState(false);
  const [coverPreview, setCoverPreview] = useState<string | null>(null);
  const [coverBusy, setCoverBusy] = useState(false);
  const [coverFromEntryId, setCoverFromEntryId] = useState<string | null>(null);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [regenerating, setRegenerating] = useState(false);
  const initialLyricsRef = useRef('');
  const initialLinkedRef = useRef('');
  const initialCoverRef = useRef(false);

  /** 关联条目的类型：歌曲配 MV，MV 配歌曲。 */
  const linkKind: EntryKind = entry.kind === 'mv' ? 'song' : 'mv';
  /** 关联候选取条目归属者（自己）；管理员编辑他人条目时取对方，避免下拉为空。 */
  const ownerForOptions = entry.owner_id || me?.id || '';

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
        const lyric = detail.lyrics ?? null;
        setCurrentLyric(lyric);
        // 有 lyrics_file_id 却没有歌词库记录时，标记为「已挂载（不在歌词库）」，
        // 否则初始值会被当成「本来就没挂」，用户选「不挂歌词」不会提交任何改动。
        const initialLyricValue = lyric?.id ?? (detail.lyrics_file_id ? ORPHAN_LYRIC : '');
        setLyricsId(initialLyricValue);
        initialLyricsRef.current = initialLyricValue;
        const linked = (detail.kind === 'song' ? detail.linked_mv_id : detail.linked_audio_id) ?? '';
        setLinkedId(linked);
        initialLinkedRef.current = linked;
        const hasCover = detail.relations.some((relation) => relation.role === 'cover_large');
        setCoverRemoved(false);
        setCoverFileId(null);
        setCoverPreview(hasCover ? coverUrl(detail.id) : null);
        initialCoverRef.current = hasCover;
        setCoverFromEntryId(null);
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

  // 歌词库 + 可关联条目：进弹层就并行拉，失败只提示不阻塞其余字段
  useEffect(() => {
    let cancelled = false;
    setOptionsLoading(true);
    setOptionsError(null);
    Promise.all([
      listLyrics({ page: 1, page_size: 100 }),
      listEntries({ page: 1, page_size: 100, kind: linkKind, owner_id: ownerForOptions }),
    ])
      .then(([lyricsPage, entriesPage]) => {
        if (cancelled) return;
        setLyricOptions(lyricsPage.items);
        setLinkOptions(entriesPage.items.filter((item) => item.id !== entry.id));
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLyricOptions([]);
        setLinkOptions([]);
        setOptionsError(getErrorMessage(err, '歌词与关联条目加载失败'));
      })
      .finally(() => {
        if (!cancelled) setOptionsLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [entry.id, linkKind, ownerForOptions]);

  /** 当前挂着的歌词若不在候选里（例如别人转公开的），补进下拉才能显示与保留。 */
  const hasVideo = entry.kind === 'mv';

  const lyricChoices = useMemo(() => {
    if (!currentLyric) return lyricOptions;
    if (lyricOptions.some((lyric) => lyric.id === currentLyric.id)) return lyricOptions;
    return [currentLyric, ...lyricOptions];
  }, [lyricOptions, currentLyric]);

  async function handleCoverPicked(event: ChangeEvent<HTMLInputElement>) {
    const picked = event.target.files?.[0];
    event.target.value = '';
    if (!picked || coverBusy) return;
    if (!picked.type.startsWith('image/')) {
      setError('请选择图片文件（jpg / png / webp）');
      return;
    }
    setCoverBusy(true);
    setError(null);
    try {
      const fileRef = await uploadDirect(picked).promise;
      setCoverFileId(fileRef.id);
      setCoverRemoved(false);
      setCoverPreview(URL.createObjectURL(picked));
    } catch (err: unknown) {
      setError(getErrorMessage(err, '封面上传失败'));
    } finally {
      setCoverBusy(false);
    }
  }

  async function handleRegenerate() {
    if (regenerating) return;
    setRegenerating(true);
    setError(null);
    try {
      await regenerateCover(entry.id);
      setCoverFileId(null);
      setCoverFromEntryId(null);
      setCoverRemoved(false);
      // 加时间戳避免浏览器缓存旧图
      setCoverPreview(`${coverUrl(entry.id)}?v=${Date.now()}`);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '生成封面失败'));
    } finally {
      setRegenerating(false);
    }
  }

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
    // 歌词 / 关联条目只在改动时提交；空串表示解除
    if (lyricsId !== initialLyricsRef.current) payload.lyrics_id = lyricsId;
    if (linkedId !== initialLinkedRef.current) payload.linked_entry_id = linkedId;
    if (coverFromEntryId) payload.cover_from_entry_id = coverFromEntryId;
    else if (coverFileId) payload.cover_file_id = coverFileId;
    else if (coverRemoved && initialCoverRef.current) payload.cover_file_id = '';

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

          <div className="field">
            <span className="field__label">封面</span>
            <div className="cover-edit">
              <div className="cover-edit__preview">
                {coverPreview ? (
                  <img src={coverPreview} alt="封面预览" />
                ) : (
                  <span className="cover-edit__placeholder">无封面</span>
                )}
              </div>
              <div className="cover-edit__actions">
                <label className={`btn btn--ghost btn--sm${coverBusy ? ' is-busy' : ''}`}>
                  {coverBusy ? '上传中…' : '更换封面'}
                  <input
                    type="file"
                    accept="image/*"
                    hidden
                    onChange={(event) => void handleCoverPicked(event)}
                    disabled={coverBusy || saving}
                  />
                </label>
                <button
                  type="button"
                  className="link-btn"
                  onClick={() => setPickerOpen(true)}
                  disabled={saving}
                >
                  从其他作品选择
                </button>
                {hasVideo && (
                  <button
                    type="button"
                    className="link-btn"
                    onClick={() => void handleRegenerate()}
                    disabled={saving || regenerating}
                  >
                    {regenerating ? '生成中…' : '用视频首帧重新生成'}
                  </button>
                )}
                {coverPreview && (
                  <button
                    type="button"
                    className="link-btn"
                    onClick={() => {
                      setCoverFileId(null);
                      setCoverFromEntryId(null);
                      setCoverPreview(null);
                      setCoverRemoved(true);
                    }}
                    disabled={saving}
                  >
                    移除封面
                  </button>
                )}
              </div>
            </div>
            <span className="field__hint">MV 默认用视频首帧自动生成 1:1 封面，可在这里替换</span>
          </div>

          <div className="field__grid">
            <label className="field">
              <span className="field__label">歌词</span>
              <select
                className="select select--block"
                value={lyricsId}
                onChange={(event) => setLyricsId(event.target.value)}
                disabled={saving || optionsLoading}
              >
                <option value="">不挂歌词</option>
                {lyricsId === ORPHAN_LYRIC && (
                  <option value={ORPHAN_LYRIC}>已挂载（不在歌词库）</option>
                )}
                {lyricChoices.map((lyric) => (
                  <option key={lyric.id} value={lyric.id}>
                    {lyric.name} · {LYRIC_VISIBILITY_LABELS[lyric.visibility] ?? lyric.visibility}
                  </option>
                ))}
              </select>
            </label>
            <label className="field">
              <span className="field__label">
                {entry.kind === 'song' ? '关联 MV' : '关联歌曲'}
              </span>
              <select
                className="select select--block"
                value={linkedId}
                onChange={(event) => setLinkedId(event.target.value)}
                disabled={saving || optionsLoading}
              >
                <option value="">不关联</option>
                {linkOptions.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.title}
                    {item.artist ? ` · ${item.artist}` : ''}
                  </option>
                ))}
                {linkedId !== '' && !linkOptions.some((item) => item.id === linkedId) && (
                  <option value={linkedId}>当前关联（不在候选中）</option>
                )}
              </select>
            </label>
          </div>

          <p className="field__hint">
            歌词来自「我的 · 歌词库」；关联用于把歌曲和它的 MV 互相挂起来。
            {optionsLoading ? ' 正在加载候选…' : ''}
          </p>
          {optionsError && <p className="form__error">{optionsError}</p>}

          {error && <p className="form__error">{error}</p>}
        </form>
      )}

      {pickerOpen && (
        <CoverPickerDialog
          excludeId={entry.id}
          onClose={() => setPickerOpen(false)}
          onPick={(picked) => {
            setCoverFromEntryId(picked.id);
            setCoverFileId(null);
            setCoverRemoved(false);
            setCoverPreview(`/api/media/entries/${encodeURIComponent(picked.id)}/cover?size=large`);
            setPickerOpen(false);
          }}
        />
      )}
    </Modal>
  );
}
