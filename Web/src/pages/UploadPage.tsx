import { useEffect, useRef, useState, type ChangeEvent, type DragEvent } from 'react';
import { Link } from 'react-router-dom';
import {
  DIRECT_UPLOAD_LIMIT,
  createEntryFromFile,
  shouldUseTus,
  uploadDirect,
  uploadWithTus,
  type VideoMode,
  type UploadHandle,
  type UploadProgress,
} from '../api/upload';
import { createLyric } from '../api/lyrics';
import type { MediaEntryCreated } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { formatBytes } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

type ItemStatus = 'pending' | 'uploading' | 'creating' | 'done' | 'error' | 'canceled';

const VIDEO_OPTIONS: { mode: VideoMode; label: string }[] = [
  { mode: 'both', label: '默认分离音频并保留音、视频' },
  { mode: 'video', label: '仅保留视频' },
  { mode: 'audio', label: '仅保留音频' },
];

interface QueueItem {
  id: string;
  file: File;
  videoMode: VideoMode;
  status: ItemStatus;
  percent: number;
  error?: string;
  /** 完成后的结果：条目 / 歌词 / 图片 */
  entry?: MediaEntryCreated;
  lyricName?: string;
  notice?: string;
}

const STATUS_TEXT: Record<ItemStatus, string> = {
  pending: '排队中',
  uploading: '上传中',
  creating: '正在建档',
  done: '完成',
  error: '失败',
  canceled: '已取消',
};

function isLyricsFile(file: File): boolean {
  const name = file.name.toLowerCase();
  return name.endsWith('.lrc') || name.endsWith('.txt') || file.type === 'application/lrc';
}

function isImageFile(file: File): boolean {
  return file.type.startsWith('image/') || /\.(png|jpe?g|webp|gif)$/i.test(file.name);
}

function isVideoFile(file: File): boolean {
  return file.type.startsWith('video/') || /\.(mp4|m4v|mov|mkv|webm|avi|flv|wmv|mpg|mpeg|ts|3gp)$/i.test(file.name);
}

let seq = 0;
function nextId(): string {
  seq += 1;
  return `q${seq}`;
}

/**
 * 上传页：支持一次选择/拖入多个文件，按顺序逐个上传并自动建档。
 * 小文件直传、大文件 tus 分片；歌词进歌词库，图片只登记为资源。
 */
export function UploadPage() {
  const { me, canUpload, reloadMe } = useAuth();
  const [items, setItems] = useState<QueueItem[]>([]);
  const [dragActive, setDragActive] = useState(false);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const inputRef = useRef<HTMLInputElement | null>(null);
  const handleRef = useRef<UploadHandle | null>(null);
  const canceledRef = useRef(false);
  /** 运行态用 ref：setState 是异步的，靠 state 判重会在快速双击时失效 */
  const runningRef = useRef(false);

  useEffect(() => {
    document.title = '上传 · 个人音乐站';
    return () => {
      canceledRef.current = true;
      handleRef.current?.abort();
    };
  }, []);

  // 兜底：整页禁止「把文件拖进来就打开文件」的默认行为
  useEffect(() => {
    const preventDefault = (event: Event) => event.preventDefault();
    window.addEventListener('dragover', preventDefault);
    window.addEventListener('drop', preventDefault);
    return () => {
      window.removeEventListener('dragover', preventDefault);
      window.removeEventListener('drop', preventDefault);
    };
  }, []);

  const quota = me?.quota;
  const remaining =
    quota && quota.limit_bytes >= 0 ? Math.max(0, quota.limit_bytes - quota.used_bytes) : null;
  const pendingCount = items.filter((item) => item.status === 'pending').length;
  const errorCount = items.filter((item) => item.status === 'error').length;
  const runnableCount = pendingCount + errorCount;
  const doneCount = items.filter((item) => item.status === 'done').length;

  function patch(id: string, next: Partial<QueueItem>) {
    setItems((prev) => prev.map((item) => (item.id === id ? { ...item, ...next } : item)));
  }

  function addFiles(list: FileList | File[]) {
    const incoming = Array.from(list);
    if (incoming.length === 0) return;
    setError(null);
    setItems((prev) => {
      const seen = new Set(prev.map((item) => `${item.file.name}:${item.file.size}`));
      const added: QueueItem[] = [];
      for (const file of incoming) {
        const key = `${file.name}:${file.size}`;
        if (seen.has(key)) continue;
        seen.add(key);
        added.push({ id: nextId(), file, videoMode: 'both', status: 'pending', percent: 0 });
      }
      return [...prev, ...added];
    });
  }

  function handlePick(event: ChangeEvent<HTMLInputElement>) {
    addFiles(event.target.files ?? []);
    event.target.value = '';
  }

  function handleDragOver(event: DragEvent<HTMLElement>) {
    event.preventDefault();
    event.stopPropagation();
    if (running) return;
    event.dataTransfer.dropEffect = 'copy';
    setDragActive(true);
  }

  function handleDragLeave(event: DragEvent<HTMLElement>) {
    event.preventDefault();
    const next = event.relatedTarget as Node | null;
    if (next && event.currentTarget.contains(next)) return;
    setDragActive(false);
  }

  function handleDrop(event: DragEvent<HTMLElement>) {
    event.preventDefault();
    event.stopPropagation();
    setDragActive(false);
    if (running) return;
    addFiles(event.dataTransfer.files ?? []);
  }

  function removeItem(id: string) {
    setItems((prev) => prev.filter((item) => item.id !== id));
  }

  function clearAll() {
    if (running) return;
    setItems([]);
    setError(null);
  }

  function cancel() {
    canceledRef.current = true;
    const finalizing = handleRef.current !== null;
    handleRef.current?.abort();
    setItems((prev) =>
      prev.map((item) =>
        item.status === 'uploading' || item.status === 'pending' || (finalizing && item.status === 'creating')
          ? { ...item, status: 'canceled', percent: 0 }
          : item,
      ),
    );
  }

  async function uploadOne(item: QueueItem): Promise<void> {
    const { file } = item;
    const useTus = shouldUseTus(file);
    const onProgress = (next: UploadProgress) => {
      if (canceledRef.current) return;
      patch(item.id, {
        percent: next.percent,
        status: next.phase === 'finalizing' ? 'creating' : 'uploading',
      });
    };

    const handle = useTus ? uploadWithTus(file, onProgress) : uploadDirect(file, onProgress);
    handleRef.current = handle;
    patch(item.id, { status: 'uploading', percent: 0 });
    const fileRef = await handle.promise;
    // 文件已计入服务端配额：刷新配额，后续文件与页面剩余配额提示才能及时更新
    void reloadMe().catch(() => undefined);
    if (canceledRef.current) return;
    handleRef.current = null;

    // 歌词文件：登记到歌词库，不进媒体库
    if (isLyricsFile(file)) {
      patch(item.id, { status: 'creating' });
      const lyric = await createLyric({
        file_id: fileRef.id,
        name: file.name.replace(/\.[^.]+$/, ''),
        visibility: 'private',
      });
      patch(item.id, { status: 'done', percent: 100, lyricName: lyric.name });
      return;
    }
    // 图片等：只登记为资源
    if (isImageFile(file)) {
      patch(item.id, {
        status: 'done',
        percent: 100,
        notice: '已作为图片资源上传，可在编辑条目时选作封面',
      });
      return;
    }

    patch(item.id, { status: 'creating' });
    const created = await createEntryFromFile(
      fileRef.id,
      undefined,
      isVideoFile(file) ? item.videoMode : undefined,
    );
    patch(item.id, { status: 'done', percent: 100, entry: created });
  }

  async function startUpload() {
    if (runningRef.current) return;
    runningRef.current = true;
    canceledRef.current = false;
    setError(null);
    setRunning(true);

    // 先把本轮要传的文件固定下来：
    // 早期版本在循环里用 items.find(pending) 读状态，闭包里的 items 不会更新，
    // 结果同一个文件被反复上传（进度 100% 后又回到 0），还会重复建条目。
    const queue = items.filter(
      (item) => item.status === 'pending' || item.status === 'error',
    );

    // 上传前按剩余配额预检：可用空间不够就直接拒绝，不再发起上传请求
    let available = quota && quota.limit_bytes >= 0
      ? Math.max(0, quota.limit_bytes - quota.used_bytes)
      : Number.POSITIVE_INFINITY;

    try {
      for (const item of queue) {
        if (canceledRef.current) break;
        if (item.file.size > available) {
          const message =
            `可用配额不足：剩余 ${formatBytes(available)}，文件 ${formatBytes(item.file.size)}`;
          patch(item.id, { status: 'error', error: message });
          setError(`${item.file.name}：${message}`);
          continue;
        }
        try {
          await uploadOne(item);
          if (Number.isFinite(available)) available = Math.max(0, available - item.file.size);
        } catch (err) {
          if (canceledRef.current) break;
          patch(item.id, { status: 'error', error: getErrorMessage(err, '上传失败') });
          setError(getErrorMessage(err, `${item.file.name} 上传失败`));
        }
      }
    } finally {
      runningRef.current = false;
      handleRef.current = null;
      setRunning(false);
      setItems((prev) => {
        // 停止时把还在排队的项复位，方便再点一次继续
        return prev.map((item) =>
          item.status === 'canceled' ? { ...item, status: 'pending' } : item,
        );
      });
    }
  }

  if (!canUpload) {
    return (
      <section className="page">
        <EmptyState
          title="当前账号没有上传权限"
          description="如需上传，请联系管理员检查账号状态。"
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
            {remaining != null ? `剩余配额 ${formatBytes(remaining)}` : '当前账号无配额限制'}
            {items.length > 0 ? ` · 队列 ${items.length} 个，已完成 ${doneCount} 个` : ''}
          </p>
        </div>
        {items.length > 0 && (
          <button type="button" className="btn btn--ghost btn--sm" onClick={clearAll} disabled={running}>
            清空
          </button>
        )}
      </header>

      {error && <ErrorBanner message={error} />}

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
          multiple
          accept="audio/*,video/*,image/*,.lrc,.txt,.flac,.mp3,.m4a,.aac,.wav,.ogg,.opus,.mp4,.mkv,.webm,.mov"
          onChange={handlePick}
        />
        <span className="dropzone__icon" aria-hidden="true">
          <Icon name="upload" size={26} />
        </span>
        <span className="dropzone__title">选择或拖入文件（支持多选）</span>
        <span className="dropzone__hint">
          音视频会自动建档；歌词登记进歌词库；图片作为封面资源。
          超过 {formatBytes(DIRECT_UPLOAD_LIMIT)} 的文件自动走分片续传
        </span>
      </label>

      {items.length > 0 && (
        <div className="upload-queue">
          <ul className="upload-queue__list">
            {items.map((item) => (
              <li key={item.id} className={`upload-queue__item is-${item.status}`}>
                <div className="upload-queue__main">
                  <p className="upload-queue__name">{item.file.name}</p>
                  <p className="upload-queue__meta">
                    {formatBytes(item.file.size)} · {shouldUseTus(item.file) ? '分片' : '直传'} ·{' '}
                    {STATUS_TEXT[item.status]}
                    {item.status === 'uploading' && ` ${item.percent}%`}
                  </p>
                  {(item.status === 'uploading' || item.status === 'creating') && (
                    <div className="upload-queue__bar" aria-hidden="true">
                      <span style={{ width: `${item.percent}%` }} />
                    </div>
                  )}
                  {isVideoFile(item.file) && item.status !== 'done' && (
                    <div className="upload-queue__option" role="radiogroup" aria-label={item.file.name}>
                      {VIDEO_OPTIONS.map(({ mode, label }) => (
                        <label className="check-row" key={mode}>
                          <input
                            type="radio"
                            name={`video-mode-${item.id}`}
                            checked={item.videoMode === mode}
                            disabled={running}
                            onChange={() => patch(item.id, { videoMode: mode })}
                          />
                          <span>{label}</span>
                        </label>
                      ))}
                    </div>
                  )}
                  {item.error && <p className="form__error">{item.error}</p>}
                  {item.entry && (
                    <div className="upload-queue__result">
                      <Cover
                        entryId={item.entry.id}
                        title={item.entry.title}
                        size="small"
                        className="upload-queue__cover"
                      />
                      <Link to={`/entry/${item.entry.id}`} className="link-btn">
                        查看《{item.entry.title}》
                      </Link>
                      {item.entry.audio_entry && (
                        <Link to={`/entry/${item.entry.audio_entry.id}`} className="link-btn">
                          另存了音频条目
                        </Link>
                      )}
                    </div>
                  )}
                  {item.lyricName && (
                    <p className="upload-queue__meta">
                      已加入歌词库：{item.lyricName} ·{' '}
                      <Link to="/lyrics" className="link-btn">
                        打开歌词库
                      </Link>
                    </p>
                  )}
                  {item.notice && <p className="upload-queue__meta">{item.notice}</p>}
                </div>
                {!running && item.status !== 'uploading' && (
                  <button
                    type="button"
                    className="icon-btn"
                    aria-label={`移除 ${item.file.name}`}
                    onClick={() => removeItem(item.id)}
                  >
                    <Icon name="close" size={15} />
                  </button>
                )}
              </li>
            ))}
          </ul>

          <div className="upload-queue__actions">
            {running ? (
              <button type="button" className="btn btn--ghost" onClick={cancel}>
                取消
              </button>
            ) : (
              <>
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={() => inputRef.current?.click()}
                >
                  继续添加
                </button>
                <button
                  type="button"
                  className="btn btn--primary"
                  onClick={() => void startUpload()}
                  disabled={runnableCount === 0}
                >
                  {runnableCount > 0
                    ? `开始上传（${runnableCount}）`
                    : doneCount > 0
                      ? '已全部完成'
                      : '没有待上传文件'}
                </button>
              </>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
