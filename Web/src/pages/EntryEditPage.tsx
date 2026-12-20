import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import {
  extractCover,
  extractMeta,
  getEntry,
  linkEntryMv,
  listEntries,
  regenerateCover,
  replaceSource,
  retranscodeEntry,
  unlinkEntryMv,
  updateEntry,
} from '../api/entries';
import { listLyrics } from '../api/lyrics';
import type { LinkedMVSummary, Lyric, MediaEntry, MediaEntrySummary, Visibility } from '../api/types';
import { kindHint, shouldUseTus, uploadDirect, uploadWithTus } from '../api/upload';
import { useAuth } from '../auth/useAuth';
import { Cover } from '../components/Cover';
import { CoverPickerDialog } from '../components/CoverPickerDialog';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { SearchSelect, type SearchSelectOption } from '../components/SearchSelect';
import { coverUrl } from '../utils/media';
import { useGoBack } from '../utils/navigation';
import { getErrorMessage } from '../utils/problem';
import {
  AUDIO_QUALITY_LABELS,
  AUDIO_QUALITY_ORDER,
  VIDEO_QUALITY_LABELS,
  VIDEO_QUALITY_ORDER,
} from '../utils/qualities';

// 默认公开共享；可改为仅登录用户可见 / 仅自己可见
const VISIBILITY_OPTIONS: { value: Visibility; label: string; hint: string }[] = [
  { value: 'global', label: '公开共享', hint: '所有人可见' },
  { value: 'shared', label: '仅用户', hint: '登录用户可见' },
  { value: 'private', label: '私人', hint: '只有自己可见' },
];

/**
 * 编辑条目的独立页面（替代原先的弹窗），空间更充裕：
 * 基础信息、封面、歌词、MV/歌曲关联、以及重新转码等维护操作。
 */
export function EntryEditPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const goBack = useGoBack(id ? `/entry/${id}` : '/mine');
  const { me } = useAuth();

  const [entry, setEntry] = useState<MediaEntry | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [title, setTitle] = useState('');
  const [artist, setArtist] = useState('');
  const [album, setAlbum] = useState('');
  const [genre, setGenre] = useState('');
  const [year, setYear] = useState('');
  const [trackNo, setTrackNo] = useState('');
  const [description, setDescription] = useState('');
  const [visibility, setVisibility] = useState<Visibility>('private');

  // 封面
  const [coverPreview, setCoverPreview] = useState<string | null>(null);
  const [coverFileId, setCoverFileId] = useState<string | null>(null);
  const [coverFromEntryId, setCoverFromEntryId] = useState<string | null>(null);
  const [coverRemoved, setCoverRemoved] = useState(false);
  const [coverBusy, setCoverBusy] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const initialHasCoverRef = useState({ has: false })[0];

  // 歌词
  const [lyricsId, setLyricsId] = useState('');
  const [initialLyricsId, setInitialLyricsId] = useState<string | null>(null);
  /** 允许播放的画质（null 表示不限制） */
  const [allowedAudio, setAllowedAudio] = useState<string[] | null>(null);
  const [allowedVideo, setAllowedVideo] = useState<string[] | null>(null);
  const [lyricOptions, setLyricOptions] = useState<Lyric[]>([]);
  const [lyricQuery, setLyricQuery] = useState('');

  // 单歌曲多 MV：挂载列表
  const [linkedMvs, setLinkedMvs] = useState<LinkedMVSummary[]>([]);
  const [mvBusy, setMvBusy] = useState<string | null>(null);

  // 关联条目（MV → 歌曲；歌曲的 MV 走挂载列表）
  const [linkedId, setLinkedId] = useState('');
  const [initialLinkedId, setInitialLinkedId] = useState<string | null>(null);
  const [linkOptions, setLinkOptions] = useState<MediaEntrySummary[]>([]);
  const [linkQuery, setLinkQuery] = useState('');

  const [saving, setSaving] = useState(false);
  const [regenerating, setRegenerating] = useState(false);
  const [coverRegenerating, setCoverRegenerating] = useState(false);
  const [coverExtracting, setCoverExtracting] = useState(false);
  const [metaExtracting, setMetaExtracting] = useState(false);
  const [sourceBusy, setSourceBusy] = useState(false);
  const [sourcePercent, setSourcePercent] = useState(0);
  const sourceInputRef = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    getEntry(id)
      .then((data) => {
        if (cancelled) return;
        setEntry(data);
        setTitle(data.title);
        setArtist(data.artist ?? '');
        setAlbum(data.album ?? '');
        setGenre(data.genre ?? '');
        setYear(data.release_year ? String(data.release_year) : '');
        setTrackNo(data.track_no ? String(data.track_no) : '');
        setDescription(data.description ?? '');
        setVisibility(data.visibility);
        const hasCover = data.relations.some((relation) => relation.role === 'cover_large');
        initialHasCoverRef.has = hasCover;
        setCoverPreview(hasCover ? coverUrl(data.id) : null);
        setCoverFileId(null);
        setCoverFromEntryId(null);
        setCoverRemoved(false);
        const lyricId = data.lyrics?.id ?? '';
        setLyricsId(lyricId);
        setInitialLyricsId(lyricId);
        const linked = (data.kind === 'song' ? data.linked_mv_id : data.linked_audio_id) ?? '';
        setLinkedId(linked);
        setInitialLinkedId(linked);
        setLinkedMvs(data.linked_mvs ?? []);
        setAllowedAudio(data.allowed_qualities?.audio ?? null);
        setAllowedVideo(data.allowed_qualities?.video ?? null);
        document.title = `编辑《${data.title}》 · 个人音乐站`;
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
  }, [id]);

  // 歌词候选（服务端搜索，最多 100 条）
  useEffect(() => {
    let cancelled = false;
    listLyrics({ page: 1, page_size: 100, q: lyricQuery.trim() || undefined })
      .then((page) => {
        if (!cancelled) setLyricOptions(page.items);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [lyricQuery]);

  // 关联候选：歌曲找 MV，MV 找歌曲；限定为条目归属者可见范围
  const linkKind = entry?.kind === 'song' ? 'mv' : 'song';
  useEffect(() => {
    if (!entry) return;
    let cancelled = false;
    listEntries({
      page: 1,
      page_size: 100,
      kind: linkKind,
      owner_id: entry.owner_id,
      q: linkQuery.trim() || undefined,
    })
      .then((page) => {
        if (!cancelled) setLinkOptions(page.items);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [entry, linkKind, linkQuery]);

  // 该条目实际拥有的画质（只有存在的档位才需要勾选）
  const availableAudio = useMemo(() => {
    if (!entry) return [] as string[];
    const set = new Set<string>();
    for (const rel of entry.relations ?? []) {
      if (rel.role !== 'audio') continue;
      set.add(rel.quality ?? 'hires');
    }
    // 原声（original）是虚拟档位：有源音频文件就存在
    if ((entry.qualities ?? []).includes('original')) set.add('original');
    return AUDIO_QUALITY_ORDER.filter((q) => set.has(q)) as string[];
  }, [entry]);
  const availableVideo = useMemo(() => {
    if (!entry) return [] as string[];
    const set = new Set<string>();
    for (const rel of entry.relations ?? []) {
      if (rel.role === 'video_web_low') set.add('fluent');
      if (rel.role === 'video_web_720') set.add('medium');
      if (rel.role === 'video_web') set.add('high');
      if (rel.role === 'video') set.add('original');
    }
    return VIDEO_QUALITY_ORDER.filter((q) => set.has(q)) as string[];
  }, [entry]);

  const isAllowed = (kind: 'audio' | 'video', quality: string): boolean => {
    const list = kind === 'audio' ? allowedAudio : allowedVideo;
    return list === null || list.includes(quality);
  };

  const toggleQuality = (kind: 'audio' | 'video', quality: string, available: string[]) => {
    const current = kind === 'audio' ? allowedAudio : allowedVideo;
    // null 表示当前全允许：展开成完整列表再取消勾选
    const base = current ?? available;
    const next = base.includes(quality)
      ? base.filter((q) => q !== quality)
      : [...base, quality];
    if (next.length === 0) {
      setError('至少要保留一个可播放画质，否则该作品无法播放');
      return;
    }
    setError(null);
    if (kind === 'audio') setAllowedAudio(next);
    else setAllowedVideo(next);
  };

  const lyricChoices: SearchSelectOption[] = useMemo(() => {
    const options = lyricOptions.map((lyric) => ({
      value: lyric.id,
      label: lyric.name,
      hint: lyric.visibility === 'public' ? '公开' : '仅自己',
    }));
    // 当前挂的歌词不在搜索结果里时保留一项，避免看起来像被清空
    if (lyricsId && !options.some((option) => option.value === lyricsId) && entry?.lyrics) {
      options.unshift({
        value: entry.lyrics.id,
        label: entry.lyrics.name,
        hint: entry.lyrics.visibility === 'public' ? '公开' : '仅自己',
      });
    }
    return options;
  }, [lyricOptions, lyricsId, entry]);

  const linkChoices: SearchSelectOption[] = useMemo(() => {
    const linkedSet = new Set(linkedMvs.map((mv) => mv.id));
    const options = linkOptions
      .filter((item) => (entry?.kind === 'song' ? !linkedSet.has(item.id) : true))
      .map((item) => ({
        value: item.id,
        label: item.title,
        hint: item.artist ?? undefined,
      }));
    if (linkedId && !options.some((option) => option.value === linkedId)) {
      options.unshift({ value: linkedId, label: '当前关联', hint: '不在候选中' });
    }
    return options;
  }, [linkOptions, linkedId, linkedMvs, entry]);

  // 挂载 / 解除挂载 MV（立即生效，不依赖「保存」）
  async function handleLinkMv(mvId: string) {
    if (!entry || !mvId || mvBusy) return;
    setMvBusy(mvId);
    setError(null);
    try {
      const updated = await linkEntryMv(entry.id, mvId);
      setLinkedMvs(updated.linked_mvs ?? []);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '挂载 MV 失败'));
    } finally {
      setMvBusy(null);
    }
  }

  async function handleUnlinkMv(mvId: string) {
    if (!entry || !mvId || mvBusy) return;
    setMvBusy(mvId);
    setError(null);
    try {
      const updated = await unlinkEntryMv(entry.id, mvId);
      setLinkedMvs(updated.linked_mvs ?? []);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '解除挂载失败'));
    } finally {
      setMvBusy(null);
    }
  }

  const canEdit = entry != null && (me?.id === entry.owner_id || me?.role === 'admin');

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
      setCoverFromEntryId(null);
      setCoverRemoved(false);
      setCoverPreview(URL.createObjectURL(picked));
    } catch (err: unknown) {
      setError(getErrorMessage(err, '封面上传失败'));
    } finally {
      setCoverBusy(false);
    }
  }

  const handleRegenerateCover = useCallback(async () => {
    if (!entry || coverRegenerating) return;
    setCoverRegenerating(true);
    setError(null);
    try {
      await regenerateCover(entry.id);
      setCoverFileId(null);
      setCoverFromEntryId(null);
      setCoverRemoved(false);
      setCoverPreview(`${coverUrl(entry.id)}?v=${Date.now()}`);
      setNotice('已用视频首帧重新生成封面');
    } catch (err: unknown) {
      setError(getErrorMessage(err, '生成封面失败'));
    } finally {
      setCoverRegenerating(false);
    }
  }, [entry, coverRegenerating]);

  const handleRetranscode = useCallback(async () => {
    if (!entry || regenerating) return;
    setRegenerating(true);
    setError(null);
    try {
      const res = await retranscodeEntry(entry.id);
      setNotice(`已排队 ${res.queued} 个转码任务，稍后刷新即可看到新产物`);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '触发转码失败'));
    } finally {
      setRegenerating(false);
    }
  }, [entry, regenerating]);

  /** 从源文件提取封面（音频内嵌封面 / MV 视频首帧） */
  const handleExtractCover = useCallback(async () => {
    if (!entry || coverExtracting) return;
    setCoverExtracting(true);
    setError(null);
    try {
      await extractCover(entry.id);
      setCoverFileId(null);
      setCoverFromEntryId(null);
      setCoverRemoved(false);
      setCoverPreview(`${coverUrl(entry.id)}?v=${Date.now()}`);
      setNotice('已从源文件提取封面');
    } catch (err: unknown) {
      setError(getErrorMessage(err, '提取封面失败'));
    } finally {
      setCoverExtracting(false);
    }
  }, [entry, coverExtracting]);

  /** 从源文件重新读取标签并更新表单 */
  const handleExtractMeta = useCallback(async () => {
    if (!entry || metaExtracting) return;
    setMetaExtracting(true);
    setError(null);
    try {
      const updated = await extractMeta(entry.id);
      setEntry(updated);
      setTitle(updated.title);
      setArtist(updated.artist ?? '');
      setAlbum(updated.album ?? '');
      setGenre(updated.genre ?? '');
      setYear(updated.release_year ? String(updated.release_year) : '');
      setTrackNo(updated.track_no ? String(updated.track_no) : '');
      setNotice('已从源文件重新提取 meta 信息');
    } catch (err: unknown) {
      setError(getErrorMessage(err, '提取 meta 失败'));
    } finally {
      setMetaExtracting(false);
    }
  }, [entry, metaExtracting]);

  /** 换源：上传新文件并替换条目的源文件（不触发自动转码） */
  async function handleSourcePicked(event: ChangeEvent<HTMLInputElement>) {
    const picked = event.target.files?.[0];
    event.target.value = '';
    if (!picked || sourceBusy || !entry) return;
    const wanted = entry.kind === 'mv' ? 'video' : 'audio';
    const hint = kindHint(picked);
    if (hint && hint !== wanted) {
      setError(entry.kind === 'mv' ? '请选择视频文件' : '请选择音频文件');
      return;
    }
    setSourceBusy(true);
    setSourcePercent(0);
    setNotice(null);
    setError(null);
    try {
      const onProgress = (p: { percent: number }) => setSourcePercent(p.percent);
      const handle = shouldUseTus(picked)
        ? uploadWithTus(picked, onProgress)
        : uploadDirect(picked, onProgress);
      const ref = await handle.promise;
      const updated = await replaceSource(entry.id, ref.id);
      setEntry(updated);
      setNotice(
        `已替换源文件：${picked.name}（标记为原声）。旧的转码产物保留；换源后不会自动转码，需要时请手动重新转码。`,
      );
    } catch (err: unknown) {
      setError(getErrorMessage(err, '换源失败'));
    } finally {
      setSourceBusy(false);
      setSourcePercent(0);
    }
  }

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (!entry || saving) return;
    const nextTitle = title.trim();
    if (!nextTitle) {
      setError('标题不能为空');
      return;
    }

    const payload = {
      title: nextTitle,
      artist: artist.trim(),
      album: album.trim(),
      genre: genre.trim(),
      description: description.trim(),
      visibility,
    } as Parameters<typeof updateEntry>[1];

    const yearValue = Number.parseInt(year, 10);
    if (Number.isFinite(yearValue) && yearValue > 0) payload.release_year = yearValue;
    else if (year.trim() === '') payload.release_year = 0;
    const trackValue = Number.parseInt(trackNo, 10);
    if (Number.isFinite(trackValue) && trackValue > 0) payload.track_no = trackValue;
    else if (trackNo.trim() === '') payload.track_no = 0;

    // 画质白名单：全选时视为「不限制」（发送空对象清除），否则只提交勾选的档位
    const allAudio = availableAudio.every((q) => isAllowed('audio', q));
    const allVideo = availableVideo.every((q) => isAllowed('video', q));
    if (allAudio && allVideo) {
      payload.allowed_qualities = {};
    } else {
      payload.allowed_qualities = {
        ...(availableAudio.length > 0 && !allAudio
          ? { audio: availableAudio.filter((q) => isAllowed('audio', q)) }
          : {}),
        ...(availableVideo.length > 0 && !allVideo
          ? { video: availableVideo.filter((q) => isAllowed('video', q)) }
          : {}),
      };
    }

    if (lyricsId !== (initialLyricsId ?? '')) payload.lyrics_id = lyricsId;
    // 歌曲的 MV 挂载走独立接口（立即生效）；MV 的「所属歌曲」仍随表单保存
    if (entry.kind === 'mv' && linkedId !== (initialLinkedId ?? '')) payload.linked_entry_id = linkedId;
    if (coverFromEntryId) payload.cover_from_entry_id = coverFromEntryId;
    else if (coverFileId) payload.cover_file_id = coverFileId;
    else if (coverRemoved && initialHasCoverRef.has) payload.cover_file_id = '';

    setSaving(true);
    setError(null);
    try {
      await updateEntry(entry.id, payload);
      // 保存后回到进入编辑页之前的位置（可能来自「我的条目」或详情页）；
      // 直接打开编辑页时没有站内历史，退回详情页。
      if (location.key !== 'default' && window.history.length > 1) {
        navigate(-1);
      } else {
        navigate(`/entry/${entry.id}`, { replace: true });
      }
    } catch (err: unknown) {
      setError(getErrorMessage(err, '保存失败'));
    } finally {
      setSaving(false);
    }
  }

  if (loading) {
    return (
      <div className="page page--immersive">
        <Loading label="正在加载条目…" />
      </div>
    );
  }

  if (loadError || !entry) {
    return (
      <div className="page">
        <EmptyState
          title="无法加载条目"
          description={loadError ?? '条目可能已被删除'}
          action={
            <Link to="/songs" className="btn btn--primary">
              返回媒体库
            </Link>
          }
        />
      </div>
    );
  }

  if (!canEdit) {
    return (
      <div className="page">
        <EmptyState title="无权限编辑" description="只有条目所有者或管理员可以编辑。" />
      </div>
    );
  }

  return (
    <section className="page entry-edit">
      <header className="page__head">
        <div>
          <h1 className="page__title">编辑条目</h1>
          <p className="page__sub">{entry.title}</p>
        </div>
        <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
          <Icon name="chevron-left" size={20} />
        </button>
      </header>

      {error && <ErrorBanner message={error} />}
      {notice && <p className="notice-banner">{notice}</p>}

      <form className="form entry-edit__form" onSubmit={handleSubmit}>
        <div className="entry-edit__grid">
          <label className="field">
            <span className="field__label">标题</span>
            <input
              className="input"
              value={title}
              maxLength={200}
              onChange={(event) => setTitle(event.target.value)}
            />
          </label>
          <label className="field">
            <span className="field__label">艺术家</span>
            <input
              className="input"
              value={artist}
              maxLength={120}
              onChange={(event) => setArtist(event.target.value)}
            />
          </label>
          <label className="field">
            <span className="field__label">专辑</span>
            <input
              className="input"
              value={album}
              maxLength={120}
              onChange={(event) => setAlbum(event.target.value)}
            />
          </label>
          <label className="field">
            <span className="field__label">流派</span>
            <input
              className="input"
              value={genre}
              maxLength={60}
              onChange={(event) => setGenre(event.target.value)}
            />
          </label>
          <label className="field">
            <span className="field__label">年份</span>
            <input
              className="input"
              value={year}
              inputMode="numeric"
              placeholder="如 2024"
              onChange={(event) => setYear(event.target.value.replace(/[^0-9]/g, ''))}
            />
          </label>
          <label className="field">
            <span className="field__label">曲目号</span>
            <input
              className="input"
              value={trackNo}
              inputMode="numeric"
              placeholder="如 3"
              onChange={(event) => setTrackNo(event.target.value.replace(/[^0-9]/g, ''))}
            />
          </label>
          <label className="field">
            <span className="field__label">可见性</span>
            <select
              className="select select--block"
              value={visibility}
              onChange={(event) => setVisibility(event.target.value as Visibility)}
            >
              {VISIBILITY_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label} · {option.hint}
                </option>
              ))}
            </select>
          </label>
        </div>

        <label className="field">
          <span className="field__label">简介</span>
          <textarea
            className="input entry-edit__textarea"
            value={description}
            rows={4}
            maxLength={2000}
            placeholder="可选的介绍文字"
            onChange={(event) => setDescription(event.target.value)}
          />
        </label>

        <div className="entry-edit__section">
          <h2 className="panel__title">封面</h2>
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
                {coverBusy ? '上传中…' : '上传封面'}
                <input
                  type="file"
                  accept="image/*"
                  hidden
                  onChange={(event) => void handleCoverPicked(event)}
                  disabled={coverBusy || saving}
                />
              </label>
              <button type="button" className="link-btn" onClick={() => setPickerOpen(true)} disabled={saving}>
                从其他作品选择
              </button>
              {entry.kind === 'mv' && (
                <button
                  type="button"
                  className="link-btn"
                  onClick={() => void handleRegenerateCover()}
                  disabled={saving || coverRegenerating}
                >
                  {coverRegenerating ? '生成中…' : '用视频首帧重新生成'}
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
          <span className="field__hint">MV 默认用视频首帧自动生成 1:1 封面，可在这里替换。</span>
        </div>

        {/* 挂载 MV 与挂载歌词各占一行；MV 可以挂多个，下面列出已挂载的列表 */}
        <div className="field">
          <span className="field__label">{entry.kind === 'song' ? '挂载 MV' : '挂载歌曲'}</span>
          {entry.kind === 'song' ? (
            <>
              <SearchSelect
                value=""
                options={linkChoices}
                emptyLabel="选择要挂载的 MV"
                placeholder="搜索 MV 标题 / 艺术家"
                disabled={saving || mvBusy !== null}
                onChange={(value) => {
                  if (value) void handleLinkMv(value);
                }}
                onQueryChange={setLinkQuery}
              />
              <span className="field__hint">可以挂载多个 MV；挂载后，歌曲播放页的「看 MV」会弹窗让你选择。</span>
              {linkedMvs.length > 0 && (
                <ul className="mv-links">
                  {linkedMvs.map((mv) => (
                    <li key={mv.id} className="mv-links__item">
                      <Cover
                        entryId={mv.id}
                        title={mv.title}
                        size="small"
                        className="mv-links__cover"
                      />
                      <span className="mv-links__text">
                        <span className="mv-links__title">{mv.title}</span>
                        <span className="mv-links__sub">{mv.artist || '未知艺术家'}</span>
                      </span>
                      <button
                        type="button"
                        className="icon-btn icon-btn--danger mv-links__remove"
                        aria-label={`解除挂载 ${mv.title}`}
                        title="解除挂载"
                        disabled={mvBusy === mv.id}
                        onClick={() => void handleUnlinkMv(mv.id)}
                      >
                        <Icon name="trash" size={15} />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </>
          ) : (
            <>
              <SearchSelect
                value={linkedId}
                options={linkChoices}
                emptyLabel="不关联"
                placeholder="搜索歌曲标题 / 艺术家"
                disabled={saving}
                onChange={setLinkedId}
                onQueryChange={setLinkQuery}
              />
              <span className="field__hint">挂载后，音乐播放页会出现「看 MV」入口（随保存生效）。</span>
            </>
          )}
        </div>

        <div className="field">
          <span className="field__label">挂载歌词</span>
          <SearchSelect
            value={lyricsId}
            options={lyricChoices}
            emptyLabel="不挂歌词"
            placeholder="搜索歌词名称"
            disabled={saving}
            onChange={setLyricsId}
            onQueryChange={setLyricQuery}
          />
          <span className="field__hint">来自歌词库；输入关键词可搜索，条数多也不会难找。</span>
        </div>

        <div className="entry-edit__section">
          <h2 className="panel__title">可播放画质</h2>
          <p className="field__hint">
            取消勾选的档位将无法播放或下载；后端会强制校验，直接改播放链接也会被拒绝。
            该作品实际存在的档位才会列出来。
          </p>
          {availableAudio.length > 0 && (
            <div className="quality-gate">
              <span className="field__label">音频</span>
              <div className="quality-gate__list">
                {availableAudio.map((quality) => (
                  <label key={quality} className="check-row">
                    <input
                      type="checkbox"
                      checked={isAllowed('audio', quality)}
                      disabled={saving}
                      onChange={() => toggleQuality('audio', quality, availableAudio)}
                    />
                    {AUDIO_QUALITY_LABELS[quality] ?? quality}
                  </label>
                ))}
              </div>
            </div>
          )}
          {availableVideo.length > 0 && (
            <div className="quality-gate">
              <span className="field__label">视频清晰度</span>
              <div className="quality-gate__list">
                {availableVideo.map((quality) => (
                  <label key={quality} className="check-row">
                    <input
                      type="checkbox"
                      checked={isAllowed('video', quality)}
                      disabled={saving}
                      onChange={() => toggleQuality('video', quality, availableVideo)}
                    />
                    {VIDEO_QUALITY_LABELS[quality] ?? quality}
                  </label>
                ))}
              </div>
            </div>
          )}
          {availableAudio.length === 0 && availableVideo.length === 0 && (
            <p className="field__hint">该作品还没有可播放的文件。</p>
          )}
        </div>

        <div className="entry-edit__section">
          <h2 className="panel__title">维护</h2>
          <p className="field__hint">
            重新转码会用当前码率上限重新生成网页版产物（原始文件不会被修改），
            旧产物随后由回收站清理。视频会重转 1080p / 720p / 480p 三档。
          </p>
          <div className="entry-edit__maintenance">
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => void handleRetranscode()}
              disabled={regenerating}
            >
              <Icon name="repeat" size={15} /> {regenerating ? '排队中…' : '重新转码'}
            </button>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => void handleExtractCover()}
              disabled={coverExtracting}
            >
              <Icon name="image" size={15} /> {coverExtracting ? '提取中…' : '提取封面'}
            </button>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => void handleExtractMeta()}
              disabled={metaExtracting}
            >
              <Icon name="edit" size={15} /> {metaExtracting ? '提取中…' : '提取 meta'}
            </button>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => sourceInputRef.current?.click()}
              disabled={sourceBusy}
            >
              <Icon name="upload" size={15} />
              {sourceBusy ? `上传中…${sourcePercent}%` : '换源'}
            </button>
            <input
              ref={sourceInputRef}
              type="file"
              hidden
              accept={
                entry.kind === 'mv'
                  ? 'video/*,.mkv,.mov,.avi,.ts,.webm'
                  : 'audio/*,.flac,.mp3,.m4a,.wav,.ape,.aiff,.ogg'
              }
              onChange={(event) => void handleSourcePicked(event)}
            />
          </div>
        </div>

        <div className="panel__actions entry-edit__actions">
          <button type="button" className="btn btn--ghost" onClick={goBack}>
            取消
          </button>
          <button type="submit" className="btn btn--primary" disabled={saving}>
            {saving ? '保存中…' : '保存'}
          </button>
        </div>
      </form>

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
    </section>
  );
}
