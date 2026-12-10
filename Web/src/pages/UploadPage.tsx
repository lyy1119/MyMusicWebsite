import { useEffect, useRef, useState, type ChangeEvent, type DragEvent } from 'react';
import { Link } from 'react-router-dom';
import {
  DIRECT_UPLOAD_LIMIT,
  createEntryFromFile,
  shouldUseTus,
  uploadDirect,
  uploadWithTus,
  type UploadHandle,
  type UploadProgress,
} from '../api/upload';
import { createLyric } from '../api/lyrics';
import type { FileRef, MediaEntryCreated } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { formatBytes, pickQuality, qualityLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

type Phase = 'idle' | 'uploading' | 'finalizing' | 'creating' | 'done' | 'error';

const PHASE_TEXT: Record<Phase, string> = {
  idle: '准备就绪',
  uploading: '正在上传',
  finalizing: '服务端正在处理（哈希 / 探测 / 去重）',
  creating: '正在创建条目',
  done: '上传完成',
  error: '上传失败',
};

/** 上传页：小文件直传、大文件 tus 分片，完成后自动建条目。 */
export function UploadPage() {
  const { me, canUpload, reloadMe } = useAuth();
  const [file, setFile] = useState<File | null>(null);
  const [dragActive, setDragActive] = useState(false);
  const [phase, setPhase] = useState<Phase>('idle');
  const [progress, setProgress] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [entry, setEntry] = useState<MediaEntryCreated | null>(null);
  /** 歌词文件：登记进歌词库后的提示 */
  const [lyricName, setLyricName] = useState<string | null>(null);
  /** 其它非音视频文件（如图片）：只提示用途 */
  const [notice, setNotice] = useState<string | null>(null);
  const handleRef = useRef<UploadHandle | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);
  /** 已上传成功的文件：建条目失败重试时不必重新传一遍 */
  const uploadedRef = useRef<FileRef | null>(null);
  const cancelledRef = useRef(false);

  useEffect(() => {
    document.title = '上传 · 个人音乐站';
  }, []);

  // 兜底：整页禁止「把文件拖进来就打开文件」的默认行为，
  // 否则拖到投放区以外的地方会让浏览器直接导航到该文件。
  useEffect(() => {
    const preventDefault = (event: Event) => event.preventDefault();
    window.addEventListener('dragover', preventDefault);
    window.addEventListener('drop', preventDefault);
    return () => {
      window.removeEventListener('dragover', preventDefault);
      window.removeEventListener('drop', preventDefault);
    };
  }, []);

  const busy = phase === 'uploading' || phase === 'finalizing' || phase === 'creating';
  const useTus = file ? shouldUseTus(file) : false;
  const quota = me?.quota;
  const remaining =
    quota && quota.limit_bytes >= 0 ? Math.max(0, quota.limit_bytes - quota.used_bytes) : null;
  const overQuota = file && remaining != null ? file.size > remaining : false;

  function reset() {
    handleRef.current?.abort();
    handleRef.current = null;
    uploadedRef.current = null;
    cancelledRef.current = false;
    setLyricName(null);
    setNotice(null);
    setFile(null);
    setPhase('idle');
    setProgress(0);
    setError(null);
    setEntry(null);
    if (inputRef.current) inputRef.current.value = '';
  }

  function selectFile(picked: File | null) {
    uploadedRef.current = null;
    cancelledRef.current = false;
    setError(null);
    setEntry(null);
    setProgress(0);
    setPhase('idle');
    setFile(picked);
  }

  function handlePick(event: ChangeEvent<HTMLInputElement>) {
    selectFile(event.target.files?.[0] ?? null);
    // 允许再次选择同一个文件
    event.target.value = '';
  }

  function handleDragOver(event: DragEvent<HTMLElement>) {
    event.preventDefault();
    event.stopPropagation();
    if (file || busy) return;
    event.dataTransfer.dropEffect = 'copy';
    setDragActive(true);
  }

  function handleDragLeave(event: DragEvent<HTMLElement>) {
    event.preventDefault();
    // 只有真正离开投放区（而不是进入子元素）才取消高亮
    const next = event.relatedTarget as Node | null;
    if (next && event.currentTarget.contains(next)) return;
    setDragActive(false);
  }

  function handleDrop(event: DragEvent<HTMLElement>) {
    event.preventDefault();
    event.stopPropagation();
    setDragActive(false);
    if (file || busy) return;
    const dropped = event.dataTransfer.files?.[0] ?? null;
    if (dropped) selectFile(dropped);
  }

  function onProgress(next: UploadProgress) {
    setProgress(next.percent);
    setPhase(next.phase === 'finalizing' ? 'finalizing' : 'uploading');
  }

  function isLyricsFile(f: File): boolean {
    const name = f.name.toLowerCase();
    return name.endsWith('.lrc') || name.endsWith('.txt') || f.type === 'application/lrc';
  }

  function isImageFile(f: File): boolean {
    return f.type.startsWith('image/') || /\.(png|jpe?g|webp|gif)$/i.test(f.name);
  }

  async function handleUpload() {
    if (!file || busy) return;
    setError(null);
    setEntry(null);
    setProgress(0);
    cancelledRef.current = false;

    try {
      let fileRef = uploadedRef.current;
      if (!fileRef) {
        const handle = useTus ? uploadWithTus(file, onProgress) : uploadDirect(file, onProgress);
        handleRef.current = handle;
        setPhase('uploading');
        fileRef = await handle.promise;
        uploadedRef.current = fileRef;
        handleRef.current = null;
      }

      // 歌词文件不进媒体库：上传后登记到歌词库
      if (isLyricsFile(file)) {
        setPhase('creating');
        const lyric = await createLyric({
          file_id: fileRef.id,
          name: file.name.replace(/\.[^.]+$/, ''),
          visibility: 'private',
        });
        setLyricName(lyric.name);
        setPhase('done');
        setProgress(100);
        return;
      }
      // 图片之类不能建条目，只提示用途
      if (isImageFile(file)) {
        setNotice('图片已上传，可在编辑条目时作为封面使用');
        setPhase('done');
        setProgress(100);
        return;
      }

      setPhase('creating');
      const created = await createEntryFromFile(fileRef.id);
      setEntry(created);
      setPhase('done');
      setProgress(100);
      void reloadMe().catch(() => undefined);
    } catch (err) {
      handleRef.current = null;
      if (cancelledRef.current) {
        setPhase('idle');
        setProgress(0);
        return;
      }
      setPhase('error');
      setError(getErrorMessage(err, '上传失败'));
    }
  }

  function handleCancel() {
    cancelledRef.current = true;
    handleRef.current?.abort();
    handleRef.current = null;
    setPhase('idle');
    setProgress(0);
    setError('已取消上传');
  }

  if (!canUpload) {
    return (
      <section className="page">
        <header className="page__head">
          <h1 className="page__title">上传</h1>
        </header>
        <EmptyState
          title="听众账号暂不支持上传"
          description="你的账号角色是「听众」，仅能收听共享内容。需要上传请让管理员调整角色。"
          action={
            <Link to="/songs" className="btn btn--primary">
              去媒体库
            </Link>
          }
        />
      </section>
    );
  }

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">上传</h1>
          <p className="page__sub">
            {quota && quota.limit_bytes >= 0
              ? `已用 ${formatBytes(quota.used_bytes)} / ${formatBytes(quota.limit_bytes)}`
              : '上传额度：无限制'}
          </p>
        </div>
        {file && !busy && (
          <button type="button" className="btn btn--ghost btn--sm" onClick={reset}>
            重新选择
          </button>
        )}
      </header>

      {error && <ErrorBanner message={error} />}

      {!file && (
        <label
          className={`dropzone${dragActive ? ' is-dragging' : ''}`}
          onDragEnter={handleDragOver}
          onDragOver={handleDragOver}
          onDragLeave={handleDragLeave}
          onDrop={handleDrop}
        >
          <input
            ref={inputRef}
            type="file"
            className="sr-only"
            accept="audio/*,video/*,.flac,.mp3,.m4a,.aac,.wav,.ogg,.opus,.mp4,.mkv,.webm,.mov"
            onChange={handlePick}
          />
          <span className="dropzone__icon" aria-hidden="true">
            <Icon name="upload" size={26} />
          </span>
          <span className="dropzone__title">选择音频或视频文件</span>
          <span className="dropzone__hint">
            支持 MP3 / FLAC / M4A / WAV / MP4 / MKV 等；超过 {formatBytes(DIRECT_UPLOAD_LIMIT)} 自动走分片续传
          </span>
        </label>
      )}

      {file && phase !== 'done' && (
        <div className="upload-panel">
          <div className="upload-file">
            <span className="upload-file__icon" aria-hidden="true">
              <Icon name="library" size={20} />
            </span>
            <div className="upload-file__meta">
              <p className="upload-file__name">{file.name}</p>
              <p className="page__sub">
                {formatBytes(file.size)} · {useTus ? '分片上传（8 MB/片）' : '单次直传'}
              </p>
            </div>
          </div>

          {overQuota && (
            <ErrorBanner message={`文件大小超出剩余配额（剩余 ${formatBytes(remaining ?? 0)}），请清理或联系管理员调整额度。`} />
          )}

          {(busy || phase === 'error') && (
            <div className="upload-progress">
              <div className="upload-progress__head">
                <span>{PHASE_TEXT[phase]}</span>
                <span>{Math.round(progress)}%</span>
              </div>
              <div className="progress progress--thick" role="progressbar" aria-valuenow={Math.round(progress)} aria-valuemin={0} aria-valuemax={100}>
                <span className="progress__bar" style={{ width: `${progress}%` }} />
              </div>
            </div>
          )}

          {phase === 'idle' && (
            <button
              type="button"
              className="btn btn--primary btn--block"
              onClick={() => void handleUpload()}
              disabled={overQuota}
            >
              开始上传
            </button>
          )}

          {busy && (
            <button type="button" className="btn btn--ghost btn--block" onClick={handleCancel}>
              取消上传
            </button>
          )}

          {phase === 'error' && (
            <button type="button" className="btn btn--primary btn--block" onClick={() => void handleUpload()}>
              重试
            </button>
          )}
        </div>
      )}

      {phase === 'done' && lyricName && (
        <article className="upload-result">
          <p className="upload-result__eyebrow">已加入歌词库</p>
          <p className="upload-result__title">{lyricName}</p>
          <p className="page__sub">
            歌词文件不进媒体库。到歌词库可以改可见性，或在编辑歌曲时把它挂到某首歌上。
          </p>
          <div className="upload-result__actions">
            <Link to="/lyrics" className="btn btn--primary">
              打开歌词库
            </Link>
            <button type="button" className="btn btn--ghost" onClick={reset}>
              继续上传
            </button>
          </div>
        </article>
      )}

      {phase === 'done' && notice && (
        <article className="upload-result">
          <p className="upload-result__eyebrow">上传完成</p>
          <p className="page__sub">{notice}</p>
          <div className="upload-result__actions">
            <button type="button" className="btn btn--ghost" onClick={reset}>
              继续上传
            </button>
          </div>
        </article>
      )}

      {phase === 'done' && entry && (
        <article className="upload-result">
          <p className="upload-result__eyebrow">已创建条目</p>
          <div className="upload-result__row">
            <Cover entryId={entry.id} title={entry.title} className="upload-result__cover" />
            <div>
              <p className="upload-result__title">{entry.title}</p>
              <p className="page__sub">{entry.artist || '未知艺术家'}</p>
              <p className="entry-card__meta">
                {entry.kind === 'mv' && <span className="tag tag--accent">MV</span>}
                {pickQuality(entry.qualities) && <span className="tag">{qualityLabel(pickQuality(entry.qualities) ?? '')}</span>}
                {(entry.relations?.length ?? 0) > 0 && <span className="muted">{entry.relations.length} 个关联文件</span>}
              </p>
            </div>
          </div>
          {entry.audio_entry && (
            <div className="upload-result__split">
              <p className="page__sub">视频里的音频已抽成一条独立歌曲条目：</p>
              <div className="upload-result__row">
                <Cover
                  entryId={entry.audio_entry.id}
                  title={entry.audio_entry.title}
                  size="small"
                  className="upload-result__cover upload-result__cover--sm"
                />
                <div>
                  <p className="upload-result__title">{entry.audio_entry.title}</p>
                  <p className="page__sub">{entry.audio_entry.artist || '未知艺术家'}</p>
                  <Link to={`/play/${entry.audio_entry.id}`} className="btn btn--ghost btn--sm">
                    听音频
                  </Link>
                </div>
              </div>
            </div>
          )}
          <div className="upload-result__actions">
            <Link to={`/play/${entry.id}`} className="btn btn--primary">
              {entry.kind === 'mv' ? '看 MV' : '去播放'}
            </Link>
            <button type="button" className="btn btn--ghost" onClick={reset}>
              再传一个
            </button>
          </div>
        </article>
      )}
    </section>
  );
}
